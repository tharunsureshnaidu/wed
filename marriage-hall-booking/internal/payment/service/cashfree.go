package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
)

const defaultMaxWebhookSkew = 5 * time.Minute

// PaymentProvider is the provider contract used by the booking payment flow.
type PaymentProvider interface {
	CreateOrder(ctx context.Context, bookingID string, userID int64, amount float64, currency string, customerEmail string, customerPhone string) (*ProviderOrder, error)
	GetOrderStatus(ctx context.Context, orderID string) (*ProviderOrderStatus, error)
	Refund(ctx context.Context, orderID, refundID string, amount float64, currency, reason string) (*ProviderRefund, error)
	GetRefundStatus(ctx context.Context, orderID, refundID string) (*ProviderRefund, error)
	VerifyWebhook(body []byte, signature, timestamp string) bool
}

type ProviderOrder struct {
	OrderID        string   `json:"orderId"`
	SessionID      string   `json:"paymentSessionId,omitempty"`
	CheckoutURL    string   `json:"checkoutUrl,omitempty"`
	ReferenceID    string   `json:"referenceId,omitempty"`
	Status         string   `json:"status,omitempty"`
	PaymentMethods []string `json:"paymentMethods,omitempty"`
	Amount         float64  `json:"amount"`
	Currency       string   `json:"currency,omitempty"`
	CustomerEmail  string   `json:"customerEmail,omitempty"`
	CustomerPhone  string   `json:"customerPhone,omitempty"`
}

type ProviderOrderStatus struct {
	OrderID   string  `json:"orderId"`
	Status    string  `json:"status"`
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency"`
	Reference string  `json:"referenceId,omitempty"`
}

type ProviderRefund struct {
	RefundID string `json:"refundId"`
	Status   string `json:"status,omitempty"`
}

type CashfreeClient struct {
	env              string
	baseURL          string
	apiKey           string
	apiSecret        string
	webhookSecret    string
	publicBaseURL    string
	paymentReturnURL string
	checkoutBaseURL  string
	httpClient       *http.Client
	now              func() time.Time
	maxWebhookSkew   time.Duration
}

func (c *CashfreeClient) Environment() string {
	if c != nil && strings.Contains(c.checkoutBaseURL, "payments.cashfree.com") {
		return "PRODUCTION"
	}
	return "SANDBOX"
}

func NewCashfreeClient(env, apiKey, apiSecret, webhookSecret, baseURL, publicBaseURL string) *CashfreeClient {
	env = strings.TrimSpace(env)
	apiKey = strings.TrimSpace(apiKey)
	apiSecret = strings.TrimSpace(apiSecret)
	webhookSecret = strings.TrimSpace(webhookSecret)
	baseURL = strings.TrimSpace(baseURL)

	isSandboxKey := strings.HasPrefix(strings.ToUpper(apiKey), "TEST") || strings.HasPrefix(strings.ToLower(apiSecret), "cfsk_ma_test_")
	isProdKey := strings.HasPrefix(strings.ToLower(apiSecret), "cfsk_ma_prod_")

	if isSandboxKey {
		env = "sandbox"
		if baseURL == "" || strings.Contains(baseURL, "api.cashfree.com") {
			baseURL = "https://sandbox.cashfree.com"
		}
	} else if isProdKey {
		env = "production"
		if baseURL == "" || strings.Contains(baseURL, "sandbox.cashfree.com") {
			baseURL = "https://api.cashfree.com"
		}
	}

	if baseURL == "" {
		if strings.EqualFold(env, "production") {
			baseURL = "https://api.cashfree.com"
		} else {
			baseURL = "https://sandbox.cashfree.com"
		}
	}
	checkoutBaseURL := "https://payments.cashfree.com"
	if strings.EqualFold(env, "production") {
		env = "production"
		checkoutBaseURL = "https://payments.cashfree.com"
	} else {
		env = "sandbox"
		checkoutBaseURL = "https://sandbox.cashfree.com"
	}
	return &CashfreeClient{
		env:             env,
		baseURL:         strings.TrimRight(baseURL, "/"),
		apiKey:          apiKey,
		apiSecret:       apiSecret,
		webhookSecret:   webhookSecret,
		publicBaseURL:   strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		checkoutBaseURL: checkoutBaseURL,
		httpClient:      &http.Client{Timeout: 15 * time.Second},
		now:             time.Now,
		maxWebhookSkew:  defaultMaxWebhookSkew,
	}
}

