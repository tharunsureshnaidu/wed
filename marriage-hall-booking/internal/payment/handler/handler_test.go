package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/migrations"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/payment/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestNormalizeWebhookPayload(t *testing.T) {
	// 1. Official Cashfree PG Webhook payload structure
	cfJSON := `{
		"data": {
			"order": {
				"order_id": "ord_test_001",
				"order_amount": 12500.00,
				"order_currency": "INR"
			},
			"payment": {
				"cf_payment_id": "cf_pay_9988",
				"payment_status": "SUCCESS",
				"payment_amount": 12500.00,
				"payment_message": "Payment succeeded via UPI"
			}
		},
		"event_time": "2026-11-20T12:00:00Z",
		"type": "PAYMENT_SUCCESS_WEBHOOK"
	}`

	p, err := normalizeWebhookPayload([]byte(cfJSON))
	if err != nil {
		t.Fatalf("unexpected error normalizing Cashfree payload: %v", err)
	}
	if p.OrderID != "ord_test_001" {
		t.Errorf("got OrderID %q, want ord_test_001", p.OrderID)
	}
	if p.PaymentID != "cf_pay_9988" {
		t.Errorf("got PaymentID %q, want cf_pay_9988", p.PaymentID)
	}
	if p.Status != "SUCCESS" {
		t.Errorf("got Status %q, want SUCCESS", p.Status)
	}
	if p.Amount != 12500.00 {
		t.Errorf("got Amount %v, want 12500.00", p.Amount)
	}
	if p.EventID != "ord_test_001:cf_pay_9988" {
		t.Errorf("got EventID %q, want ord_test_001:cf_pay_9988", p.EventID)
	}

	// 2. Failure webhook payload
	failJSON := `{
		"data": {
			"order": {
				"order_id": "ord_fail_002",
				"order_amount": 5000.00
			},
			"payment": {
				"cf_payment_id": "cf_pay_fail",
				"payment_status": "FAILED",
				"payment_amount": 5000.00,
				"payment_message": "Bank declined transaction"
			}
		},
		"event_id": "evt_fail_1",
		"type": "PAYMENT_FAILED_WEBHOOK"
	}`
	pFail, err := normalizeWebhookPayload([]byte(failJSON))
	if err != nil {
		t.Fatalf("unexpected error normalizing failure payload: %v", err)
	}
	if pFail.Status != "FAILED" {
		t.Errorf("got Status %q, want FAILED", pFail.Status)
	}
	if pFail.Reason != "Bank declined transaction" {
		t.Errorf("got Reason %q, want 'Bank declined transaction'", pFail.Reason)
	}
	if pFail.EventID != "evt_fail_1" {
		t.Errorf("got EventID %q, want evt_fail_1", pFail.EventID)
	}

	// 3. User dropped webhook
	dropJSON := `{
		"data": {
			"order": {
				"order_id": "ord_drop_003"
			},
			"payment": {
				"cf_payment_id": "cf_pay_drop",
				"payment_status": "USER_DROPPED"
			}
		}
	}`
	pDrop, err := normalizeWebhookPayload([]byte(dropJSON))
	if err != nil {
		t.Fatalf("unexpected error on user dropped payload: %v", err)
	}
	if pDrop.Status != "FAILED" {
		t.Errorf("got Status %q, want FAILED for USER_DROPPED", pDrop.Status)
	}

	// 4. Flat payload
	flatJSON := `{
		"eventId": "evt_flat_1",
		"orderId": "ord_flat_1",
		"paymentId": "pay_flat_1",
		"status": "SUCCESS",
		"amount": 7500.00
	}`
	pFlat, err := normalizeWebhookPayload([]byte(flatJSON))
	if err != nil {
		t.Fatalf("unexpected error normalizing flat payload: %v", err)
	}
	if pFlat.OrderID != "ord_flat_1" || pFlat.Status != "SUCCESS" || pFlat.Amount != 7500.00 {
		t.Errorf("flat payload normalized incorrectly: %+v", pFlat)
	}
	// 5. Numeric cf_payment_id (large integer) must preserve exact digits
	numJSON := `{
		"data": {
			"order": {"order_id": "ord_num_1", "order_amount": 2500.50},
			"payment": {"cf_payment_id": 51234567890123, "payment_status": "SUCCESS", "payment_amount": 2500.50}
		},
		"type": "PAYMENT_SUCCESS_WEBHOOK"
	}`
	pNum, err := normalizeWebhookPayload([]byte(numJSON))
	if err != nil {
		t.Fatalf("unexpected error normalizing numeric cf_payment_id: %v", err)
	}
	if pNum.PaymentID != "51234567890123" {
		t.Errorf("got PaymentID %q, want 51234567890123", pNum.PaymentID)
	}

	// 6. REFUND_STATUS_WEBHOOK normalization
	refundJSON := `{
		"data": {
			"refund": {
				"order_id": "ord_ref_1",
				"cf_refund_id": 9988776655,
				"refund_status": "SUCCESS",
				"refund_amount": 1500.00,
				"status_description": "Refund processed"
			}
		},
		"event_id": "evt_refund_1",
		"type": "REFUND_STATUS_WEBHOOK"
	}`
	pRef, err := normalizeWebhookPayload([]byte(refundJSON))
	if err != nil {
		t.Fatalf("unexpected error normalizing refund webhook: %v", err)
	}
	if pRef.EventType != "REFUND_STATUS_WEBHOOK" || pRef.RefundID != "9988776655" || pRef.RefundStatus != "SUCCESS" {
		t.Fatalf("refund webhook normalized incorrectly: %+v", pRef)
	}
}

