package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	bookingrepo "github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/booking/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
)

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Service struct {
	db               *pgxpool.Pool
	books            *bookingrepo.Repo
	secret           []byte
	provider         PaymentProvider
	policy           Policy
	policyConfigured bool
	allowMock        bool
	createGroup      singleflight.Group
	OnPaid           func(ctx context.Context, bookingID, paymentID string, amount float64)
	OnFailed         func(ctx context.Context, bookingID, paymentID string, reason string)
}

func New(db *pgxpool.Pool, books *bookingrepo.Repo, webhookSecret string) *Service {
	mock := NewMockPaymentProvider()
	mock.Secret = strings.TrimSpace(webhookSecret)
	return &Service{
		db:        db,
		books:     books,
		secret:    []byte(webhookSecret),
		policy:    DefaultPolicy(),
		provider:  mock,
		allowMock: true,
	}
}

// EnforceProduction disables mock provider fallbacks and verifies live gateway configuration.
func (s *Service) EnforceProduction() error {
	if s == nil {
		return errors.New("payment service is nil")
	}
	s.allowMock = false
	if s.isMock() {
		return errors.New("payment service cannot use MockPaymentProvider in production")
	}
	if len(s.secret) == 0 {
		return errors.New("payment service requires a non-empty webhook secret in production")
	}
	return nil
}

func (s *Service) SetCashfreeClient(provider PaymentProvider) {
	s.provider = provider
}

func (s *Service) SetAllowMock(allow bool) {
	if s != nil {
		s.allowMock = allow
	}
}

func (s *Service) isMock() bool {
	if s == nil || s.provider == nil {
		return true
	}
	_, ok := s.provider.(*MockPaymentProvider)
	return ok
}

func (s *Service) Environment() string {
	if s == nil || s.provider == nil {
		return "SANDBOX"
	}
	if envProvider, ok := s.provider.(interface{ Environment() string }); ok {
		return envProvider.Environment()
	}
	return "SANDBOX"
}

func (s *Service) SetPolicy(policy Policy) {
	s.policy = policy.normalized()
	s.policyConfigured = true
}

func (s *Service) Policy() Policy {
	if s == nil {
		return DefaultPolicy()
	}
	if !s.policyConfigured && s.policy.IsZero() {
		return DefaultPolicy()
	}
	return s.policy.normalized()
}

func (s *Service) ComputeDueAmount(totalAmount, paidAmount float64) float64 {
	if s == nil {
		return 0
	}
	return s.Policy().DueForBooking(totalAmount, paidAmount)
}

func (s *Service) LoadPolicyForFacility(ctx context.Context, facilityID string) (Policy, error) {
	if s == nil || s.db == nil {
		return s.Policy(), nil
	}
	return s.loadPolicyForFacility(ctx, s.db, facilityID)
}

func (s *Service) loadPolicyForFacility(ctx context.Context, q querier, facilityID string) (Policy, error) {
	if s == nil {
		return DefaultPolicy(), nil
	}
	if strings.TrimSpace(facilityID) == "" || q == nil {
		return s.Policy(), nil
	}

	var (
		advancePercent             float64
		minAdvanceAmount           float64
		maxAdvanceAmount           float64
		balanceDueHoursBeforeEvent int
		cancellationWindowHours    int
		cancellationPenaltyPercent float64
	)
	query := `
		SELECT advance_percent, min_advance_amount, max_advance_amount,
		       balance_due_hours_before_event, cancellation_window_hours,
		       cancellation_penalty_percent
		  FROM payment_policies
		 WHERE facility_id = $1 AND scope = 'VENUE' AND is_active = TRUE
		 ORDER BY updated_at DESC, id DESC
		 LIMIT 1`
	if err := q.QueryRow(ctx, query, facilityID).Scan(
		&advancePercent,
		&minAdvanceAmount,
		&maxAdvanceAmount,
		&balanceDueHoursBeforeEvent,
		&cancellationWindowHours,
		&cancellationPenaltyPercent,
	); err == nil {
		return Policy{
			AdvancePercent:             advancePercent,
			MinAdvanceAmount:           minAdvanceAmount,
			MaxAdvanceAmount:           maxAdvanceAmount,
			BalanceDueHoursBeforeEvent: balanceDueHoursBeforeEvent,
			CancellationWindowHours:    cancellationWindowHours,
			CancellationPenaltyPercent: cancellationPenaltyPercent,
		}.normalized(), nil
	}

	if err := q.QueryRow(ctx, `
		SELECT advance_percent, min_advance_amount, max_advance_amount,
		       balance_due_hours_before_event, cancellation_window_hours,
		       cancellation_penalty_percent
		  FROM payment_policies
		 WHERE scope = 'MARKETPLACE' AND facility_id IS NULL AND is_active = TRUE
		 ORDER BY updated_at DESC, id DESC
		 LIMIT 1`,
	).Scan(&advancePercent,
		&minAdvanceAmount,
		&maxAdvanceAmount,
		&balanceDueHoursBeforeEvent,
		&cancellationWindowHours,
		&cancellationPenaltyPercent,
	); err == nil {
		return Policy{
			AdvancePercent:             advancePercent,
			MinAdvanceAmount:           minAdvanceAmount,
			MaxAdvanceAmount:           maxAdvanceAmount,
			BalanceDueHoursBeforeEvent: balanceDueHoursBeforeEvent,
			CancellationWindowHours:    cancellationWindowHours,
			CancellationPenaltyPercent: cancellationPenaltyPercent,
		}.normalized(), nil
	}

	return s.Policy(), nil
}

func (s *Service) LoadPolicyForBooking(ctx context.Context, bookingID string) (Policy, error) {
	if s == nil || s.db == nil {
		return s.Policy(), nil
	}
	return s.loadPolicyForBooking(ctx, s.db, bookingID)
}