// SetPaymentReturnURL configures the browser return URL embedded in Cashfree order_meta.
func (c *CashfreeClient) SetPaymentReturnURL(raw string) {
	if c == nil {
		return
	}
	c.paymentReturnURL = strings.TrimSpace(raw)
}

// sanitizePhone extracts a 10-digit Indian phone number, returning "" if invalid.
func sanitizePhone(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) == 12 && strings.HasPrefix(digits, "91") {
		digits = digits[2:]
	} else if len(digits) == 11 && strings.HasPrefix(digits, "0") {
		digits = digits[1:]
	}
	if len(digits) != 10 {
		return ""
	}
	if digits == "0000000000" || digits == "9999999999" {
		return ""
	}
	return digits
}

func (c *CashfreeClient) resolveOrderURLs() (returnURL, notifyURL string, err error) {
	publicURL := strings.TrimRight(strings.TrimSpace(c.publicBaseURL), "/")
	if publicURL == "" {
		return "", "", apperr.Internal("PAYMENT_CONFIG_ERROR", "Payment service public URL is not configured")
	}
	pubParsed, parseErr := url.Parse(publicURL)
	if parseErr != nil || pubParsed.Scheme == "" || pubParsed.Host == "" {
		return "", "", apperr.Internal("PAYMENT_CONFIG_ERROR", "Payment service public URL is invalid")
	}
	if strings.EqualFold(c.env, "production") {
		h := strings.ToLower(pubParsed.Hostname())
		if !strings.EqualFold(pubParsed.Scheme, "https") || h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return "", "", apperr.Internal("PAYMENT_CONFIG_ERROR", "Payment service requires a public HTTPS URL in production")
		}
	}

	notifyURL = publicURL + "/api/v1/payments/webhook"

	if ret := strings.TrimSpace(c.paymentReturnURL); ret != "" {
		if strings.Contains(ret, "{order_id}") {
			returnURL = ret
		} else if strings.Contains(ret, "?") {
			returnURL = ret + "&order_id={order_id}"
		} else {
			returnURL = ret + "?order_id={order_id}"
		}
	} else {
		returnURL = publicURL + "/api/v1/payments/return?order_id={order_id}"
	}
	return returnURL, notifyURL, nil
}