func TestWebhookHandler_SignatureVerification(t *testing.T) {
	svc := service.New(nil, nil, "secret-key-456")
	mockProvider := service.NewMockPaymentProvider()
	mockProvider.Secret = "secret-key-456"
	svc.SetCashfreeClient(mockProvider)

	signer, _ := jwt.NewSigner("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t0U1v2W3x4Y5z6A7b8C9d0E1f2", time.Hour)
	h := New(svc, signer)

	// 1. Request with invalid signature and real payload should return 401
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader([]byte(`{"order_id":"real_123"}`)))
	req.Header.Set("x-webhook-signature", "invalid-sig")
	rec := httptest.NewRecorder()
	h.webhook(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	// 1b. Payload containing "test" inside data.payment must NOT bypass HMAC verification
	spoofed := []byte(`{"type":"TEST_NOTIFICATION","data":{"order":{"order_id":"test_order_1"},"payment":{"payment_status":"SUCCESS"}}}`)
	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader(spoofed))
	recSpoof := httptest.NewRecorder()
	h.webhook(recSpoof, reqSpoof)
	if recSpoof.Code != http.StatusUnauthorized {
		t.Errorf("spoofed data payload must require HMAC (401), got %d", recSpoof.Code)
	}

	// 1c. Default mock must reject magic signature unless explicitly allowed
	reqMagic := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader([]byte(`{"order_id":"real_123"}`)))
	reqMagic.Header.Set("x-webhook-signature", "mock-valid-signature")
	recMagic := httptest.NewRecorder()
	h.webhook(recMagic, reqMagic)
	if recMagic.Code != http.StatusUnauthorized {
		t.Errorf("default mock must reject mock-valid-signature (401), got %d", recMagic.Code)
	}

	// 2. Empty ping from dashboard should acknowledge with 200 OK
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader([]byte(``)))
	recEmpty := httptest.NewRecorder()
	h.webhook(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusOK {
		t.Errorf("empty ping got status %d, want 200", recEmpty.Code)
	}

	// 3. Test ping from dashboard without data payload should acknowledge with 200 OK
	reqTestProbe := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader([]byte(`{"type":"TEST_NOTIFICATION"}`)))
	recTestProbe := httptest.NewRecorder()
	h.webhook(recTestProbe, reqTestProbe)
	if recTestProbe.Code != http.StatusOK {
		t.Errorf("test probe got status %d, want 200", recTestProbe.Code)
	}

	// 4. Request with valid mock signature (when enabled) and pending status acknowledges with 200
	mockProvider.AllowMagicSignatures = true
	pendingBody := []byte(`{
		"data": {
			"order": {"order_id": "ord_p1"},
			"payment": {"payment_status": "PENDING"}
		}
	}`)
	reqPending := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", bytes.NewReader(pendingBody))
	reqPending.Header.Set("x-webhook-signature", "mock-valid-signature")
	recPending := httptest.NewRecorder()
	h.webhook(recPending, reqPending)

	if recPending.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", recPending.Code, http.StatusOK)
	}
}

