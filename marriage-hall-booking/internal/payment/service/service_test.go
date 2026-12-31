package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/migrations"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
)

func TestService_ComputeDueAmount(t *testing.T) {
	svc := New(nil, nil, "wh-secret")
	svc.SetPolicy(Policy{
		AdvancePercent:   40,
		MinAdvanceAmount: 1000,
		MaxAdvanceAmount: 10000,
	})

	// Unpaid booking of 10,000 -> 40% = 4,000
	due := svc.ComputeDueAmount(10000, 0)
	if due != 4000 {
		t.Fatalf("expected due 4000, got %.2f", due)
	}

	// Unpaid booking of 1,000 -> 40% is 400, but min advance is 1000
	dueMin := svc.ComputeDueAmount(1000, 0)
	if dueMin != 1000 {
		t.Fatalf("expected due 1000 (min advance), got %.2f", dueMin)
	}

	// Partially paid booking (paid 4,000 of 10,000) -> remaining balance 6,000
	dueBalance := svc.ComputeDueAmount(10000, 4000)
	if dueBalance != 6000 {
		t.Fatalf("expected remaining balance 6000, got %.2f", dueBalance)
	}

	// Fully paid booking -> 0 due
	duePaid := svc.ComputeDueAmount(10000, 10000)
	if duePaid != 0 {
		t.Fatalf("expected due 0, got %.2f", duePaid)
	}
}

func TestService_ProviderWiring(t *testing.T) {
	svc := New(nil, nil, "wh-secret")
	if svc.provider == nil {
		t.Fatal("expected default mock provider to be configured")
	}

	customMock := NewMockPaymentProvider()
	customMock.MockStatus = "ACTIVE"
	customMock.AllowMagicSignatures = true
	svc.SetCashfreeClient(customMock)

	if svc.provider != customMock {
		t.Fatal("SetCashfreeClient did not set provider")
	}

	// Verify signature pass-through to provider
	if !svc.VerifySignature([]byte("{}"), "mock-valid-signature") {
		t.Fatal("VerifySignature should delegate to provider")
	}
}

func TestService_EnforceProductionRejectsMock(t *testing.T) {
	svc := New(nil, nil, "wh-secret-long-enough")
	if err := svc.EnforceProduction(); err == nil {
		t.Fatal("expected EnforceProduction to reject MockPaymentProvider")
	}
	if svc.VerifySignature([]byte("{}"), "mock-valid-signature") {
		t.Fatal("VerifySignature must fail closed in production mode when provider is mock")
	}
	if _, err := svc.Create(context.Background(), 1, "bk-1"); err == nil {
		t.Fatal("Create must fail when mock is disallowed")
	} else {
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "PAYMENT_PROVIDER_UNAVAILABLE" {
			t.Fatalf("want PAYMENT_PROVIDER_UNAVAILABLE, got %v", err)
		}
	}

	svcNoSecret := New(nil, nil, "")
	svcNoSecret.SetCashfreeClient(NewCashfreeClient("production", "123", "cfsk_ma_prod_1", "wh_1234567890123456", "https://api.cashfree.com", "https://api.example.com"))
	if err := svcNoSecret.EnforceProduction(); err == nil {
		t.Fatal("expected EnforceProduction to reject empty webhook secret")
	}

	svcValid := New(nil, nil, "wh_1234567890123456")
	svcValid.SetCashfreeClient(NewCashfreeClient("production", "123", "cfsk_ma_prod_1", "wh_1234567890123456", "https://api.cashfree.com", "https://api.example.com"))
	if err := svcValid.EnforceProduction(); err != nil {
		t.Fatalf("expected valid production provider to pass EnforceProduction, got %v", err)
	}
}

func openPaymentTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run payment DB tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := database.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("db connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, migrations.FS, "."); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

func TestService_UpsertPolicyMarketplaceSingleRowDB(t *testing.T) {
	pool := openPaymentTestDB(t)
	ctx := context.Background()
	svc := New(pool, nil, "wh-secret")

	for _, pct := range []float64{25, 35, 40, 25} {
		if _, err := svc.UpsertPolicy(ctx, "MARKETPLACE", "", Policy{
			AdvancePercent:             pct,
			BalanceDueHoursBeforeEvent: 72,
			CancellationWindowHours:    168,
			CancellationPenaltyPercent: 25,
		}); err != nil {
			t.Fatalf("UpsertPolicy(%v): %v", pct, err)
		}
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM payment_policies WHERE scope = 'MARKETPLACE' AND facility_id IS NULL`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 MARKETPLACE policy row, got %d", count)
	}
}

func TestService_DynamicThresholdConcurrencyAndRefundWebhookDB(t *testing.T) {
	pool := openPaymentTestDB(t)
	ctx := context.Background()

	// Insert isolated user/facility fixtures so parallel test packages deleting
	// their own temporary rows cannot cause FK violations on bookings_target_id_fkey.
	email := fmt.Sprintf("payment-policy-%d@test.local", time.Now().UnixNano())
	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (full_name, email, password_hash, status)
		 VALUES ('Policy Tester', $1, 'x', 'ACTIVE') RETURNING id`, email).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	var facilityID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO facilities (owner_id, name, type, base_price_per_day, status)
		 VALUES ($1, 'Policy Test Hall', 'MARRIAGE_HALL', 10000.00, 'APPROVED') RETURNING id`,
		userID).Scan(&facilityID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM payment_policies WHERE scope = 'VENUE' AND facility_id = $1`, facilityID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM facilities WHERE id = $1`, facilityID)
	})

	var bookingID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO bookings (user_id, target_type, target_id, check_in, check_out, slot_type, total_amount, paid_amount, status, guest_name, guest_email, guest_phone)
		 VALUES ($1, 'HALL', $2, '2026-12-30', '2026-12-31', 'FULL_DAY', 10000.00, 0.00, 'PENDING', 'Policy Tester', $3, '9876543210')
		 RETURNING id`, userID, facilityID, email).Scan(&bookingID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM refunds WHERE payment_id IN (SELECT id FROM payments WHERE booking_id = $1)`, bookingID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM payments WHERE booking_id = $1`, bookingID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM booking_status_history WHERE booking_id = $1`, bookingID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM bookings WHERE id = $1`, bookingID)
	})

	svc := New(pool, nil, "wh-secret")
	// Set venue advance_percent to 40% (not hardcoded 25%).
	if _, err := svc.UpsertPolicy(ctx, "VENUE", facilityID, Policy{
		AdvancePercent:             40,
		BalanceDueHoursBeforeEvent: 72,
		CancellationWindowHours:    168,
		CancellationPenaltyPercent: 25,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Concurrency: 8 parallel Create calls produce exactly 1 PENDING payment row.
	var wg sync.WaitGroup
	results := make([]*Payment, 8)
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.Create(ctx, userID, bookingID)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Create[%d] failed: %v", i, err)
		}
		if results[i].Amount != 4000 {
			t.Fatalf("expected 40%% due=4000, got %.2f", results[i].Amount)
		}
	}
	var pendingCount int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM payments WHERE booking_id = $1 AND status = 'PENDING'`, bookingID).Scan(&pendingCount)
	if pendingCount != 1 {
		t.Fatalf("expected 1 PENDING payment row, got %d", pendingCount)
	}

	// 2. Partial payment (2500 < 4000 threshold) must NOT confirm booking when venue advance_percent=40.
	_, _ = pool.Exec(ctx, `UPDATE payments SET amount = 2500 WHERE id = $1`, results[0].ID)
	if err := svc.HandleWebhook(ctx, nil, WebhookPayload{
		EventID:   "evt_partial_" + bookingID,
		OrderID:   *results[0].GatewayOrderID,
		PaymentID: "cf_pay_partial",
		Status:    "SUCCESS",
		Amount:    2500,
	}); err != nil {
		t.Fatal(err)
	}
	var statusAfter25 string
	_ = pool.QueryRow(ctx, `SELECT status FROM bookings WHERE id = $1`, bookingID).Scan(&statusAfter25)
	if statusAfter25 != "PENDING" {
		t.Fatalf("expected booking to stay PENDING after 25%% payment under 40%% policy, got %s", statusAfter25)
	}

	// 3. Remaining advance payment brings paid to 4000 (>= 40% threshold) -> CONFIRMED.
	p2, err := svc.Create(ctx, userID, bookingID)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE payments SET amount = 1500 WHERE id = $1`, p2.ID)
	if err := svc.HandleWebhook(ctx, nil, WebhookPayload{
		EventID:   "evt_adv_" + bookingID,
		OrderID:   *p2.GatewayOrderID,
		PaymentID: "cf_pay_adv",
		Status:    "SUCCESS",
		Amount:    1500,
	}); err != nil {
		t.Fatal(err)
	}
	var statusAfter40 string
	_ = pool.QueryRow(ctx, `SELECT status FROM bookings WHERE id = $1`, bookingID).Scan(&statusAfter40)
	if statusAfter40 != "CONFIRMED" {
		t.Fatalf("expected booking CONFIRMED at 40%% threshold, got %s", statusAfter40)
	}

	// 4. Concurrent Refund protection: 4 parallel 1500 refunds against 2500 payment -> at most 1 succeeds.
	var rwg sync.WaitGroup
	rSuccess := 0
	var mu sync.Mutex
	for i := 0; i < 4; i++ {
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			if _, rErr := svc.Refund(ctx, results[0].ID, 1500, "cancel", userID, true); rErr == nil {
				mu.Lock()
				rSuccess++
				mu.Unlock()
			}
		}()
	}
	rwg.Wait()
	if rSuccess != 1 {
		t.Fatalf("expected exactly 1 concurrent refund of 1500 on 2500 payment to succeed, got %d", rSuccess)
	}

	// 5. REFUND_STATUS_WEBHOOK reconciles a PENDING refund row idempotently.
	var pendingRefundID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO refunds (payment_id, amount, reason, status, gateway_refund_id)
		 VALUES ($1, 1000, 'async', 'PENDING', 'cfr_async_1') RETURNING id`,
		results[0].ID).Scan(&pendingRefundID); err != nil {
		t.Fatal(err)
	}
	wh := WebhookPayload{
		EventID:      "evt_ref_" + pendingRefundID,
		EventType:    "REFUND_STATUS_WEBHOOK",
		RefundID:     "cfr_async_1",
		RefundStatus: "SUCCESS",
		Amount:       1000,
	}
	if err := svc.HandleWebhook(ctx, nil, wh); err != nil {
		t.Fatalf("HandleWebhook refund failed: %v", err)
	}
	// Replay must be idempotent.
	if err := svc.HandleWebhook(ctx, nil, wh); err != nil {
		t.Fatalf("HandleWebhook refund replay failed: %v", err)
	}
	var refStatus, payStatus string
	_ = pool.QueryRow(ctx, `SELECT status FROM refunds WHERE id = $1`, pendingRefundID).Scan(&refStatus)
	_ = pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, results[0].ID).Scan(&payStatus)
	if refStatus != "SUCCESS" || payStatus != "REFUNDED" {
		t.Fatalf("expected refund SUCCESS and payment REFUNDED, got refund=%s payment=%s", refStatus, payStatus)
	}
}

func TestService_DefaultPolicyFallback(t *testing.T) {
	var nilSvc *Service
	if nilSvc.ComputeDueAmount(1000, 0) != 0 {
		t.Fatal("nil service should safely return 0")
	}

	svc := New(nil, nil, "")
	p := svc.Policy()
	if p.AdvancePercent != 25 {
		t.Fatalf("expected default advance percent 25, got %.2f", p.AdvancePercent)
	}
	if due := svc.ComputeDueAmount(10000, 0); due != 2500 {
		t.Fatalf("expected 25%% advance due 2500, got %.2f", due)
	}

	resolved, err := svc.ResolvePolicy(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolved.AdvancePercent != 25 {
		t.Fatalf("expected resolved advance percent 25, got %.2f", resolved.AdvancePercent)
	}

	// Explicit 0% policy must be preserved when SetPolicy is called explicitly.
	svc.SetPolicy(Policy{AdvancePercent: 0})
	if got := svc.Policy().AdvancePercent; got != 0 {
		t.Fatalf("expected explicit 0%% policy to be preserved, got %.2f", got)
	}
}

func TestPolicyValidate_RejectsInvalidBounds(t *testing.T) {
	if err := (Policy{MinAdvanceAmount: -1}).Validate(); err == nil {
		t.Fatal("expected negative minAdvanceAmount to fail")
	}
	if err := (Policy{MaxAdvanceAmount: -1}).Validate(); err == nil {
		t.Fatal("expected negative maxAdvanceAmount to fail")
	}
	if err := (Policy{MinAdvanceAmount: 5000, MaxAdvanceAmount: 1000}).Validate(); err == nil {
		t.Fatal("expected minAdvanceAmount > maxAdvanceAmount to fail")
	}
	if err := (Policy{AdvancePercent: 0, MinAdvanceAmount: 0, MaxAdvanceAmount: 0}).Validate(); err != nil {
		t.Fatalf("expected explicit 0%% policy to validate, got %v", err)
	}
}