func (c *CashfreeClient) CreateOrder(ctx context.Context, bookingID string, userID int64, amount float64, currency string, customerEmail string, customerPhone string) (*ProviderOrder, error) {
	if c == nil || c.apiKey == "" || c.apiSecret == "" {
		return nil, fmt.Errorf("cashfree credentials not configured")
	}
	if amount <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}
	if strings.TrimSpace(currency) == "" {
		currency = "INR"
	}

	// Cashfree order_id allows <= 50 characters, alphanumeric + -_
	cleanID := strings.ReplaceAll(bookingID, "-", "")
	if len(cleanID) > 16 {
		cleanID = cleanID[:16]
	}
	merchantOrderID := fmt.Sprintf("ord_%s_%d_%s", cleanID, time.Now().Unix(), randHex(4))

	customerPhone = sanitizePhone(customerPhone)
	customerEmail = strings.TrimSpace(customerEmail)
	if customerPhone == "" {
		return nil, apperr.BadRequest("CUSTOMER_CONTACT_REQUIRED", "A valid 10-digit phone number is required before payment")
	}
	if customerEmail != "" && !strings.Contains(customerEmail, "@") {
		customerEmail = ""
	}

	returnURL, notifyURL, err := c.resolveOrderURLs()
	if err != nil {
		return nil, err
	}

	customerDetails := map[string]any{
		"customer_id":    fmt.Sprintf("user-%d", userID),
		"customer_phone": customerPhone,
	}
	if customerEmail != "" {
		customerDetails["customer_email"] = customerEmail
	}

	payload := map[string]any{
		"order_id":         merchantOrderID,
		"order_amount":     amount,
		"order_currency":   currency,
		"customer_details": customerDetails,
		"order_meta": map[string]any{
			"return_url": returnURL,
			"notify_url": notifyURL,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/pg/orders", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-client-id", c.apiKey)
	req.Header.Set("x-client-secret", c.apiSecret)
	req.Header.Set("x-api-version", "2026-01-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		cleanBody := strings.TrimSpace(string(respBody))
		logger.Error("cashfree create order error", "status", resp.StatusCode, "body", cleanBody)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, apperr.BadGateway("PAYMENT_GATEWAY_AUTH_FAILED",
				"Payment gateway authentication failed; please try again later")
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return nil, apperr.BadGateway("PAYMENT_GATEWAY_REJECTED",
				"Payment gateway rejected the order request")
		}
		return nil, apperr.BadGateway("PAYMENT_GATEWAY_ERROR", "Payment gateway is temporarily unavailable")
	}

	var result struct {
		CFOrderID        string  `json:"cf_order_id"`
		OrderID          string  `json:"order_id"`
		OrderAmount      float64 `json:"order_amount"`
		OrderCurrency    string  `json:"order_currency"`
		PaymentSessionID string  `json:"payment_session_id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, err
	}
	if result.OrderID == "" {
		result.OrderID = result.CFOrderID
	}
	if result.OrderID == "" || result.PaymentSessionID == "" {
		return nil, fmt.Errorf("cashfree returned an incomplete order")
	}
	return &ProviderOrder{
		OrderID:       result.OrderID,
		SessionID:     result.PaymentSessionID,
		Amount:        result.OrderAmount,
		Currency:      result.OrderCurrency,
		CheckoutURL:   c.checkoutBaseURL + "/pg/view?payment_session_id=" + url.QueryEscape(result.PaymentSessionID),
		CustomerEmail: customerEmail,
		CustomerPhone: customerPhone,
	}, nil
}

func (c *CashfreeClient) GetOrderStatus(ctx context.Context, orderID string) (*ProviderOrderStatus, error) {
	if c == nil || c.apiKey == "" || c.apiSecret == "" {
		return nil, fmt.Errorf("cashfree credentials not configured")
	}
	if strings.TrimSpace(orderID) == "" {
		return nil, fmt.Errorf("order id required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/pg/orders/%s", c.baseURL, url.PathEscape(strings.TrimSpace(orderID))), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-client-id", c.apiKey)
	req.Header.Set("x-client-secret", c.apiSecret)
	req.Header.Set("x-api-version", "2026-01-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		cleanBody := strings.TrimSpace(string(body))
		logger.Error("cashfree get order status error", "orderId", orderID, "status", resp.StatusCode, "body", cleanBody)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, apperr.BadGateway("PAYMENT_GATEWAY_AUTH_FAILED",
				"Payment gateway authentication failed while verifying order status")
		}
		return nil, apperr.BadGateway("PAYMENT_GATEWAY_ERROR", "Unable to verify payment status with gateway")
	}

	var out struct {
		OrderID       string  `json:"order_id"`
		CFOrderID     string  `json:"cf_order_id"`
		OrderAmount   float64 `json:"order_amount"`
		OrderCurrency string  `json:"order_currency"`
		OrderStatus   string  `json:"order_status"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if out.OrderID == "" {
		out.OrderID = out.CFOrderID
	}
	return &ProviderOrderStatus{OrderID: out.OrderID, Status: out.OrderStatus, Amount: out.OrderAmount, Currency: out.OrderCurrency}, nil
}