func TestPaymentReturnAndRefundSyncRoutes(t *testing.T) {
	svc := service.New(nil, nil, "sec")
	signer, _ := jwt.NewSigner("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t0U1v2W3x4Y5z6A7b8C9d0E1f2", time.Hour)
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	// Default HTML return page escapes order_id safely
	req := httptest.NewRequest(http.MethodGet, "/api/v1/payments/return?order_id=ord_123", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on payment return, got %d", rec.Code)
	}

	// Configured PAYMENT_RETURN_URL redirects safely to allowlisted target
	h.SetPaymentReturnURL("https://app.example.com/payments/return")
	recRedir := httptest.NewRecorder()
	mux.ServeHTTP(recRedir, httptest.NewRequest(http.MethodGet, "/payments/return?order_id=ord_123", nil))
	if recRedir.Code != http.StatusFound || recRedir.Header().Get("Location") != "https://app.example.com/payments/return?order_id=ord_123" {
		t.Fatalf("unexpected redirect: code=%d loc=%q", recRedir.Code, recRedir.Header().Get("Location"))
	}

	// Unauthenticated refund sync returns 401
	recSync := httptest.NewRecorder()
	mux.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "/api/v1/refunds/123e4567-e89b-12d3-a456-426614174000/sync", nil))
	if recSync.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated refund sync, got %d", recSync.Code)
	}
}

func TestPaymentOrderResponseAndRoutes(t *testing.T) {
	orderID := "ord_abc_123"
	p := &service.Payment{
		ID:               "pay-uuid-1",
		BookingID:        "book-uuid-1",
		UserID:           10,
		Amount:           5000,
		Currency:         "INR",
		Status:           "PENDING",
		Gateway:          "CASHFREE",
		GatewayOrderID:   &orderID,
		PaymentSessionID: "session_xyz",
		PaymentType:      "ADVANCE",
	}
	res := toOrderResponse(p, "SANDBOX")
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["order_id"] != "ord_abc_123" {
		t.Fatalf("expected order_id ord_abc_123, got %v", decoded["order_id"])
	}
	if decoded["payment_session_id"] != "session_xyz" {
		t.Fatalf("expected payment_session_id session_xyz, got %v", decoded["payment_session_id"])
	}
	if decoded["environment"] != "SANDBOX" {
		t.Fatalf("expected environment SANDBOX, got %v", decoded["environment"])
	}
	if decoded["is_paid"] != false {
		t.Fatalf("expected is_paid false, got %v", decoded["is_paid"])
	}

	svc := service.New(nil, nil, "sec")
	signer, _ := jwt.NewSigner("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t0U1v2W3x4Y5z6A7b8C9d0E1f2", time.Hour)
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	// Unauthenticated create-order & verify must return 401
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/payments/create-order", bytes.NewReader([]byte(`{}`))))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/payments/create-order, got %d", rec.Code)
	}

	recV := httptest.NewRecorder()
	mux.ServeHTTP(recV, httptest.NewRequest(http.MethodGet, "/api/payments/verify/ord_123", nil))
	if recV.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/payments/verify/ord_123, got %d", recV.Code)
	}

	// Missing/invalid bookingId with valid token returns 400
	token, _ := signer.Generate("tester@example.com", "10", "ROLE_CUSTOMER")
	reqBad := httptest.NewRequest(http.MethodPost, "/api/payments/create-order", bytes.NewReader([]byte(`{"bookingId":"bad"}`)))
	reqBad.Header.Set("Authorization", "Bearer "+token)
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid bookingId, got %d", recBad.Code)
	}
}