func (s *Service) LoadPolicyForBookingForUser(ctx context.Context, bookingID string, userID int64, isAdmin bool) (Policy, error) {
	if s == nil || s.db == nil {
		return s.Policy(), nil
	}
	id := strings.TrimSpace(bookingID)
	if id == "" {
		return s.Policy(), nil
	}
	var ownerID int64
	var facilityID string
	if err := s.db.QueryRow(ctx, `SELECT user_id, target_id FROM bookings WHERE id = $1 AND is_deleted = FALSE`, id).Scan(&ownerID, &facilityID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Policy{}, apperr.NotFound("BOOKING_NOT_FOUND", "Booking not found")
		}
		return Policy{}, err
	}
	if !isAdmin && ownerID != userID {
		return Policy{}, apperr.Forbidden("FORBIDDEN", "You cannot access payment policy for this booking")
	}
	return s.loadPolicyForFacility(ctx, s.db, facilityID)
}

func (s *Service) loadPolicyForBooking(ctx context.Context, q querier, bookingID string) (Policy, error) {
	if s == nil {
		return DefaultPolicy(), nil
	}
	if strings.TrimSpace(bookingID) == "" || q == nil {
		return s.Policy(), nil
	}
	var facilityID string
	if err := q.QueryRow(ctx, `SELECT target_id FROM bookings WHERE id = $1 AND is_deleted = FALSE`, bookingID).Scan(&facilityID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s.Policy(), nil
		}
		return DefaultPolicy(), err
	}
	return s.loadPolicyForFacility(ctx, q, facilityID)
}

type Payment struct {
	ID               string    `json:"id"`
	BookingID        string    `json:"bookingId"`
	UserID           int64     `json:"userId"`
	Amount           float64   `json:"amount"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	Gateway          string    `json:"gateway"`
	GatewayOrderID   *string   `json:"gatewayOrderId"`
	GatewayPaymentID *string   `json:"gatewayPaymentId,omitempty"`
	PaymentType      string    `json:"paymentType"`
	CheckoutURL      string    `json:"checkoutUrl,omitempty"`
	PaymentSessionID string    `json:"paymentSessionId,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
}

// Create opens a payment against a booking. The amount is the booking's own
// outstanding balance - never a number supplied by the caller.
//
// External gateway HTTP calls execute outside any database transaction or row
// lock so DB connection pool slots and row locks are never held across network I/O.
func (s *Service) Create(ctx context.Context, userID int64, bookingID string) (*Payment, error) {
	if s == nil {
		return nil, apperr.Internal("PAYMENT_SERVICE_UNAVAILABLE", "Payment service is unavailable")
	}
	if !s.allowMock && s.isMock() {
		return nil, apperr.Internal("PAYMENT_PROVIDER_UNAVAILABLE", "Payment gateway is not configured")
	}

	sfKey := fmt.Sprintf("%s:%d", bookingID, userID)
	detachedCtx := context.WithoutCancel(ctx)
	res, err, _ := s.createGroup.Do(sfKey, func() (any, error) {
		return s.createOrderFlow(detachedCtx, userID, bookingID)
	})
	if err != nil {
		return nil, err
	}
	return res.(*Payment), nil
}

