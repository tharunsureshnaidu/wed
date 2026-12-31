package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
)

func TestCashfreeCreateOrder_Success(t *testing.T) {
	var receivedBody map[string]any
	var receivedHeaders http.Header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		if r.URL.Path != "/pg/orders" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Errorf("failed to decode request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"cf_order_id": "cf_1234567890",
			"order_id": "ord_sample_123",
			"order_amount": 25000.50,
			"order_currency": "INR",
			"payment_session_id": "session_cf_test_xyz"
		}`))
	}))
	defer server.Close()

	client := NewCashfreeClient("sandbox", "test-key", "test-secret", "test-wh-secret", server.URL, "https://api.example.com")
	order, err := client.CreateOrder(
		context.Background(),
		"123e4567-e89b-12d3-a456-426614174000",
		42,
		25000.50,
		"INR",
		"customer@domain.com",
		"+91 98765 43210",
	)
	if err != nil {
		t.Fatalf("unexpected error creating order: %v", err)
	}

	if order.OrderID != "ord_sample_123" {
		t.Errorf("got order ID %q, want ord_sample_123", order.OrderID)
	}
	if order.SessionID != "session_cf_test_xyz" {
		t.Errorf("got session ID %q, want session_cf_test_xyz", order.SessionID)
	}
	if order.Amount != 25000.50 {
		t.Errorf("got amount %v, want 25000.50", order.Amount)
	}
	if !strings.Contains(order.CheckoutURL, "session_cf_test_xyz") {
		t.Errorf("checkout url %q does not contain session ID", order.CheckoutURL)
	}

	// Verify headers
	if receivedHeaders.Get("x-client-id") != "test-key" {
		t.Errorf("x-client-id: got %q, want test-key", receivedHeaders.Get("x-client-id"))
	}
	if receivedHeaders.Get("x-client-secret") != "test-secret" {
		t.Errorf("x-client-secret: got %q, want test-secret", receivedHeaders.Get("x-client-secret"))
	}
	if receivedHeaders.Get("x-api-version") != "2026-01-01" {
		t.Errorf("x-api-version: got %q, want 2026-01-01", receivedHeaders.Get("x-api-version"))
	}

	// Verify payload sanitation
	cust, _ := receivedBody["customer_details"].(map[string]any)
	if cust["customer_phone"] != "9876543210" {
		t.Errorf("expected sanitized 10-digit phone 9876543210, got %v", cust["customer_phone"])
	}
	sentOrderID, _ := receivedBody["order_id"].(string)
	if len(sentOrderID) > 50 {
		t.Errorf("generated order_id length %d exceeds Cashfree 50-char limit: %s", len(sentOrderID), sentOrderID)
	}
	if !strings.HasPrefix(sentOrderID, "ord_") {
		t.Errorf("expected order_id to start with ord_, got %s", sentOrderID)
	}
}

func TestCashfreeCreateOrder_ValidationAndErrors(t *testing.T) {
	// 1. Missing credentials
	nilClient := (*CashfreeClient)(nil)
	if _, err := nilClient.CreateOrder(context.Background(), "b1", 1, 100, "INR", "", ""); err == nil {
		t.Fatal("expected error on nil client")
	}

	emptyClient := NewCashfreeClient("sandbox", "", "", "", "", "")
	if _, err := emptyClient.CreateOrder(context.Background(), "b1", 1, 100, "INR", "", ""); err == nil {
		t.Fatal("expected error on unconfigured credentials")
	}

	// 2. Non-positive amount
	configuredClient := NewCashfreeClient("sandbox", "k", "s", "w", "http://localhost", "https://api.example.com")
	if _, err := configuredClient.CreateOrder(context.Background(), "b1", 1, 0, "INR", "u@test.com", "9876543210"); err == nil {
		t.Fatal("expected error on zero amount")
	}
	if _, err := configuredClient.CreateOrder(context.Background(), "b1", 1, -50, "INR", "u@test.com", "9876543210"); err == nil {
		t.Fatal("expected error on negative amount")
	}

	// 2b. Missing or dummy phone rejected (never falls back to 9999999999)
	for _, tc := range []struct {
		email, phone string
	}{
		{"u@test.com", ""},
		{"u@test.com", "12345"},
		{"u@test.com", "9999999999"},
		{"u@test.com", "0000000000"},
	} {
		_, err := configuredClient.CreateOrder(context.Background(), "b1", 1, 100, "INR", tc.email, tc.phone)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "CUSTOMER_CONTACT_REQUIRED" {
			t.Fatalf("contact (%q, %q): want CUSTOMER_CONTACT_REQUIRED, got %v", tc.email, tc.phone, err)
		}
	}

	// 2c. Missing PUBLIC_BASE_URL rejected (no apnavenues.com silent fallback)
	noBaseClient := NewCashfreeClient("sandbox", "k", "s", "w", "http://localhost", "")
	if _, err := noBaseClient.CreateOrder(context.Background(), "b1", 1, 100, "INR", "u@test.com", "9876543210"); err == nil {
		t.Fatal("expected error when publicBaseURL is empty")
	}

	// 3. Upstream error response (must be sanitized and never leak .env / secret names)
	errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message": "authentication failed", "code": "invalid_credentials"}`))
	}))
	defer errorServer.Close()

	errClient := NewCashfreeClient("sandbox", "k", "s", "w", errorServer.URL, "https://api.example.com")
	_, err := errClient.CreateOrder(context.Background(), "b1", 1, 100, "INR", "u@test.com", "9876543210")
	if err == nil {
		t.Fatal("expected error on 401 from cashfree")
	}
	if strings.Contains(err.Error(), "CASHFREE_CLIENT") || strings.Contains(err.Error(), ".env") {
		t.Fatalf("error message must not leak internal env var names: %v", err)
	}
}

func TestCashfreeGetOrderStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/pg/orders/ord_123") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"order_id": "ord_123",
			"order_amount": 15000.00,
			"order_currency": "INR",
			"order_status": "PAID"
		}`))
	}))
	defer server.Close()

	client := NewCashfreeClient("sandbox", "k", "s", "w", server.URL, "")
	status, err := client.GetOrderStatus(context.Background(), "ord_123")
	if err != nil {
		t.Fatalf("unexpected error fetching order status: %v", err)
	}
	if status.OrderID != "ord_123" {
		t.Errorf("got order ID %q, want ord_123", status.OrderID)
	}
	if status.Status != "PAID" {
		t.Errorf("got status %q, want PAID", status.Status)
	}
	if status.Amount != 15000.00 {
		t.Errorf("got amount %v, want 15000", status.Amount)
	}

	// Order ID required
	if _, err := client.GetOrderStatus(context.Background(), "   "); err == nil {
		t.Fatal("expected error on empty order id")
	}
}

func TestCashfreeRefund(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/pg/orders/ord_123/refunds") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"cf_refund_id": "cfr_998877",
			"refund_id": "rfnd_my_ref",
			"refund_status": "SUCCESS"
		}`))
	}))
	defer server.Close()

	client := NewCashfreeClient("sandbox", "k", "s", "w", server.URL, "")
	refund, err := client.Refund(context.Background(), "ord_123", "rfnd_my_ref", 5000.00, "INR", "Customer cancellation")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if refund.RefundID != "cfr_998877" {
		t.Errorf("got refund ID %q, want cfr_998877", refund.RefundID)
	}
	if refund.Status != "SUCCESS" {
		t.Errorf("got status %q, want SUCCESS", refund.Status)
	}
}

func TestCashfreeVerifyWebhook(t *testing.T) {
	secret := "test-webhook-secret-12345"
	apiSecret := "test-api-secret-99999"
	fixedNow := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	client := NewCashfreeClient("production", "12345", apiSecret, secret, "https://api.cashfree.com", "https://api.example.com")
	client.now = func() time.Time { return fixedNow }

	body := []byte(`{"data":{"order":{"order_id":"ord_1"},"payment":{"payment_status":"SUCCESS"}}}`)
	tsSec := strconv.FormatInt(fixedNow.Unix(), 10)
	tsMs := strconv.FormatInt(fixedNow.UnixMilli(), 10)

	sign := func(sec, ts string, payload []byte) string {
		h := hmac.New(sha256.New, []byte(sec))
		if ts != "" {
			_, _ = h.Write([]byte(ts))
		}
		_, _ = h.Write(payload)
		return base64.StdEncoding.EncodeToString(h.Sum(nil))
	}

	// 1. Fresh timestamp (seconds and milliseconds) passes
	if !client.VerifyWebhook(body, sign(secret, tsSec, body), tsSec) {
		t.Fatal("expected valid signature with fresh epoch-seconds timestamp to pass")
	}
	if !client.VerifyWebhook(body, sign(secret, tsMs, body), tsMs) {
		t.Fatal("expected valid signature with fresh epoch-millis timestamp to pass")
	}

	// 2. Stale (>5m old) or future (>5m ahead) timestamp must fail (replay protection)
	staleTS := strconv.FormatInt(fixedNow.Add(-6*time.Minute).Unix(), 10)
	if client.VerifyWebhook(body, sign(secret, staleTS, body), staleTS) {
		t.Fatal("stale webhook timestamp must fail verification")
	}
	futureTS := strconv.FormatInt(fixedNow.Add(6*time.Minute).Unix(), 10)
	if client.VerifyWebhook(body, sign(secret, futureTS, body), futureTS) {
		t.Fatal("far-future webhook timestamp must fail verification")
	}

	// 3. Production requires x-webhook-timestamp header
	if client.VerifyWebhook(body, sign(secret, "", body), "") {
		t.Fatal("missing timestamp in production must fail verification")
	}

	// 4. Sandbox allows raw body without timestamp for local dev tools
	sbClient := NewCashfreeClient("sandbox", "TEST1", apiSecret, secret, "", "https://api.example.com")
	sbClient.now = func() time.Time { return fixedNow }
	if !sbClient.VerifyWebhook(body, sign(secret, "", body), "") {
		t.Fatal("expected valid raw signature in sandbox to pass verification")
	}

	// 5. Signature signed with apiSecret instead of webhookSecret must NOT pass
	if client.VerifyWebhook(body, sign(apiSecret, tsSec, body), tsSec) {
		t.Fatal("apiSecret must not substitute for webhookSecret")
	}

	// 6. Tampered body, empty signature, empty secret, nil client must fail
	tamperedBody := []byte(`{"data":{"order":{"order_id":"ord_1"},"payment":{"payment_status":"FAILED"}}}`)
	if client.VerifyWebhook(tamperedBody, sign(secret, tsSec, body), tsSec) {
		t.Fatal("tampered body must fail verification")
	}
	if client.VerifyWebhook(body, "", tsSec) {
		t.Fatal("empty signature must fail")
	}
	noSecretClient := NewCashfreeClient("production", "12345", apiSecret, "", "", "")
	if noSecretClient.VerifyWebhook(body, sign(secret, tsSec, body), tsSec) {
		t.Fatal("empty webhookSecret must fail closed")
	}
	var nilClient *CashfreeClient
	if nilClient.VerifyWebhook(body, sign(secret, tsSec, body), tsSec) {
		t.Fatal("nil client must fail")
	}
}