func TestPaymentOrderCreateAndVerifyEndToEnd(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run")
	}
	ctx := context.Background()
	pool, err := database.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}

	var userID int64
	var facilityID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE is_deleted = FALSE LIMIT 1`).Scan(&userID); err != nil {
		t.Skip("no user in test db")
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM facilities WHERE is_deleted = FALSE LIMIT 1`).Scan(&facilityID); err != nil {
		t.Skip("no facility in test db")
	}

	var bookingID string
	err = pool.QueryRow(ctx,
		`INSERT INTO bookings (user_id, target_type, target_id, check_in, check_out, slot_type, total_amount, paid_amount, status, guest_name, guest_email, guest_phone)
		 VALUES ($1, 'HALL', $2, '2026-12-28', '2026-12-29', 'FULL_DAY', 10000.00, 0.00, 'PENDING', 'Order Flow Tester', 'orderflow@example.com', '9876543210')
		 RETURNING id`, userID, facilityID).Scan(&bookingID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM payments WHERE booking_id = $1`, bookingID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM bookings WHERE id = $1`, bookingID)
	})

	svc := service.New(pool, nil, "sec")
	mock := service.NewMockPaymentProvider()
	mock.MockStatus = "ACTIVE" // Initially unpaid
	svc.SetCashfreeClient(mock)

	signer, _ := jwt.NewSigner("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t0U1v2W3x4Y5z6A7b8C9d0E1f2", time.Hour)
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	token, err := signer.Generate("orderflow@example.com", strconv.FormatInt(userID, 10), "ROLE_CUSTOMER")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Create order via POST /api/payments/create-order
	body := []byte(`{"booking_id":"` + bookingID + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/payments/create-order", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create-order failed (%d): %s", rec.Code, rec.Body.String())
	}

	var createResp struct {
		Success bool `json:"success"`
		Data    struct {
			OrderID          string `json:"order_id"`
			PaymentSessionID string `json:"payment_session_id"`
			Environment      string `json:"environment"`
			Status           string `json:"status"`
			IsPaid           bool   `json:"is_paid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatal(err)
	}
	if createResp.Data.OrderID == "" || createResp.Data.PaymentSessionID == "" {
		t.Fatalf("missing order_id or payment_session_id: %+v", createResp.Data)
	}
	if createResp.Data.IsPaid {
		t.Fatal("newly created order must not be marked paid yet")
	}

	// 2. Verify when Cashfree still reports ACTIVE -> stays PENDING (never falsely marked paid)
	reqV1 := httptest.NewRequest(http.MethodGet, "/api/payments/verify/"+createResp.Data.OrderID, nil)
	reqV1.Header.Set("Authorization", "Bearer "+token)
	recV1 := httptest.NewRecorder()
	mux.ServeHTTP(recV1, reqV1)
	if recV1.Code != http.StatusOK {
		t.Fatalf("verify failed (%d): %s", recV1.Code, recV1.Body.String())
	}
	var v1Resp struct {
		Data struct {
			Status string `json:"status"`
			IsPaid bool   `json:"is_paid"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recV1.Body.Bytes(), &v1Resp)
	if v1Resp.Data.Status != "PENDING" || v1Resp.Data.IsPaid {
		t.Fatalf("expected PENDING while gateway reports ACTIVE, got %+v", v1Resp.Data)
	}

	// 3. Verify once Cashfree reports PAID -> transitions to SUCCESS
	mock.MockStatus = "PAID"
	reqV2 := httptest.NewRequest(http.MethodGet, "/api/payments/verify/"+createResp.Data.OrderID, nil)
	reqV2.Header.Set("Authorization", "Bearer "+token)
	recV2 := httptest.NewRecorder()
	mux.ServeHTTP(recV2, reqV2)
	if recV2.Code != http.StatusOK {
		t.Fatalf("verify PAID failed (%d): %s", recV2.Code, recV2.Body.String())
	}
	var v2Resp struct {
		Data struct {
			Status string `json:"status"`
			IsPaid bool   `json:"is_paid"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recV2.Body.Bytes(), &v2Resp)
	if v2Resp.Data.Status != "SUCCESS" || !v2Resp.Data.IsPaid {
		t.Fatalf("expected SUCCESS and is_paid=true once gateway reports PAID, got %+v", v2Resp.Data)
	}
}

func TestPaymentPolicyValidationAndRefundReasonAndWebhookStatuses(t *testing.T) {
	svc := service.New(nil, nil, "wh_secret")
	signer, _ := jwt.NewSigner("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t0U1v2W3x4Y5z6A7b8C9d0E1f2", time.Hour)
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterPolicyRoutes(mux)

	custTok, _ := signer.Generate("c@e.com", "10", "ROLE_CUSTOMER")
	adminTok, _ := signer.Generate("a@e.com", "1", "ROLE_SUPER_ADMIN")

	// 1. Invalid UUID bookingId -> 400 (never 500)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/payment-policies?bookingId=not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+custTok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid bookingId UUID, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Inverted policy bounds minAdvanceAmount > maxAdvanceAmount -> 400
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/payment-policies", bytes.NewReader([]byte(`{"advancePercent":25,"minAdvanceAmount":5000,"maxAdvanceAmount":1000}`)))
	reqPut.Header.Set("Authorization", "Bearer "+adminTok)
	recPut := httptest.NewRecorder()
	mux.ServeHTTP(recPut, reqPut)
	if recPut.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for minAdvanceAmount > maxAdvanceAmount, got %d (%s)", recPut.Code, recPut.Body.String())
	}

	// 3. Refund reason > 255 chars -> 400
	longReason := string(bytes.Repeat([]byte("a"), 256))
	reqRef := httptest.NewRequest(http.MethodPost, "/api/v1/refunds/11111111-1111-1111-1111-111111111111", bytes.NewReader([]byte(`{"amount":100,"reason":"`+longReason+`"}`)))
	reqRef.Header.Set("Authorization", "Bearer "+adminTok)
	recRef := httptest.NewRecorder()
	mux.ServeHTTP(recRef, reqRef)
	if recRef.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for refund reason > 255 chars, got %d (%s)", recRef.Code, recRef.Body.String())
	}

	// 4. VOID and FLAGGED webhook normalization + currency extraction
	voidPayload, err := normalizeWebhookPayload([]byte(`{"data":{"order":{"order_id":"ord_v1","order_currency":"INR"},"payment":{"cf_payment_id":"cf_v1","payment_status":"VOID","payment_currency":"USD"}},"type":"PAYMENT_CHARGES_WEBHOOK"}`))
	if err != nil {
		t.Fatalf("unexpected error normalizing VOID payload: %v", err)
	}
	if voidPayload.Status != "FAILED" || voidPayload.Currency != "USD" {
		t.Fatalf("unexpected VOID normalization: %+v", voidPayload)
	}

	flaggedPayload, err := normalizeWebhookPayload([]byte(`{"data":{"order":{"order_id":"ord_f1","order_currency":"INR"},"payment":{"cf_payment_id":"cf_f1","payment_status":"FLAGGED"}},"type":"PAYMENT_RISK_WEBHOOK"}`))
	if err != nil {
		t.Fatalf("unexpected error normalizing FLAGGED payload: %v", err)
	}
	if flaggedPayload.Status != "PENDING" || flaggedPayload.Currency != "INR" {
		t.Fatalf("unexpected FLAGGED normalization: %+v", flaggedPayload)
	}
}