func (s *Service) createOrderFlow(ctx context.Context, userID int64, bookingID string) (*Payment, error) {
	const ret = ` id, booking_id, user_id, amount, currency, status, gateway,
		           gateway_order_id, gateway_payment_id, payment_type, checkout_url, payment_session_id, created_at`

	// Phase 1: short read transaction to validate booking, resolve policy, and reuse any existing open order.
	tx1, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx1.Rollback(ctx)

	var (
		ownerID       int64
		total, paid   float64
		status        string
		facilityID    string
		customerEmail *string
		customerPhone *string
	)
	if err := tx1.QueryRow(ctx,
		`SELECT b.user_id, b.total_amount, COALESCE(b.paid_amount,0), b.status,
		        b.target_id,
		        COALESCE(NULLIF(TRIM(u.email), ''), NULLIF(TRIM(b.guest_email), '')),
		        COALESCE(NULLIF(TRIM(u.phone_number), ''), NULLIF(TRIM(b.guest_phone), ''))
		   FROM bookings b
		   JOIN users u ON u.id = b.user_id
		  WHERE b.id = $1 AND b.is_deleted = FALSE`, bookingID,
	).Scan(&ownerID, &total, &paid, &status, &facilityID, &customerEmail, &customerPhone); errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.BadRequest("BOOKING_NOT_FOUND", "Booking not found")
	} else if err != nil {
		return nil, err
	}
	if ownerID != userID {
		return nil, apperr.Forbidden("NOT_BOOKING_OWNER", "You cannot pay for this booking")
	}
	if status != "PENDING" && status != "CONFIRMED" {
		return nil, apperr.Conflict("INVALID_STATE", "Booking is not awaiting payment")
	}

	policy, err := s.loadPolicyForFacility(ctx, tx1, facilityID)
	if err != nil {
		logger.Warn("payment: policy lookup failed, using default policy", "bookingId", bookingID, "err", err)
		policy = DefaultPolicy()
	}
	due, payType := computeDueAndType(policy, total, paid)
	if due <= 0 {
		return nil, apperr.Conflict("ALREADY_PAID", "Booking is already paid")
	}

	var existing Payment
	if err := tx1.QueryRow(ctx,
		`SELECT `+ret+` FROM payments WHERE booking_id = $1 AND status = 'PENDING' ORDER BY created_at DESC LIMIT 1`, bookingID,
	).Scan(paymentScanDest(&existing)...); err == nil {
		if existing.UserID == userID &&
			math.Abs(existing.Amount-due) <= 0.01 &&
			existing.PaymentType == payType &&
			strings.TrimSpace(existing.PaymentSessionID) != "" &&
			(existing.Gateway != "MOCK" || s.isMock()) {
			if err := tx1.Commit(ctx); err != nil {
				return nil, err
			}
			return &existing, nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err := tx1.Commit(ctx); err != nil {
		return nil, err
	}

	emailStr := derefPtr(customerEmail)
	phoneStr := derefPtr(customerPhone)

	// Phase 2: call payment gateway OUTSIDE any DB transaction / row lock.
	gateway := "MOCK"
	gatewayOrderID := "order_" + randHex(12)
	checkoutURL := ""
	paymentSessionID := ""
	if s.provider != nil {
		providerOrder, err := s.provider.CreateOrder(ctx, bookingID, userID, due, "INR", emailStr, phoneStr)
		if err != nil {
			return nil, err
		}
		gateway = "CASHFREE"
		if _, isMock := s.provider.(*MockPaymentProvider); isMock {
			gateway = "MOCK"
		}
		gatewayOrderID = providerOrder.OrderID
		checkoutURL = providerOrder.CheckoutURL
		paymentSessionID = providerOrder.SessionID
	}

	// Phase 3: fast write transaction under booking row lock, re-verifying state and deduplicating.
	tx2, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx2.Rollback(ctx)

	if err := tx2.QueryRow(ctx,
		`SELECT status, total_amount, COALESCE(paid_amount,0), target_id
		   FROM bookings WHERE id = $1 AND is_deleted = FALSE FOR UPDATE`, bookingID,
	).Scan(&status, &total, &paid, &facilityID); errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.BadRequest("BOOKING_NOT_FOUND", "Booking not found")
	} else if err != nil {
		return nil, err
	}
	if status != "PENDING" && status != "CONFIRMED" {
		return nil, apperr.Conflict("INVALID_STATE", "Booking is not awaiting payment")
	}
	policyNow, err := s.loadPolicyForFacility(ctx, tx2, facilityID)
	if err != nil {
		policyNow = policy
	}
	dueNow, payTypeNow := computeDueAndType(policyNow, total, paid)
	if dueNow <= 0 {
		return nil, apperr.Conflict("ALREADY_PAID", "Booking is already paid")
	}
	// If booking balance changed while the external HTTP call was in flight, avoid persisting mismatched order amount.
	if math.Abs(dueNow-due) > 0.01 {
		return nil, apperr.Conflict("AMOUNT_CHANGED", "Booking payable amount changed; please retry payment")
	}

	var p Payment
	if err := tx2.QueryRow(ctx,
		`SELECT `+ret+` FROM payments WHERE booking_id = $1 AND status = 'PENDING' ORDER BY created_at DESC LIMIT 1`, bookingID,
	).Scan(paymentScanDest(&p)...); err == nil {
		if p.UserID == userID &&
			math.Abs(p.Amount-dueNow) <= 0.01 &&
			p.PaymentType == payTypeNow &&
			strings.TrimSpace(p.PaymentSessionID) != "" &&
			(p.Gateway != "MOCK" || s.isMock()) {
			if err := tx2.Commit(ctx); err != nil {
				return nil, err
			}
			return &p, nil
		}
		if _, err := tx2.Exec(ctx,
			`UPDATE payments
			    SET status = 'FAILED',
			        failure_reason = 'Superseded by updated payable amount or gateway',
			        updated_at = CURRENT_TIMESTAMP
			  WHERE id = $1 AND status = 'PENDING'`, p.ID,
		); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	err = tx2.QueryRow(ctx,
		`INSERT INTO payments (booking_id, user_id, amount, currency, gateway, gateway_order_id, payment_type, checkout_url, payment_session_id)
		 VALUES ($1, $2, $3, 'INR', $4, $5, $6, $7, $8)
		 ON CONFLICT (booking_id) WHERE status = 'PENDING' DO NOTHING
		 RETURNING `+ret,
		bookingID, userID, dueNow, gateway, gatewayOrderID, payTypeNow, checkoutURL, paymentSessionID,
	).Scan(paymentScanDest(&p)...)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another instance inserted a PENDING payment concurrently; return the winner.
		if err := tx2.QueryRow(ctx,
			`SELECT `+ret+` FROM payments WHERE booking_id = $1 AND status = 'PENDING' ORDER BY created_at DESC LIMIT 1`, bookingID,
		).Scan(paymentScanDest(&p)...); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	if err := tx2.Commit(ctx); err != nil {
		return nil, err
	}
	return &p, nil
}

func computeDueAndType(policy Policy, total, paid float64) (float64, string) {
	var due float64
	if paid <= 0 {
		due = policy.DueForBooking(total, 0)
	} else {
		due = policy.RemainingBalance(total, paid)
	}
	if due <= 0 {
		return 0, ""
	}
	payType := "FULL"
	if paid > 0 {
		payType = "BALANCE"
	} else if policy.AdvancePercent > 0 && policy.AdvancePercent < 100 {
		payType = "ADVANCE"
	}
	return due, payType
}

func paymentScanDest(p *Payment) []any {
	return []any{
		&p.ID, &p.BookingID, &p.UserID, &p.Amount, &p.Currency, &p.Status,
		&p.Gateway, &p.GatewayOrderID, &p.GatewayPaymentID, &p.PaymentType,
		&p.CheckoutURL, &p.PaymentSessionID, &p.CreatedAt,
	}
}

func derefPtr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type WebhookPayload struct {
	EventID      string  `json:"eventId"`
	EventType    string  `json:"eventType,omitempty"`
	OrderID      string  `json:"orderId"`
	PaymentID    string  `json:"paymentId"`
	Status       string  `json:"status"`
	Amount       float64 `json:"amount"`
	Currency     string  `json:"currency,omitempty"`
	Reason       string  `json:"reason"`
	RefundID     string  `json:"refundId,omitempty"`
	RefundStatus string  `json:"refundStatus,omitempty"`
}

// VerifySignature checks the raw callback against the configured provider.
func (s *Service) VerifySignature(body []byte, signature string) bool {
	return s.VerifySignatureWithTimestamp(body, signature, "")
}

func (s *Service) VerifySignatureWithTimestamp(body []byte, signature, timestamp string) bool {
	if s == nil {
		return false
	}
	if !s.allowMock && s.isMock() {
		return false
	}
	if s.provider != nil {
		if provider, ok := s.provider.(interface {
			VerifyWebhook(body []byte, signature, timestamp string) bool
		}); ok {
			return provider.VerifyWebhook(body, signature, timestamp)
		}
	}
	if len(s.secret) == 0 {
		return false
	}
	m := hmac.New(sha256.New, s.secret)
	_, _ = m.Write(body)
	want := hex.EncodeToString(m.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}

// HandleWebhook applies a gateway callback exactly once.
func (s *Service) HandleWebhook(ctx context.Context, raw []byte, p WebhookPayload) error {
	if strings.EqualFold(p.EventType, "REFUND_STATUS_WEBHOOK") {
		return s.handleRefundWebhook(ctx, p)
	}
	if p.EventID == "" || p.OrderID == "" {
		return apperr.BadRequest("INVALID_WEBHOOK", "eventId and orderId are required")
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	payload, _ := json.Marshal(p)
	tag, err := tx.Exec(ctx,
		`INSERT INTO payment_webhook_events (event_id, payload) VALUES ($1, $2)
		 ON CONFLICT (event_id) DO NOTHING`, p.EventID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	var paymentID, bookingID, status, currency string
	var amount float64
	if err := tx.QueryRow(ctx,
		`SELECT id, booking_id, status, amount, COALESCE(NULLIF(TRIM(currency), ''), 'INR') FROM payments
		 WHERE gateway_order_id = $1 FOR UPDATE`, p.OrderID,
	).Scan(&paymentID, &bookingID, &status, &amount, &currency); errors.Is(err, pgx.ErrNoRows) {
		// Acknowledge Cashfree dashboard test pings or foreign order events gracefully with 200 OK
		logger.Info("payment webhook: order not found in database (dashboard test ping or foreign order acknowledged)", "orderId", p.OrderID)
		return nil
	} else if err != nil {
		return err
	}
	if status != "PENDING" {
		return nil
	}

	liveBooking := true
	switch p.Status {
	case "SUCCESS":
		if p.Amount > 0 && math.Abs(p.Amount-amount) > 0.01 {
			logger.Warn("payment webhook: amount mismatch rejected", "orderId", p.OrderID, "expected", amount, "received", p.Amount)
			return apperr.BadRequest("AMOUNT_MISMATCH", "Payment webhook amount does not match order amount")
		}
		if cur := strings.TrimSpace(p.Currency); cur != "" && !strings.EqualFold(cur, currency) {
			logger.Warn("payment webhook: currency mismatch rejected", "orderId", p.OrderID, "expected", currency, "received", cur)
			return apperr.BadRequest("CURRENCY_MISMATCH", "Payment webhook currency does not match order currency")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE payments SET status = 'SUCCESS', gateway_payment_id = $2,
			    updated_at = CURRENT_TIMESTAMP WHERE id = $1`, paymentID, p.PaymentID); err != nil {
			return err
		}
		var wasStatus, facilityID string
		var total, paid float64
		if err := tx.QueryRow(ctx,
			`SELECT status, total_amount, COALESCE(paid_amount,0), target_id FROM bookings WHERE id = $1 FOR UPDATE`,
			bookingID,
		).Scan(&wasStatus, &total, &paid, &facilityID); err != nil {
			return err
		}
		if paid+amount > total {
			logger.Warn("payment: overpayment", "bookingId", bookingID, "paymentId", paymentID,
				"total", total, "paidBefore", paid, "amount", amount)
		}
		live := wasStatus == "PENDING" || wasStatus == "CONFIRMED"
		liveBooking = live
		if !live {
			logger.Error("payment: received for a booking that has ended - refund due",
				"bookingId", bookingID, "paymentId", paymentID, "status", wasStatus, "amount", amount)
		}

		policy, err := s.loadPolicyForFacility(ctx, tx, facilityID)
		if err != nil {
			logger.Warn("payment: policy lookup failed in webhook, using default policy", "bookingId", bookingID, "err", err)
			policy = DefaultPolicy()
		}
		confirmThreshold := policy.DueForBooking(total, 0)

		if _, err := tx.Exec(ctx,
			`UPDATE bookings
			    SET paid_amount = CASE WHEN $3 THEN ROUND((COALESCE(paid_amount, 0) + $2)::numeric, 2) ELSE COALESCE(paid_amount, 0) END,
			        status = CASE WHEN $3 AND ROUND((COALESCE(paid_amount, 0) + $2)::numeric, 2) >= $4::numeric THEN 'CONFIRMED' ELSE status END,
			        expires_at = CASE WHEN $3 AND ROUND((COALESCE(paid_amount, 0) + $2)::numeric, 2) >= $4::numeric THEN NULL ELSE expires_at END,
			        updated_at = CURRENT_TIMESTAMP
			  WHERE id = $1`, bookingID, amount, live, confirmThreshold); err != nil {
			return err
		}
		historyReason := "Payment received"
		if !live {
			historyReason = "Late payment received after booking ended - refund initiated"
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO booking_status_history (booking_id, from_status, to_status, reason)
			 SELECT $1, $2, status, $3 FROM bookings WHERE id = $1`,
			bookingID, wasStatus, historyReason); err != nil {
			return err
		}
	case "FAILED":
		if _, err := tx.Exec(ctx,
			`UPDATE payments SET status = 'FAILED', failure_reason = $2,
			    updated_at = CURRENT_TIMESTAMP WHERE id = $1`, paymentID, p.Reason); err != nil {
			return err
		}
	case "PENDING":
		// Non-terminal/flagged webhook states are acknowledged without failing or prematurely confirming.
		logger.Info("payment webhook: non-terminal status acknowledged", "orderId", p.OrderID, "eventType", p.EventType)
	default:
		return apperr.BadRequest("INVALID_STATUS", "status must be SUCCESS or FAILED")
	}

	if _, err := tx.Exec(ctx,
		`UPDATE payment_webhook_events SET processed = TRUE WHERE event_id = $1`, p.EventID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	if p.Status == "SUCCESS" && !liveBooking {
		if _, refErr := s.Refund(context.WithoutCancel(ctx), paymentID, amount, "Late payment received after booking ended", 0, true); refErr != nil {
			logger.Error("payment: automatic refund for late webhook payment failed",
				"bookingId", bookingID, "paymentId", paymentID, "err", refErr)
		}
	}
	if p.Status == "SUCCESS" && liveBooking && s.OnPaid != nil {
		s.OnPaid(ctx, bookingID, paymentID, amount)
	}
	if p.Status == "FAILED" && s.OnFailed != nil {
		s.OnFailed(ctx, bookingID, paymentID, p.Reason)
	}
	return nil
}

func (s *Service) handleRefundWebhook(ctx context.Context, p WebhookPayload) error {
	if p.EventID == "" || p.RefundID == "" {
		return apperr.BadRequest("INVALID_WEBHOOK", "eventId and refundId are required")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	payload, _ := json.Marshal(p)
	tag, err := tx.Exec(ctx,
		`INSERT INTO payment_webhook_events (event_id, payload) VALUES ($1, $2)
		 ON CONFLICT (event_id) DO NOTHING`, p.EventID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	var refundRowID, paymentID, refundStatus, bookingID string
	var refundAmount float64
	if err := tx.QueryRow(ctx,
		`SELECT r.id, r.payment_id, r.status, r.amount, p.booking_id
		   FROM refunds r
		   JOIN payments p ON p.id = r.payment_id
		  WHERE r.gateway_refund_id = $1
		  FOR UPDATE OF r`, p.RefundID,
	).Scan(&refundRowID, &paymentID, &refundStatus, &refundAmount, &bookingID); errors.Is(err, pgx.ErrNoRows) {
		logger.Info("refund webhook: refund not found in database", "refundId", p.RefundID)
		return nil
	} else if err != nil {
		return err
	}

	if refundStatus == "PENDING" {
		switch strings.ToUpper(strings.TrimSpace(p.RefundStatus)) {
		case "SUCCESS":
			if err := applyRefundSuccessTx(ctx, tx, refundRowID, paymentID, bookingID, refundAmount, p.RefundID); err != nil {
				return err
			}
		case "FAILED", "CANCELLED":
			if _, err := tx.Exec(ctx,
				`UPDATE refunds SET status = 'FAILED', updated_at = CURRENT_TIMESTAMP WHERE id = $1`, refundRowID); err != nil {
				return err
			}
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE payment_webhook_events SET processed = TRUE WHERE event_id = $1`, p.EventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func applyRefundSuccessTx(ctx context.Context, tx pgx.Tx, refundID, paymentID, bookingID string, amount float64, gatewayRefundID string) error {
	var paid float64
	if err := tx.QueryRow(ctx,
		`SELECT amount FROM payments WHERE id = $1 FOR UPDATE`, paymentID,
	).Scan(&paid); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE refunds SET status = 'SUCCESS', gateway_refund_id = COALESCE(NULLIF($2, ''), gateway_refund_id),
		    updated_at = CURRENT_TIMESTAMP WHERE id = $1`, refundID, gatewayRefundID); err != nil {
		return err
	}

	var totalRefunded float64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount), 0) FROM refunds WHERE payment_id = $1 AND status = 'SUCCESS'`, paymentID,
	).Scan(&totalRefunded); err != nil {
		return err
	}

	newStatus := "PARTIALLY_REFUNDED"
	if roundCurrency(totalRefunded) >= roundCurrency(paid) {
		newStatus = "REFUNDED"
	}
	if _, err := tx.Exec(ctx,
		`UPDATE payments SET status = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, paymentID, newStatus); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE bookings SET paid_amount = GREATEST(paid_amount - $2, 0), updated_at = CURRENT_TIMESTAMP WHERE id = $1`, bookingID, amount); err != nil {
		return err
	}
	return nil
}

// Refund issues a refund against a successful payment. The total refunded can
// never exceed what was paid.
//
// Uses a two-phase pending-refund reservation so the DB row lock is never held
// across the Cashfree HTTP call.
func (s *Service) Refund(ctx context.Context, paymentID string, amount float64, reason string, callerID int64, isAdmin bool) (string, error) {
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return "", apperr.BadRequest("INVALID_AMOUNT", "Refund amount must be positive")
	}
	if s == nil || s.db == nil {
		return "", apperr.Internal("PAYMENT_SERVICE_UNAVAILABLE", "Payment service is unavailable")
	}
	if !s.allowMock && s.isMock() {
		return "", apperr.Internal("PAYMENT_PROVIDER_UNAVAILABLE", "Payment gateway is not configured")
	}
	amount = roundCurrency(amount)

	// Phase 1: short tx to validate authorization/balance and reserve a PENDING refund row.
	tx1, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx1.Rollback(ctx)

	var paid float64
	var status, bookingID, gateway, gatewayOrderID string
	var venueOwner int64
	if err := tx1.QueryRow(ctx,
		`SELECT p.amount, p.status, p.booking_id, f.owner_id, p.gateway,
		        COALESCE(p.gateway_order_id,'')
		   FROM payments p
		   JOIN bookings b ON b.id = p.booking_id
		   JOIN facilities f ON f.id = b.target_id
		  WHERE p.id = $1 FOR UPDATE OF p`, paymentID,
	).Scan(&paid, &status, &bookingID, &venueOwner, &gateway, &gatewayOrderID); errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.BadRequest("PAYMENT_NOT_FOUND", "Payment not found")
	} else if err != nil {
		return "", err
	}
	if !isAdmin && venueOwner != callerID {
		return "", apperr.BadRequest("PAYMENT_NOT_FOUND", "Payment not found")
	}
	if status != "SUCCESS" && status != "PARTIALLY_REFUNDED" {
		return "", apperr.Conflict("INVALID_STATE", "Only a successful payment can be refunded")
	}

	if gateway == "CASHFREE" && s.isMock() {
		return "", apperr.Internal("PAYMENT_PROVIDER_UNAVAILABLE", "Live payment gateway is required to refund Cashfree payment")
	}

	var alreadyRefunded float64
	if err := tx1.QueryRow(ctx,
		`SELECT COALESCE(sum(amount),0) FROM refunds WHERE payment_id = $1 AND status <> 'FAILED'`, paymentID,
	).Scan(&alreadyRefunded); err != nil {
		return "", err
	}
	if roundCurrency(alreadyRefunded+amount) > roundCurrency(paid) {
		return "", apperr.BadRequest("REFUND_EXCEEDS_PAYMENT", "Refund would exceed the amount paid")
	}

	merchantRefundID := "rfnd_" + randHex(12)
	var refundID string
	if err := tx1.QueryRow(ctx,
		`INSERT INTO refunds (payment_id, amount, reason, status, gateway_refund_id)
		 VALUES ($1, $2, $3, 'PENDING', $4) RETURNING id`,
		paymentID, amount, reason, merchantRefundID,
	).Scan(&refundID); err != nil {
		return "", err
	}
	if err := tx1.Commit(ctx); err != nil {
		return "", err
	}

	// Phase 2: call Cashfree OUTSIDE any DB transaction / row lock.
	gatewayRefundID := merchantRefundID
	gatewayRefundStatus := "SUCCESS"
	if s.provider != nil && gateway == "CASHFREE" {
		providerRefund, callErr := s.provider.Refund(ctx, gatewayOrderID, merchantRefundID, amount, "INR", reason)
		if callErr != nil {
			var ae *apperr.Error
			// Only mark FAILED if gateway explicitly rejected the request; on timeout/5xx keep PENDING for reconciliation.
			if errors.As(callErr, &ae) && ae.Code == "PAYMENT_GATEWAY_REJECTED" {
				_, _ = s.db.Exec(ctx,
					`UPDATE refunds SET status = 'FAILED', updated_at = CURRENT_TIMESTAMP WHERE id = $1`, refundID)
			}
			return "", callErr
		}
		if providerRefund != nil {
			if strings.TrimSpace(providerRefund.RefundID) != "" {
				gatewayRefundID = providerRefund.RefundID
			}
			switch strings.ToUpper(providerRefund.Status) {
			case "SUCCESS":
				gatewayRefundStatus = "SUCCESS"
			case "FAILED", "CANCELLED":
				gatewayRefundStatus = "FAILED"
			default:
				gatewayRefundStatus = "PENDING"
			}
		}
	}

	// Phase 3: short tx to finalize refund status and adjust payment/booking totals if SUCCESS.
	tx2, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx2.Rollback(ctx)

	switch gatewayRefundStatus {
	case "SUCCESS":
		if err := applyRefundSuccessTx(ctx, tx2, refundID, paymentID, bookingID, amount, gatewayRefundID); err != nil {
			return "", err
		}
	default:
		if _, err := tx2.Exec(ctx,
			`UPDATE refunds SET status = $2, gateway_refund_id = $3, updated_at = CURRENT_TIMESTAMP WHERE id = $1`,
			refundID, gatewayRefundStatus, gatewayRefundID); err != nil {
			return "", err
		}
	}
	if err := tx2.Commit(ctx); err != nil {
		return "", err
	}
	return refundID, nil
}

// SyncRefund reconciles a PENDING refund against the payment gateway.
func (s *Service) SyncRefund(ctx context.Context, refundID string, callerID int64, isAdmin bool) (string, error) {
	if s == nil || s.db == nil {
		return "", apperr.Internal("PAYMENT_SERVICE_UNAVAILABLE", "Payment service is unavailable")
	}

	var (
		paymentID, bookingID, status, gateway, gatewayOrderID, gatewayRefundID string
		amount                                                                 float64
		venueOwner                                                             int64
	)
	if err := s.db.QueryRow(ctx,
		`SELECT r.payment_id, p.booking_id, r.status, r.amount, p.gateway,
		        COALESCE(p.gateway_order_id,''), COALESCE(r.gateway_refund_id,''), f.owner_id
		   FROM refunds r
		   JOIN payments p ON p.id = r.payment_id
		   JOIN bookings b ON b.id = p.booking_id
		   JOIN facilities f ON f.id = b.target_id
		  WHERE r.id = $1`, refundID,
	).Scan(&paymentID, &bookingID, &status, &amount, &gateway, &gatewayOrderID, &gatewayRefundID, &venueOwner); errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.BadRequest("REFUND_NOT_FOUND", "Refund not found")
	} else if err != nil {
		return "", err
	}
	if !isAdmin && venueOwner != callerID {
		return "", apperr.BadRequest("REFUND_NOT_FOUND", "Refund not found")
	}
	if status != "PENDING" || s.provider == nil || gateway != "CASHFREE" || gatewayOrderID == "" || gatewayRefundID == "" {
		return status, nil
	}
	if s.isMock() {
		return status, apperr.Internal("PAYMENT_PROVIDER_UNAVAILABLE", "Live payment gateway is required to sync Cashfree refund")
	}

	pr, err := s.provider.GetRefundStatus(ctx, gatewayOrderID, gatewayRefundID)
	if err != nil {
		return "", err
	}
	nextStatus := "PENDING"
	if pr != nil {
		switch strings.ToUpper(strings.TrimSpace(pr.Status)) {
		case "SUCCESS":
			nextStatus = "SUCCESS"
		case "FAILED", "CANCELLED":
			nextStatus = "FAILED"
		}
	}
	if nextStatus == "PENDING" {
		return "PENDING", nil
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var currentStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM refunds WHERE id = $1 FOR UPDATE`, refundID).Scan(&currentStatus); err != nil {
		return "", err
	}
	if currentStatus != "PENDING" {
		return currentStatus, tx.Commit(ctx)
	}
	if nextStatus == "SUCCESS" {
		if err := applyRefundSuccessTx(ctx, tx, refundID, paymentID, bookingID, amount, pr.RefundID); err != nil {
			return "", err
		}
	} else {
		if _, err := tx.Exec(ctx,
			`UPDATE refunds SET status = 'FAILED', updated_at = CURRENT_TIMESTAMP WHERE id = $1`, refundID); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return nextStatus, nil
}

func (s *Service) UpsertPolicy(ctx context.Context, scope, facilityID string, policy Policy) (Policy, error) {
	if s == nil {
		return DefaultPolicy(), nil
	}
	p := policy.normalized()
	if strings.TrimSpace(scope) == "" {
		scope = "MARKETPLACE"
	}

	var rowID string
	if scope == "VENUE" {
		if strings.TrimSpace(facilityID) == "" {
			return DefaultPolicy(), apperr.BadRequest("INVALID_POLICY", "facilityId is required for venue policy")
		}
		if err := s.db.QueryRow(ctx, `
			INSERT INTO payment_policies (scope, facility_id, advance_percent, min_advance_amount, max_advance_amount,
				balance_due_hours_before_event, cancellation_window_hours, cancellation_penalty_percent, is_active, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, TRUE, CURRENT_TIMESTAMP)
			ON CONFLICT (scope, facility_id) WHERE scope = 'VENUE' AND facility_id IS NOT NULL DO UPDATE SET
				advance_percent = EXCLUDED.advance_percent,
				min_advance_amount = EXCLUDED.min_advance_amount,
				max_advance_amount = EXCLUDED.max_advance_amount,
				balance_due_hours_before_event = EXCLUDED.balance_due_hours_before_event,
				cancellation_window_hours = EXCLUDED.cancellation_window_hours,
				cancellation_penalty_percent = EXCLUDED.cancellation_penalty_percent,
				updated_at = CURRENT_TIMESTAMP,
				is_active = TRUE
			RETURNING id::text`,
			scope, facilityID, p.AdvancePercent, p.MinAdvanceAmount, p.MaxAdvanceAmount,
			p.BalanceDueHoursBeforeEvent, p.CancellationWindowHours, p.CancellationPenaltyPercent,
		).Scan(&rowID); err != nil {
			return DefaultPolicy(), err
		}
	} else {
		if err := s.db.QueryRow(ctx, `
			INSERT INTO payment_policies (scope, facility_id, advance_percent, min_advance_amount, max_advance_amount,
				balance_due_hours_before_event, cancellation_window_hours, cancellation_penalty_percent, is_active, updated_at)
			VALUES ($1, NULL, $2, $3, $4, $5, $6, $7, TRUE, CURRENT_TIMESTAMP)
			ON CONFLICT (scope) WHERE scope = 'MARKETPLACE' AND facility_id IS NULL DO UPDATE SET
				advance_percent = EXCLUDED.advance_percent,
				min_advance_amount = EXCLUDED.min_advance_amount,
				max_advance_amount = EXCLUDED.max_advance_amount,
				balance_due_hours_before_event = EXCLUDED.balance_due_hours_before_event,
				cancellation_window_hours = EXCLUDED.cancellation_window_hours,
				cancellation_penalty_percent = EXCLUDED.cancellation_penalty_percent,
				updated_at = CURRENT_TIMESTAMP,
				is_active = TRUE
			RETURNING id::text`,
			scope, p.AdvancePercent, p.MinAdvanceAmount, p.MaxAdvanceAmount,
			p.BalanceDueHoursBeforeEvent, p.CancellationWindowHours, p.CancellationPenaltyPercent,
		).Scan(&rowID); err != nil {
			return DefaultPolicy(), err
		}
	}
	_ = rowID
	return p, nil
}

func (s *Service) ResolvePolicy(ctx context.Context, facilityID string) (Policy, error) {
	if s == nil {
		return DefaultPolicy(), nil
	}
	if strings.TrimSpace(facilityID) == "" {
		return s.Policy(), nil
	}
	return s.LoadPolicyForFacility(ctx, facilityID)
}

func (s *Service) Pool() *pgxpool.Pool {
	if s == nil {
		return nil
	}
	return s.db
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}

// ListForUser returns the caller's payment history.
func (s *Service) ListForUser(ctx context.Context, userID int64) ([]Payment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, booking_id, user_id, amount, currency, status, gateway,
		       gateway_order_id, gateway_payment_id, payment_type,
		       COALESCE(checkout_url,''), COALESCE(payment_session_id,''), created_at
		  FROM payments WHERE user_id = $1 ORDER BY created_at DESC LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.BookingID, &p.UserID, &p.Amount, &p.Currency, &p.Status,
			&p.Gateway, &p.GatewayOrderID, &p.GatewayPaymentID, &p.PaymentType,
			&p.CheckoutURL, &p.PaymentSessionID, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetForUser returns one payment only to its owner or an administrator.
func (s *Service) GetForUser(ctx context.Context, paymentID string, userID int64, isAdmin bool) (*Payment, error) {
	var p Payment
	query := `SELECT id, booking_id, user_id, amount, currency, status, gateway,
	                 gateway_order_id, gateway_payment_id, payment_type,
	                 COALESCE(checkout_url,''), COALESCE(payment_session_id,''), created_at
	            FROM payments WHERE id = $1`
	if !isAdmin {
		query += ` AND user_id = $2`
		if err := s.db.QueryRow(ctx, query, paymentID, userID).Scan(
			&p.ID, &p.BookingID, &p.UserID, &p.Amount, &p.Currency, &p.Status,
			&p.Gateway, &p.GatewayOrderID, &p.GatewayPaymentID, &p.PaymentType,
			&p.CheckoutURL, &p.PaymentSessionID, &p.CreatedAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperr.BadRequest("PAYMENT_NOT_FOUND", "Payment not found")
			}
			return nil, err
		}
	} else if err := s.db.QueryRow(ctx, query, paymentID).Scan(
		&p.ID, &p.BookingID, &p.UserID, &p.Amount, &p.Currency, &p.Status,
		&p.Gateway, &p.GatewayOrderID, &p.GatewayPaymentID, &p.PaymentType,
		&p.CheckoutURL, &p.PaymentSessionID, &p.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.BadRequest("PAYMENT_NOT_FOUND", "Payment not found")
		}
		return nil, err
	}
	return &p, nil
}

// Sync asks the provider for the authoritative order status. This supplements,
// and never replaces, signed webhook delivery.
func (s *Service) Sync(ctx context.Context, paymentID string, userID int64, isAdmin bool) (*Payment, error) {
	p, err := s.GetForUser(ctx, paymentID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	if p.Status != "PENDING" || s.provider == nil || p.GatewayOrderID == nil {
		return p, nil
	}
	if p.Gateway == "CASHFREE" && s.isMock() {
		return nil, apperr.Internal("PAYMENT_PROVIDER_UNAVAILABLE", "Live payment gateway is required to sync Cashfree order")
	}
	status, err := s.provider.GetOrderStatus(ctx, *p.GatewayOrderID)
	if err != nil {
		return nil, err
	}
	switch strings.ToUpper(status.Status) {
	case "PAID", "SUCCESS", "COMPLETED":
		expectedCur := strings.TrimSpace(p.Currency)
		if expectedCur == "" {
			expectedCur = "INR"
		}
		if cur := strings.TrimSpace(status.Currency); cur != "" && !strings.EqualFold(cur, expectedCur) {
			return nil, apperr.BadRequest("CURRENCY_MISMATCH", "Gateway order currency mismatch")
		}
		syncAmount := status.Amount
		if p.Gateway == "CASHFREE" {
			if syncAmount <= 0 || math.Abs(syncAmount-p.Amount) > 0.01 {
				return nil, apperr.BadRequest("AMOUNT_MISMATCH", "Gateway order amount mismatch")
			}
		} else {
			if syncAmount > 0 && math.Abs(syncAmount-p.Amount) > 0.01 {
				return nil, apperr.BadRequest("AMOUNT_MISMATCH", "Gateway order amount mismatch")
			}
			if syncAmount <= 0 {
				syncAmount = p.Amount
			}
		}
		eventID := fmt.Sprintf("sync:%s:SUCCESS", paymentID)
		if err := s.HandleWebhook(ctx, nil, WebhookPayload{
			EventID: eventID, OrderID: *p.GatewayOrderID,
			PaymentID: "sync:" + paymentID, Status: "SUCCESS", Amount: syncAmount, Currency: expectedCur,
		}); err != nil {
			return nil, err
		}
	case "FAILED", "CANCELLED", "EXPIRED", "USER_DROPPED":
		eventID := fmt.Sprintf("sync:%s:FAILED", paymentID)
		if err := s.HandleWebhook(ctx, nil, WebhookPayload{
			EventID: eventID, OrderID: *p.GatewayOrderID,
			PaymentID: "sync:" + paymentID, Status: "FAILED", Reason: status.Status,
		}); err != nil {
			return nil, err
		}
	}
	return s.GetForUser(ctx, paymentID, userID, isAdmin)
}

// SyncByOrderOrPaymentID verifies payment status directly with Cashfree using either
// the Cashfree order_id (gateway_order_id) or the internal payment UUID.
func (s *Service) SyncByOrderOrPaymentID(ctx context.Context, orderOrPaymentID string, userID int64, isAdmin bool) (*Payment, error) {
	id := strings.TrimSpace(orderOrPaymentID)
	if id == "" {
		return nil, apperr.BadRequest("VALIDATION_ERROR", "orderId is required")
	}
	var paymentID string
	query := `SELECT id FROM payments WHERE (id::text = $1 OR gateway_order_id = $1)`
	args := []any{id}
	if !isAdmin {
		query += ` AND user_id = $2`
		args = append(args, userID)
	}
	query += ` ORDER BY created_at DESC LIMIT 1`
	if err := s.db.QueryRow(ctx, query, args...).Scan(&paymentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.BadRequest("PAYMENT_NOT_FOUND", "Payment order not found")
		}
		return nil, err
	}
	return s.Sync(ctx, paymentID, userID, isAdmin)
}

// RefundBooking refunds up to the policy-calculated amount across successful
// payments for a cancelled or rejected booking.
func (s *Service) RefundBooking(ctx context.Context, bookingID, facilityID string, totalAmount, paidAmount float64, eventStart time.Time, reason string, fullRefund bool) error {
	if s == nil || s.db == nil || paidAmount <= 0 {
		return nil
	}
	refundable := roundCurrency(paidAmount)
	if !fullRefund {
		policy, err := s.loadPolicyForFacility(ctx, s.db, facilityID)
		if err != nil {
			policy = s.Policy()
		}
		refundable, _ = policy.RefundForCancellation(totalAmount, paidAmount, time.Now().UTC(), eventStart)
	}
	if refundable <= 0 {
		return nil
	}
	rows, err := s.db.Query(ctx,
		`SELECT id, amount FROM payments
		  WHERE booking_id = $1 AND status IN ('SUCCESS', 'PARTIALLY_REFUNDED')
		  ORDER BY created_at DESC`, bookingID)
	if err != nil {
		return err
	}
	type payRow struct {
		id     string
		amount float64
	}
	var targets []payRow
	for rows.Next() {
		var r payRow
		if scanErr := rows.Scan(&r.id, &r.amount); scanErr != nil {
			rows.Close()
			return scanErr
		}
		targets = append(targets, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Booking cancelled refund"
	}
	if len([]rune(reason)) > 255 {
		reason = string([]rune(reason)[:255])
	}
	remaining := refundable
	for _, p := range targets {
		if remaining <= 0 {
			break
		}
		var alreadyRefunded float64
		_ = s.db.QueryRow(ctx,
			`SELECT COALESCE(SUM(amount), 0) FROM refunds WHERE payment_id = $1 AND status <> 'FAILED'`,
			p.id).Scan(&alreadyRefunded)
		avail := roundCurrency(p.amount - alreadyRefunded)
		if avail <= 0 {
			continue
		}
		chunk := avail
		if chunk > remaining {
			chunk = remaining
		}
		if _, refErr := s.Refund(ctx, p.id, chunk, reason, 0, true); refErr != nil {
			logger.Error("payment: automatic booking refund failed", "bookingId", bookingID, "paymentId", p.id, logger.Err(refErr))
			continue
		}
		remaining = roundCurrency(remaining - chunk)
	}
	return nil
}
