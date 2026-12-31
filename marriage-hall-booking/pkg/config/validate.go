package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/notify"
)

func decodedJWTKeyLen(secret string) int {
	key, err := base64.StdEncoding.DecodeString(secret)
	if err != nil {
		key = []byte(secret)
	}
	return len(key)
}

// IsProduction reports whether this process is meant to serve real users.
// Anything other than an explicit production marker is treated as development,
// so a missing APP_ENV never silently relaxes a check.
func IsProduction() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))) {
	case "prod", "production":
		return true
	}
	return false
}

// Validate refuses to start on a configuration that would appear to work and
// then fail in ways nobody sees until a customer does.
//
// Every check here corresponds to something that is correct in development and
// wrong in production: a localhost URL baked into an SMS link, a dev signing
// key, an unencrypted database connection. In development they are warnings, so
// a laptop still starts with defaults.
func (c Config) Validate() []string {
	var problems []string

	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	// PUBLIC_BASE_URL is embedded in owner acknowledge links, Cashfree notify_url,
	// and uploaded media URLs.
	base := strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
	}
	validateHTTPSURL(base, "PUBLIC_BASE_URL", "acknowledge links, payment webhooks, and media URLs require a public HTTPS origin", add)

	if retURL := strings.TrimSpace(c.PaymentReturnURL); retURL != "" {
		validateHTTPSURL(retURL, "PAYMENT_RETURN_URL", "payment return URL must be a public HTTPS URL", add)
	}

	if n := decodedJWTKeyLen(c.JWTSecret); n < 32 {
		add("JWT_SECRET decodes to %d bytes: under 32 bytes is brute-forceable for a token that grants account access", n)
	}

	c.validateCashfree(add)
	c.validateCORS(add)
	c.validateGoogleAuth(add)

	// sslmode=disable sends the database password and every row in clear text.
	// Fine over a loopback socket, not over a VPC.
	if strings.Contains(c.DatabaseURL, "sslmode=disable") &&
		!strings.Contains(c.DatabaseURL, "@localhost") &&
		!strings.Contains(c.DatabaseURL, "@127.0.0.1") {
		add("DATABASE sslmode=disable against a non-local host: credentials and data cross the network unencrypted")
	}

	if os.Getenv("OTP_FIXED_CODE") != "" {
		add("OTP_FIXED_CODE is set: every OTP would be the same known value")
	}
	if c.LogOtpCodes {
		add("LOG_OTP_CODES is true: one-time codes would be written to the log file")
	}

	validateHTTPSURL(strings.TrimSpace(c.ResetPasswordURL), "FRONTEND_RESET_PASSWORD_URL", "password-reset links must point at the public HTTPS frontend", add)

	if os.Getenv("RATE_LIMIT_DISABLED") == "true" {
		add("RATE_LIMIT_DISABLED is true: login and OTP endpoints would accept unlimited guesses")
	}
	if p := os.Getenv("DB_PASSWORD"); p == "" || p == "postgres" {
		add("DB_PASSWORD is missing or set to default 'postgres': anyone who reaches the database port owns every account and payment")
	}
	// Local disk loses every upload on redeploy and is invisible to a second
	// host - including the worker, which reads spooled media by path.
	if os.Getenv("AWS_S3_BUCKET") == "" {
		add("AWS_S3_BUCKET is not set: uploaded media would go to local disk and be lost on the next redeploy")
	}

	// Trusting X-Forwarded-For from anyone lets a single machine bypass the
	// rate limiter by varying a header. Empty is the safe default, but behind a
	// load balancer it means every user shares one bucket.
	if os.Getenv("TRUSTED_PROXIES") == "" {
		add("TRUSTED_PROXIES is not set: if this service runs behind a load balancer, every request will appear to come from it and the rate limiter will treat all users as one caller")
	}

	return problems
}

// NotificationWarnings reports unconfigured or mocked notification channels as
// non-fatal startup warnings so missing vendor credentials never block startup.
func (c Config) NotificationWarnings() []string {
	senders := notify.FromEnv(nil)
	var warnings []string
	if !senders[notify.Email].Live() && !senders[notify.SMS].Live() {
		warnings = append(warnings, "no live Email or SMS provider is configured; OTPs and verification links will be mocked or skipped rather than externally delivered")
	}
	for _, ch := range []notify.Channel{notify.Email, notify.SMS, notify.WhatsApp, notify.Push} {
		desc := senders[ch].Descriptor()
		if len(desc.MissingConfig) > 0 {
			warnings = append(warnings, fmt.Sprintf("%s (%s) missing credentials: %s", ch, desc.Provider, strings.Join(desc.MissingConfig, ", ")))
		}
	}
	return warnings
}

