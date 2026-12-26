package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validProdConfig(t *testing.T) Config {
	t.Helper()
	t.Setenv("APP_ENV", "production")
	t.Setenv("PUBLIC_BASE_URL", "https://api.example.com")
	t.Setenv("DB_PASSWORD", "Str0ng!DbPass#2026")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "noreply@example.com")
	t.Setenv("AWS_S3_BUCKET", "venue-prod-media")
	t.Setenv("TRUSTED_PROXIES", "127.0.0.1")

	return Config{
		ServerPort:            "8080",
		DatabaseURL:           "postgres://app:Str0ng!DbPass#2026@db.internal:5432/venue?sslmode=require",
		JWTSecret:             "0123456789abcdef-0123456789abcde",
		ResetPasswordURL:      "https://app.example.com/reset-password",
		PublicBaseURL:         "https://api.example.com",
		PaymentReturnURL:      "https://app.example.com/payments/return",
		WebhookSecret:         "prod_wh_secret_1234567890",
		CashfreeEnv:           "production",
		CashfreeClientID:      "98765432109876",
		CashfreeClientSecret:  "cfsk_ma_prod_abcdef123456",
		CashfreeWebhookSecret: "prod_wh_secret_1234567890",
		CashfreeBaseURL:       "https://api.cashfree.com",
		GoogleClientID:        "123456-abc.apps.googleusercontent.com",
		GoogleAuthRequired:    true,
		CORSOrigins:           []string{"https://app.example.com"},
	}
}

func assertHasProblem(t *testing.T, problems []string, substr string) {
	t.Helper()
	for _, p := range problems {
		if strings.Contains(p, substr) {
			return
		}
	}
	t.Fatalf("expected problem containing %q, got %v", substr, problems)
}

func TestConfigValidate_ProductionSuccess(t *testing.T) {
	cfg := validProdConfig(t)
	if problems := cfg.Validate(); len(problems) > 0 {
		t.Fatalf("expected zero problems for valid production config, got %v", problems)
	}
}

func TestConfigValidate_CashfreeProductionChecks(t *testing.T) {
	t.Run("missing cashfree credentials", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.CashfreeClientID = ""
		cfg.CashfreeClientSecret = ""
		assertHasProblem(t, cfg.Validate(), "CASHFREE_CLIENT_ID")
	})

	t.Run("sandbox credentials rejected in production", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.CashfreeClientID = "TEST123456"
		cfg.CashfreeClientSecret = "cfsk_ma_test_abc"
		assertHasProblem(t, cfg.Validate(), "sandbox credentials")
	})

	t.Run("sandbox env and base URL rejected in production", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.CashfreeEnv = "sandbox"
		cfg.CashfreeBaseURL = "https://sandbox.cashfree.com"
		problems := cfg.Validate()
		assertHasProblem(t, problems, "CASHFREE_ENV")
		assertHasProblem(t, problems, "sandbox")
	})

	t.Run("mock payment and weak webhook secret rejected", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.AllowMockPayment = true
		cfg.CashfreeWebhookSecret = "mock-cashfree-secret"
		problems := cfg.Validate()
		assertHasProblem(t, problems, "ALLOW_MOCK_PAYMENT")
		assertHasProblem(t, problems, "CASHFREE_WEBHOOK_SECRET")
	})
}

func TestConfigValidate_CORSAndTLSChecks(t *testing.T) {
	t.Run("empty CORS rejected", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.CORSOrigins = []string{"  "}
		assertHasProblem(t, cfg.Validate(), "CORS_ORIGINS is empty")
	})

	t.Run("http, loopback, wildcard, trailing slash rejected", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.CORSOrigins = []string{
			"http://app.example.com",
			"https://127.0.0.1:3000",
			"https://*.example.com",
			"https://app.example.com/",
		}
		problems := cfg.Validate()
		assertHasProblem(t, problems, "non-HTTPS")
		assertHasProblem(t, problems, "loopback")
		assertHasProblem(t, problems, "wildcard")
		assertHasProblem(t, problems, "trailing slash")
	})

	t.Run("http reset password and return url rejected", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.ResetPasswordURL = "http://app.example.com/reset-password"
		cfg.PaymentReturnURL = "http://127.0.0.1:8080/return"
		problems := cfg.Validate()
		assertHasProblem(t, problems, "FRONTEND_RESET_PASSWORD_URL")
		assertHasProblem(t, problems, "PAYMENT_RETURN_URL")
	})

	t.Run("google client id required unless explicitly opted out", func(t *testing.T) {
		cfg := validProdConfig(t)
		cfg.GoogleClientID = ""
		assertHasProblem(t, cfg.Validate(), "GOOGLE_CLIENT_ID")

		cfg.GoogleAuthRequired = false
		if problems := cfg.Validate(); len(problems) > 0 {
			t.Fatalf("expected no problems when GOOGLE_AUTH_REQUIRED=false, got %v", problems)
		}
	})
}

func TestEnvWinsOverridesDotEnvInProduction(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "APP_ENV=dev\nCASHFREE_ENV=sandbox\nCASHFREE_CLIENT_ID=TEST_DEV\nCASHFREE_CLIENT_SECRET=cfsk_ma_test_dev\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("APP_ENV", "production")
	t.Setenv("CASHFREE_ENV", "production")
	t.Setenv("CASHFREE_CLIENT_ID", "999999")
	t.Setenv("CASHFREE_CLIENT_SECRET", "cfsk_ma_prod_real")

	loadDotEnv(envPath)

	if got := os.Getenv("APP_ENV"); got != "production" {
		t.Fatalf("APP_ENV overwritten by .env: got %q", got)
	}
	if got := os.Getenv("CASHFREE_ENV"); got != "production" {
		t.Fatalf("CASHFREE_ENV overwritten by .env: got %q", got)
	}
	if got := os.Getenv("CASHFREE_CLIENT_ID"); got != "999999" {
		t.Fatalf("CASHFREE_CLIENT_ID overwritten by .env: got %q", got)
	}
	if got := os.Getenv("CASHFREE_CLIENT_SECRET"); got != "cfsk_ma_prod_real" {
		t.Fatalf("CASHFREE_CLIENT_SECRET overwritten by .env: got %q", got)
	}
}

func TestConfigValidate_RejectsBase64SecretDecodingUnder32Bytes(t *testing.T) {
	cfg := validProdConfig(t)
	// 32 valid base64 chars decodes to only 24 bytes (rejected by jwt.NewSigner)
	cfg.JWTSecret = "0123456789abcdef0123456789abcdef"
	assertHasProblem(t, cfg.Validate(), "decodes to 24 bytes")
}

func TestConfigValidate_MissingNotificationCredentialsDoNotBlockStartup(t *testing.T) {
	cfg := validProdConfig(t)
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("TWILIO_SID", "")
	t.Setenv("TWILIO_TOKEN", "")
	t.Setenv("TWILIO_FROM", "")

	if problems := cfg.Validate(); len(problems) > 0 {
		t.Fatalf("missing notification credentials must never block startup, got %v", problems)
	}
	if warnings := cfg.NotificationWarnings(); len(warnings) == 0 {
		t.Fatal("expected non-fatal NotificationWarnings when notification credentials are absent")
	}
}