func TestCashfreeOrderURLsAndRefundStatus(t *testing.T) {
	var sentMeta map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/pg/orders":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentMeta, _ = body["order_meta"].(map[string]any)
			_, _ = w.Write([]byte(`{"order_id":"ord_1","order_amount":1000,"order_currency":"INR","payment_session_id":"sess_1"}`))
		case "/pg/orders/ord_1/refunds/rfnd_1":
			_, _ = w.Write([]byte(`{"cf_refund_id":"cfr_1","refund_id":"rfnd_1","refund_status":"SUCCESS"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewCashfreeClient("sandbox", "TEST123", "cfsk_ma_test_abc", "wh_sec", server.URL, "https://api.myapp.com")
	client.SetPaymentReturnURL("https://app.myapp.com/payments/return")
	if _, err := client.CreateOrder(context.Background(), "b1", 1, 1000, "INR", "u@myapp.com", "9876543210"); err != nil {
		t.Fatalf("CreateOrder failed: %v", err)
	}
	if sentMeta["notify_url"] != "https://api.myapp.com/api/v1/payments/webhook" {
		t.Fatalf("unexpected notify_url: %v", sentMeta["notify_url"])
	}
	if sentMeta["return_url"] != "https://app.myapp.com/payments/return?order_id={order_id}" {
		t.Fatalf("unexpected return_url: %v", sentMeta["return_url"])
	}

	ref, err := client.GetRefundStatus(context.Background(), "ord_1", "rfnd_1")
	if err != nil {
		t.Fatalf("GetRefundStatus failed: %v", err)
	}
	if ref.RefundID != "cfr_1" || ref.Status != "SUCCESS" {
		t.Fatalf("unexpected refund status: %+v", ref)
	}
}

func TestMockPaymentProvider(t *testing.T) {
	mock := NewMockPaymentProvider()

	order, err := mock.CreateOrder(context.Background(), "bk-test-1", 10, 5000, "INR", "u@test.com", "9999999999")
	if err != nil {
		t.Fatalf("unexpected error from mock provider: %v", err)
	}
	if !strings.HasPrefix(order.OrderID, "cf_mock_") {
		t.Errorf("order id %q should have cf_mock_ prefix", order.OrderID)
	}
	if !strings.HasPrefix(order.SessionID, "session_mock_") {
		t.Errorf("session id %q should have session_mock_ prefix", order.SessionID)
	}
	if order.Amount != 5000 {
		t.Errorf("amount: got %v want 5000", order.Amount)
	}

	status, err := mock.GetOrderStatus(context.Background(), order.OrderID)
	if err != nil {
		t.Fatalf("unexpected error getting mock status: %v", err)
	}
	if status.Status != "PAID" {
		t.Errorf("mock status: got %q want PAID", status.Status)
	}

	refund, err := mock.Refund(context.Background(), order.OrderID, "rf_1", 2000, "INR", "test reason")
	if err != nil {
		t.Fatalf("unexpected refund error: %v", err)
	}
	if refund.Status != "SUCCESS" {
		t.Errorf("refund status: got %q want SUCCESS", refund.Status)
	}

	// Default mock must reject magic tokens unless explicitly enabled.
	if mock.VerifyWebhook([]byte("{}"), "mock-valid-signature", "") {
		t.Fatal("mock should reject mock-valid-signature by default")
	}
	mock.AllowMagicSignatures = true
	if !mock.VerifyWebhook([]byte("{}"), "mock-valid-signature", "") {
		t.Fatal("mock should verify mock-valid-signature when AllowMagicSignatures is true")
	}

	// Empty secret must fail closed.
	mock.AllowMagicSignatures = false
	mock.Secret = ""
	if mock.VerifyWebhook([]byte("{}"), "anything", "") {
		t.Fatal("mock with empty secret must fail closed")
	}
}

func TestCashfreeEnvironmentMatching(t *testing.T) {
	sandboxClient := NewCashfreeClient("production", "TEST123", "cfsk_ma_test_abc", "", "https://api.cashfree.com", "")
	if sandboxClient.baseURL != "https://sandbox.cashfree.com" {
		t.Errorf("expected sandbox URL for TEST/cfsk_ma_test_ credentials, got %q", sandboxClient.baseURL)
	}
	if sandboxClient.checkoutBaseURL != "https://sandbox.cashfree.com" {
		t.Errorf("expected sandbox checkout URL, got %q", sandboxClient.checkoutBaseURL)
	}

	prodClient := NewCashfreeClient("sandbox", "123456", "cfsk_ma_prod_xyz", "", "https://sandbox.cashfree.com", "")
	if prodClient.baseURL != "https://api.cashfree.com" {
		t.Errorf("expected production URL for cfsk_ma_prod_ credentials, got %q", prodClient.baseURL)
	}
	if prodClient.checkoutBaseURL != "https://payments.cashfree.com" {
		t.Errorf("expected production checkout URL, got %q", prodClient.checkoutBaseURL)
	}
}

func TestMockProviderHonorsConfiguredWebhookSecret(t *testing.T) {
	const customSecret = "configured-secret-xyz-123"
	svc := New(nil, nil, customSecret)
	body := []byte(`{"orderId":"ord_1","status":"SUCCESS"}`)

	macCustom := hmac.New(sha256.New, []byte(customSecret))
	_, _ = macCustom.Write(body)
	validSig := base64.StdEncoding.EncodeToString(macCustom.Sum(nil))
	if !svc.VerifySignature(body, validSig) {
		t.Fatal("expected configured webhook secret signature to pass")
	}

	macHardcoded := hmac.New(sha256.New, []byte("mock-cashfree-secret"))
	_, _ = macHardcoded.Write(body)
	hardcodedSig := base64.StdEncoding.EncodeToString(macHardcoded.Sum(nil))
	if svc.VerifySignature(body, hardcodedSig) {
		t.Fatal("expected hardcoded mock-cashfree-secret signature to be rejected when custom secret is configured")
	}
}

func TestCashfreeOrderIDUniquenessAndEscapedStatus(t *testing.T) {
	var seenOrderPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/pg/orders" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			oid, _ := body["order_id"].(string)
			_, _ = w.Write([]byte(`{"order_id":"` + oid + `","order_amount":1000,"order_currency":"INR","payment_session_id":"sess"}`))
			return
		}
		seenOrderPath = r.URL.RawPath
		if seenOrderPath == "" {
			seenOrderPath = r.URL.Path
		}
		_, _ = w.Write([]byte(`{"order_id":"ord/a b","order_status":"PAID","order_amount":1000,"order_currency":"INR"}`))
	}))
	defer server.Close()

	client := NewCashfreeClient("sandbox", "TEST1", "cfsk_ma_test_1", "wh", server.URL, "https://api.example.com")
	o1, err := client.CreateOrder(context.Background(), "b1", 1, 1000, "INR", "u@e.com", "9876543210")
	if err != nil {
		t.Fatalf("first CreateOrder failed: %v", err)
	}
	o2, err := client.CreateOrder(context.Background(), "b1", 1, 1000, "INR", "u@e.com", "9876543210")
	if err != nil {
		t.Fatalf("second CreateOrder failed: %v", err)
	}
	if o1.OrderID == o2.OrderID {
		t.Fatalf("expected unique order IDs within same second, got %q twice", o1.OrderID)
	}
	if _, err := client.GetOrderStatus(context.Background(), "ord/a b"); err != nil {
		t.Fatalf("GetOrderStatus failed: %v", err)
	}
	if seenOrderPath != "/pg/orders/ord%2Fa%20b" {
		t.Fatalf("expected URL-escaped order path /pg/orders/ord%%2Fa%%20b, got %q", seenOrderPath)
	}
}