func (c Config) validateCashfree(add func(string, ...any)) {
	if c.AllowMockPayment {
		add("ALLOW_MOCK_PAYMENT is true: mock payment provider is forbidden in production")
	}

	webhookSecret := strings.TrimSpace(c.CashfreeWebhookSecret)
	if webhookSecret == "" {
		webhookSecret = strings.TrimSpace(c.WebhookSecret)
	}
	switch {
	case webhookSecret == "":
		add("PAYMENT_WEBHOOK_SECRET / CASHFREE_WEBHOOK_SECRET is empty: payment webhooks cannot be authenticated, so anyone who finds the URL can mark a booking paid")
	case webhookSecret == "mock-cashfree-secret" || webhookSecret == "test-secret" || len(webhookSecret) < 16:
		add("CASHFREE_WEBHOOK_SECRET is weak or a development placeholder (minimum 16 characters required)")
	}

	clientID := strings.TrimSpace(c.CashfreeClientID)
	clientSecret := strings.TrimSpace(c.CashfreeClientSecret)
	if clientID == "" || clientSecret == "" {
		add("CASHFREE_CLIENT_ID (or CASHFREE_APP_ID) and CASHFREE_CLIENT_SECRET are required in production; refusing to fall back to MockPaymentProvider")
	}
	if strings.HasPrefix(strings.ToUpper(clientID), "TEST") || strings.HasPrefix(strings.ToLower(clientSecret), "cfsk_ma_test_") {
		add("Cashfree sandbox credentials (TEST* / cfsk_ma_test_*) cannot be used in production")
	}
	if !strings.EqualFold(strings.TrimSpace(c.CashfreeEnv), "production") {
		add("CASHFREE_ENV is %q: must be 'production' in production", c.CashfreeEnv)
	}
	baseURL := strings.TrimSpace(c.CashfreeBaseURL)
	if baseURL == "" {
		add("CASHFREE_BASE_URL is empty in production")
	} else {
		u, err := url.Parse(baseURL)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
			add("CASHFREE_BASE_URL %q must be a valid https:// URL", baseURL)
		} else if strings.Contains(strings.ToLower(u.Host), "sandbox") {
			add("CASHFREE_BASE_URL %q points at Cashfree sandbox in production", baseURL)
		}
	}
}

func (c Config) validateCORS(add func(string, ...any)) {
	var count int
	for _, raw := range c.CORSOrigins {
		o := strings.TrimSpace(raw)
		if o == "" {
			continue
		}
		count++
		if o == "*" || strings.Contains(o, "*") {
			add("CORS_ORIGINS contains wildcard %q: any site could call this API with a user's credentials", o)
			continue
		}
		if strings.HasSuffix(o, "/") {
			add("CORS_ORIGINS entry %q has a trailing slash; Origin headers never include trailing slashes", o)
			continue
		}
		u, err := url.Parse(o)
		if err != nil || u.Scheme == "" || u.Host == "" {
			add("CORS_ORIGINS contains invalid origin %q", o)
			continue
		}
		if !strings.EqualFold(u.Scheme, "https") {
			add("CORS_ORIGINS contains non-HTTPS origin %q", o)
		}
		if isLocalHost(u.Hostname()) {
			add("CORS_ORIGINS contains %q, a development/loopback origin", o)
		}
		if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			add("CORS_ORIGINS entry %q must be an origin only (scheme + host + optional port, no path)", o)
		}
	}
	if count == 0 {
		add("CORS_ORIGINS is empty: browser clients will be blocked in production")
	}
}

func (c Config) validateGoogleAuth(add func(string, ...any)) {
	if !c.GoogleAuthRequired {
		return
	}
	if strings.TrimSpace(c.GoogleClientID) == "" {
		add("GOOGLE_CLIENT_ID is not set (set GOOGLE_AUTH_REQUIRED=false only if Google Sign-In is intentionally disabled)")
	}
}

func validateHTTPSURL(raw, name, reason string, add func(string, ...any)) {
	if raw == "" {
		add("%s is not set: %s", name, reason)
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		add("%s is invalid (%q): %s", name, raw, reason)
		return
	}
	if isLocalHost(u.Hostname()) {
		add("%s is %q (loopback host): %s", name, raw, reason)
		return
	}
	if !strings.EqualFold(u.Scheme, "https") {
		add("%s is %q (plain HTTP): %s", name, raw, reason)
	}
}

func isLocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0"
}