func (c *CashfreeClient) Refund(ctx context.Context, orderID, refundID string, amount float64, currency, reason string) (*ProviderRefund, error) {
	if c == nil || c.apiKey == "" || c.apiSecret == "" {
		return nil, fmt.Errorf("cashfree credentials not configured")
	}
	payload := map[string]any{
		"refund_id":     refundID,
		"refund_amount": amount,
		"refund_note":   strings.TrimSpace(reason),
		"refund_speed":  "STANDARD",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	reqURL := fmt.Sprintf("%s/pg/orders/%s/refunds", c.baseURL, url.PathEscape(orderID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-client-id", c.apiKey)
	req.Header.Set("x-client-secret", c.apiSecret)
	req.Header.Set("x-api-version", "2026-01-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		logger.Error("cashfree refund error", "orderId", orderID, "refundId", refundID, "status", resp.StatusCode, "body", strings.TrimSpace(string(respBody)))
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return nil, apperr.BadGateway("PAYMENT_GATEWAY_REJECTED", "Payment gateway rejected the refund request")
		}
		return nil, apperr.BadGateway("PAYMENT_GATEWAY_ERROR", "Payment gateway refund request failed")
	}
	var out struct {
		CFRefundID string `json:"cf_refund_id"`
		RefundID   string `json:"refund_id"`
		Status     string `json:"refund_status"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, err
	}
	gatewayID := out.CFRefundID
	if gatewayID == "" {
		gatewayID = out.RefundID
	}
	if gatewayID == "" {
		gatewayID = refundID
	}
	return &ProviderRefund{RefundID: gatewayID, Status: out.Status}, nil
}

func (c *CashfreeClient) GetRefundStatus(ctx context.Context, orderID, refundID string) (*ProviderRefund, error) {
	if c == nil || c.apiKey == "" || c.apiSecret == "" {
		return nil, fmt.Errorf("cashfree credentials not configured")
	}
	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(refundID) == "" {
		return nil, fmt.Errorf("order id and refund id are required")
	}
	reqURL := fmt.Sprintf("%s/pg/orders/%s/refunds/%s", c.baseURL, url.PathEscape(orderID), url.PathEscape(refundID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-client-id", c.apiKey)
	req.Header.Set("x-client-secret", c.apiSecret)
	req.Header.Set("x-api-version", "2026-01-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		logger.Error("cashfree get refund status error", "orderId", orderID, "refundId", refundID, "status", resp.StatusCode, "body", strings.TrimSpace(string(respBody)))
		return nil, apperr.BadGateway("PAYMENT_GATEWAY_ERROR", "Unable to verify refund status with gateway")
	}
	var out struct {
		CFRefundID string `json:"cf_refund_id"`
		RefundID   string `json:"refund_id"`
		Status     string `json:"refund_status"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, err
	}
	gatewayID := out.CFRefundID
	if gatewayID == "" {
		gatewayID = out.RefundID
	}
	if gatewayID == "" {
		gatewayID = refundID
	}
	return &ProviderRefund{RefundID: gatewayID, Status: out.Status}, nil
}

func parseWebhookTimestamp(raw string) (time.Time, bool) {
	ts := strings.TrimSpace(raw)
	if ts == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(ts, 10, 64); err == nil && n > 0 {
		// Cashfree sends epoch milliseconds (13+ digits) or seconds (10 digits).
		if n >= 1_000_000_000_000 {
			return time.UnixMilli(n), true
		}
		return time.Unix(n, 0), true
	}
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func (c *CashfreeClient) VerifyWebhook(body []byte, signature, timestamp string) bool {
	if c == nil {
		return false
	}
	signature = strings.TrimSpace(signature)
	secret := strings.TrimSpace(c.webhookSecret)
	if signature == "" || secret == "" {
		return false
	}

	ts := strings.TrimSpace(timestamp)
	if strings.EqualFold(c.env, "production") && ts == "" {
		return false
	}
	if ts != "" {
		parsedTS, ok := parseWebhookTimestamp(ts)
		if !ok {
			return false
		}
		nowFn := c.now
		if nowFn == nil {
			nowFn = time.Now
		}
		skew := c.maxWebhookSkew
		if skew <= 0 {
			skew = defaultMaxWebhookSkew
		}
		diff := nowFn().Sub(parsedTS)
		if diff < 0 {
			diff = -diff
		}
		if diff > skew {
			return false
		}
	}

	candidates := make([]string, 0, 2)
	if ts != "" {
		h := hmac.New(sha256.New, []byte(secret))
		_, _ = h.Write([]byte(ts))
		_, _ = h.Write(body)
		candidates = append(candidates, base64.StdEncoding.EncodeToString(h.Sum(nil)))
	} else {
		h := hmac.New(sha256.New, []byte(secret))
		_, _ = h.Write(body)
		candidates = append(candidates, base64.StdEncoding.EncodeToString(h.Sum(nil)))
	}
	for _, want := range candidates {
		if hmac.Equal([]byte(want), []byte(signature)) {
			return true
		}
	}
	return false
}

// MockPaymentProvider supplies a zero-dependency provider for unit testing and local development.
type MockPaymentProvider struct {
	BaseURL              string
	MockStatus           string
	Secret               string
	AllowMagicSignatures bool
	CreatedOrder         *ProviderOrder
}

func NewMockPaymentProvider() *MockPaymentProvider {
	return &MockPaymentProvider{
		BaseURL:              "https://sandbox.cashfree.com",
		MockStatus:           "PAID",
		Secret:               "mock-cashfree-secret",
		AllowMagicSignatures: false,
	}
}

func (m *MockPaymentProvider) CreateOrder(ctx context.Context, bookingID string, userID int64, amount float64, currency string, customerEmail string, customerPhone string) (*ProviderOrder, error) {
	if amount <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}
	if currency == "" {
		currency = "INR"
	}
	cleanID := strings.ReplaceAll(bookingID, "-", "")
	if len(cleanID) > 16 {
		cleanID = cleanID[:16]
	}
	now := time.Now().Unix()
	suffix := randHex(4)
	orderID := fmt.Sprintf("cf_mock_%s_%d_%s", cleanID, now, suffix)
	sessionID := fmt.Sprintf("session_mock_%s_%d_%s", cleanID, now, suffix)
	checkoutURL := fmt.Sprintf("%s/mock-checkout?payment_session_id=%s", m.BaseURL, sessionID)

	order := &ProviderOrder{
		OrderID:       orderID,
		SessionID:     sessionID,
		CheckoutURL:   checkoutURL,
		Amount:        amount,
		Currency:      currency,
		Status:        "ACTIVE",
		CustomerEmail: customerEmail,
		CustomerPhone: customerPhone,
	}
	m.CreatedOrder = order
	return order, nil
}

func (m *MockPaymentProvider) GetOrderStatus(ctx context.Context, orderID string) (*ProviderOrderStatus, error) {
	status := m.MockStatus
	if status == "" {
		status = "PAID"
	}
	return &ProviderOrderStatus{
		OrderID:  orderID,
		Status:   status,
		Currency: "INR",
	}, nil
}

func (m *MockPaymentProvider) Refund(ctx context.Context, orderID, refundID string, amount float64, currency, reason string) (*ProviderRefund, error) {
	return &ProviderRefund{
		RefundID: refundID,
		Status:   "SUCCESS",
	}, nil
}

func (m *MockPaymentProvider) GetRefundStatus(ctx context.Context, orderID, refundID string) (*ProviderRefund, error) {
	return &ProviderRefund{
		RefundID: refundID,
		Status:   "SUCCESS",
	}, nil
}

func (m *MockPaymentProvider) VerifyWebhook(body []byte, signature, timestamp string) bool {
	if m == nil {
		return false
	}
	signature = strings.TrimSpace(signature)
	if signature == "" {
		return false
	}
	if m.AllowMagicSignatures && (signature == "mock-valid-signature" || signature == "test-sig") {
		return true
	}
	if strings.TrimSpace(m.Secret) == "" {
		return false
	}
	candidates := make([]string, 0, 2)
	if strings.TrimSpace(timestamp) != "" {
		h := hmac.New(sha256.New, []byte(m.Secret))
		_, _ = h.Write([]byte(timestamp))
		_, _ = h.Write(body)
		candidates = append(candidates, base64.StdEncoding.EncodeToString(h.Sum(nil)))
	}
	h := hmac.New(sha256.New, []byte(m.Secret))
	_, _ = h.Write(body)
	candidates = append(candidates, base64.StdEncoding.EncodeToString(h.Sum(nil)))
	for _, want := range candidates {
		if hmac.Equal([]byte(want), []byte(signature)) {
			return true
		}
	}
	return false
}
