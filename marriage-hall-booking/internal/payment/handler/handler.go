package handler

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/payment/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

type Handler struct {
	svc              *service.Service
	signer           *jwt.Signer
	paymentReturnURL string
}

func New(svc *service.Service, signer *jwt.Signer) *Handler {
	return &Handler{svc: svc, signer: signer}
}

// SetPaymentReturnURL sets an allowlisted frontend return URL for browser redirects.
func (h *Handler) SetPaymentReturnURL(raw string) {
	if h == nil {
		return
	}
	h.paymentReturnURL = strings.TrimSpace(raw)
}

func isAdminOrSuper(r *http.Request) bool {
	return middleware.HasRole(r.Context(), domain.RoleAdmin) || middleware.HasRole(r.Context(), domain.RoleSuperAdmin)
}

func (h *Handler) Register(mux *http.ServeMux) {
	auth := middleware.RequireAuth(h.signer)
	mux.Handle("POST /api/v1/payments/create", auth(http.HandlerFunc(h.create)))
	mux.Handle("POST /api/v1/payments/create-order", auth(http.HandlerFunc(h.createOrder)))
	mux.Handle("POST /api/payments/create-order", auth(http.HandlerFunc(h.createOrder)))

	// The webhook is called by the gateway, not a logged-in user, so it is
	// authenticated by HMAC signature instead of a JWT.
	mux.HandleFunc("POST /api/v1/payments/webhook", h.webhook)

	// Browser redirect/landing endpoint when Cashfree web checkout returns.
	mux.HandleFunc("GET /api/v1/payments/return", h.paymentReturn)
	mux.HandleFunc("GET /payments/return", h.paymentReturn)

	adminOrOwner := middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin, domain.RoleHallOwner)
	mux.Handle("POST /api/v1/refunds/{paymentId}", middleware.Chain(
		http.HandlerFunc(h.refund), auth, adminOrOwner))
	mux.Handle("POST /api/v1/refunds/{refundId}/sync", middleware.Chain(
		http.HandlerFunc(h.syncRefund), auth, adminOrOwner))

	mux.Handle("GET /api/v1/payments", auth(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/v1/payments/{paymentId}", auth(http.HandlerFunc(h.get)))
	mux.Handle("POST /api/v1/payments/{paymentId}/sync", auth(http.HandlerFunc(h.sync)))
	mux.Handle("GET /api/v1/payments/verify/{orderId}", auth(http.HandlerFunc(h.verifyOrder)))
	mux.Handle("GET /api/payments/verify/{orderId}", auth(http.HandlerFunc(h.verifyOrder)))
}

type createReq struct {
	BookingID      string `json:"bookingId"`
	BookingIDSnake string `json:"booking_id"`
}

func (r createReq) bookingID() string {
	if strings.TrimSpace(r.BookingID) != "" {
		return strings.TrimSpace(r.BookingID)
	}
	return strings.TrimSpace(r.BookingIDSnake)
}

type paymentOrderResponse struct {
	*service.Payment
	OrderID          string `json:"order_id"`
	PaymentSessionID string `json:"payment_session_id"`
	Environment      string `json:"environment"`
	IsPaid           bool   `json:"is_paid"`
}

func toOrderResponse(p *service.Payment, env string) paymentOrderResponse {
	orderID := ""
	if p.GatewayOrderID != nil {
		orderID = *p.GatewayOrderID
	}
	return paymentOrderResponse{
		Payment:          p,
		OrderID:          orderID,
		PaymentSessionID: p.PaymentSessionID,
		Environment:      env,
		IsPaid:           p.Status == "SUCCESS",
	}
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	bookingID := req.bookingID()
	if !httpx.ValidUUID(bookingID) {
		response.Error(w, http.StatusBadRequest, "A valid bookingId is required", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	p, err := h.svc.Create(r.Context(), userID, bookingID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment created successfully", p)
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	bookingID := req.bookingID()
	if !httpx.ValidUUID(bookingID) {
		response.Error(w, http.StatusBadRequest, "A valid bookingId is required", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	p, err := h.svc.Create(r.Context(), userID, bookingID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment order created successfully", toOrderResponse(p, h.svc.Environment()))
}

func jsonID(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return strings.TrimSpace(t.String())
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return ""
	}
}

func jsonFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func normalizeWebhookPayload(body []byte) (service.WebhookPayload, error) {
	var envelope map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&envelope); err != nil {
		return service.WebhookPayload{}, err
	}

	var p service.WebhookPayload
	if err := json.Unmarshal(body, &p); err == nil && p.OrderID != "" {
		return p, nil
	}

	eventType := jsonID(envelope["type"])
	if eventType == "" {
		eventType = jsonID(envelope["event_type"])
	}
	p.EventType = eventType

	data, _ := envelope["data"].(map[string]any)
	order, _ := data["order"].(map[string]any)
	payment, _ := data["payment"].(map[string]any)
	refund, _ := data["refund"].(map[string]any)
	if order == nil {
		order = map[string]any{}
	}
	if payment == nil {
		payment = map[string]any{}
	}
	if refund == nil {
		refund = map[string]any{}
	}

	p.EventID = jsonID(envelope["event_id"])
	if p.EventID == "" {
		p.EventID = jsonID(envelope["id"])
	}

	if strings.EqualFold(eventType, "REFUND_STATUS_WEBHOOK") || len(refund) > 0 {
		p.EventType = "REFUND_STATUS_WEBHOOK"
		p.OrderID = jsonID(refund["order_id"])
		if p.OrderID == "" {
			p.OrderID = jsonID(order["order_id"])
		}
		p.RefundID = jsonID(refund["cf_refund_id"])
		if p.RefundID == "" {
			p.RefundID = jsonID(refund["refund_id"])
		}
		switch strings.ToUpper(jsonID(refund["refund_status"])) {
		case "SUCCESS":
			p.RefundStatus = "SUCCESS"
		case "FAILED", "CANCELLED":
			p.RefundStatus = "FAILED"
		default:
			p.RefundStatus = "PENDING"
		}
		if amt, ok := jsonFloat(refund["refund_amount"]); ok {
			p.Amount = amt
		}
		if p.EventID == "" {
			p.EventID = "refund:" + p.RefundID + ":" + p.RefundStatus
		}
		p.Reason = jsonID(refund["status_description"])
		return p, nil
	}

	p.OrderID = jsonID(order["order_id"])
	p.PaymentID = jsonID(payment["cf_payment_id"])
	if p.PaymentID == "" {
		p.PaymentID = jsonID(payment["payment_id"])
	}
	p.Status = ""
	status := strings.ToUpper(jsonID(payment["payment_status"]))
	switch status {
	case "SUCCESS":
		p.Status = "SUCCESS"
	case "FAILED", "USER_DROPPED", "CANCELLED", "VOID":
		p.Status = "FAILED"
	case "PENDING", "FLAGGED":
		p.Status = "PENDING"
	}
	if p.Status == "" {
		switch {
		case strings.Contains(strings.ToUpper(eventType), "SUCCESS"):
			p.Status = "SUCCESS"
		case strings.Contains(strings.ToUpper(eventType), "FAILED"):
			p.Status = "FAILED"
		case eventType != "":
			p.Status = "PENDING"
		}
	}
	p.Currency = strings.ToUpper(strings.TrimSpace(jsonID(payment["payment_currency"])))
	if p.Currency == "" {
		p.Currency = strings.ToUpper(strings.TrimSpace(jsonID(order["order_currency"])))
	}
	if p.Currency == "" {
		p.Currency = strings.ToUpper(strings.TrimSpace(jsonID(envelope["currency"])))
	}
	if amount, ok := jsonFloat(payment["payment_amount"]); ok {
		p.Amount = amount
	} else if amount, ok := jsonFloat(order["order_amount"]); ok {
		p.Amount = amount
	}
	if p.EventID == "" {
		p.EventID = p.OrderID + ":" + p.PaymentID
	}
	p.Reason = jsonID(payment["payment_message"])
	return p, nil
}

func isDashboardTestPing(body []byte) bool {
	var probe map[string]any
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	// Never bypass HMAC if actual order/payment/refund data is present.
	if _, hasData := probe["data"]; hasData {
		return false
	}
	probeType, _ := probe["type"].(string)
	probeEvent, _ := probe["event"].(string)
	return strings.EqualFold(strings.TrimSpace(probeType), "TEST_NOTIFICATION") ||
		strings.EqualFold(strings.TrimSpace(probeEvent), "TEST")
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Malformed request body", "MALFORMED_JSON")
		return
	}

	// 1. Acknowledge empty ping or health check from dashboard
	if len(strings.TrimSpace(string(body))) == 0 {
		response.OK(w, "Webhook endpoint active", nil)
		return
	}

	// 2. Acknowledge explicit dashboard test pings that carry no payment/order payload
	if isDashboardTestPing(body) {
		response.OK(w, "Test webhook acknowledged", nil)
		return
	}

	// 3. For real payment/refund notifications, verify HMAC signature + timestamp freshness
	signature := r.Header.Get("x-webhook-signature")
	if signature == "" {
		signature = r.Header.Get("X-Signature")
	}
	timestamp := r.Header.Get("x-webhook-timestamp")
	if !h.svc.VerifySignatureWithTimestamp(body, signature, timestamp) {
		response.Error(w, http.StatusUnauthorized, "Invalid signature", "INVALID_SIGNATURE")
		return
	}
	p, err := normalizeWebhookPayload(body)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Malformed request body", "MALFORMED_JSON")
		return
	}
	if p.Status == "PENDING" || (strings.EqualFold(p.EventType, "REFUND_STATUS_WEBHOOK") && p.RefundStatus == "PENDING") {
		response.OK(w, "Webhook acknowledged", nil)
		return
	}
	if err := h.svc.HandleWebhook(r.Context(), body, p); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Webhook processed", nil)
}

func (h *Handler) refund(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("paymentId")
	if !httpx.ValidUUID(paymentID) {
		response.Error(w, http.StatusBadRequest, "Invalid payment id", "VALIDATION_ERROR")
		return
	}
	amount, err := strconv.ParseFloat(r.URL.Query().Get("amount"), 64)
	if err != nil || amount <= 0 { // NaN/Inf are refused in the service
		response.Error(w, http.StatusBadRequest, "A positive amount is required", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	reason := strings.TrimSpace(r.URL.Query().Get("reason"))
	if utf8.RuneCountInString(reason) > 255 {
		response.Error(w, http.StatusBadRequest, "Refund reason must be at most 255 characters", "VALIDATION_ERROR")
		return
	}
	id, err := h.svc.Refund(r.Context(), paymentID, amount, reason,
		userID, isAdminOrSuper(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Refund processed successfully", map[string]string{"refundId": id})
}

func (h *Handler) syncRefund(w http.ResponseWriter, r *http.Request) {
	refundID := r.PathValue("refundId")
	if !httpx.ValidUUID(refundID) {
		response.Error(w, http.StatusBadRequest, "Invalid refund id", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	status, err := h.svc.SyncRefund(r.Context(), refundID, userID, isAdminOrSuper(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Refund status synchronized", map[string]string{"refundId": refundID, "status": status})
}

func (h *Handler) paymentReturn(w http.ResponseWriter, r *http.Request) {
	orderID := strings.TrimSpace(r.URL.Query().Get("order_id"))
	if h.paymentReturnURL != "" {
		if target, err := url.Parse(h.paymentReturnURL); err == nil && (target.Scheme == "https" || target.Scheme == "http") && target.Host != "" {
			q := target.Query()
			if orderID != "" {
				q.Set("order_id", orderID)
			}
			target.RawQuery = q.Encode()
			http.Redirect(w, r, target.String(), http.StatusFound)
			return
		}
	}
	safeOrder := html.EscapeString(orderID)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("<!doctype html><html><body><h2>Payment Processing</h2><p>Order: " + safeOrder + "</p><p>You may return to the app to view your updated booking status.</p></body></html>"))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserID(r.Context())
	payments, err := h.svc.ListForUser(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payments retrieved successfully", payments)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("paymentId")
	if !httpx.ValidUUID(paymentID) {
		response.Error(w, http.StatusBadRequest, "Invalid payment id", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	isAdmin := middleware.HasRole(r.Context(), domain.RoleAdmin) || middleware.HasRole(r.Context(), domain.RoleSuperAdmin)
	payment, err := h.svc.GetForUser(r.Context(), paymentID, userID, isAdmin)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment retrieved successfully", payment)
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("paymentId")
	if !httpx.ValidUUID(paymentID) {
		response.Error(w, http.StatusBadRequest, "Invalid payment id", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	isAdmin := middleware.HasRole(r.Context(), domain.RoleAdmin) || middleware.HasRole(r.Context(), domain.RoleSuperAdmin)
	payment, err := h.svc.Sync(r.Context(), paymentID, userID, isAdmin)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment status synchronized", payment)
}

func (h *Handler) verifyOrder(w http.ResponseWriter, r *http.Request) {
	orderID := strings.TrimSpace(r.PathValue("orderId"))
	if orderID == "" {
		response.Error(w, http.StatusBadRequest, "A valid orderId is required", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	isAdmin := middleware.HasRole(r.Context(), domain.RoleAdmin) || middleware.HasRole(r.Context(), domain.RoleSuperAdmin)
	payment, err := h.svc.SyncByOrderOrPaymentID(r.Context(), orderID, userID, isAdmin)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment verified successfully", toOrderResponse(payment, h.svc.Environment()))
}
