package config

import (
	"bufio"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ServerPort   string
	DatabaseURL  string
	RedisAddr    string
	KafkaBrokers []string

	JWTSecret             string
	JWTExpiry             time.Duration
	JWTRefreshExpiry      time.Duration
	ResetPasswordURL      string
	LogOtpCodes           bool
	WebhookSecret         string
	PublicBaseURL         string
	PublicShareBaseURL    string
	AndroidAppPackage     string
	AndroidAppSHA256      string
	PlayStoreURL          string
	PaymentReturnURL      string
	AllowMockPayment      bool
	CashfreeEnv           string
	CashfreeClientID      string
	CashfreeClientSecret  string
	CashfreeWebhookSecret string
	CashfreeBaseURL       string
	CashfreeAppID         string
	GoogleClientID        string
	GoogleAuthRequired    bool
	CORSOrigins           []string
}

// Load reads .env (if present) into the process environment, then reads config
// from environment variables.
//
// .env deliberately OVERRIDES pre-existing env vars. This machine exports
// MySQL-era DB_* vars globally (DB_PORT=3306, DB_NAME=booking_db) left over
// from the Java service; with the usual "real env wins" precedence the app
// silently dials a dead MySQL instead of the Postgres named in .env.
func Load() Config {
	loadDotEnv(".env")

	return Config{
		ServerPort: env("SERVER_PORT", "8080"),
		// sslmode is configurable because it was hardcoded to disable, which
		// sends the password and every row in clear text. That is fine over a
		// loopback socket and wrong across a VPC, and Validate() rejects
		// disable against a remote host - but it could not be fixed without
		// this knob.
		DatabaseURL: (&url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(env("DB_USERNAME", "postgres"), env("DB_PASSWORD", "postgres")),
			Host:     env("DB_HOST", "localhost") + ":" + env("DB_PORT", "5432"),
			Path:     "/" + env("DB_NAME", "venue"),
			RawQuery: "sslmode=" + url.QueryEscape(env("DB_SSLMODE", "disable")),
		}).String(),
		RedisAddr: env("REDIS_ADDR", "localhost:6379"),
		// KAFKA_BROKERS present but empty means "no Kafka", which env() cannot
		// express - it treats empty as unset and returns the fallback. Checked
		// here so a deployment without Kafka can turn publishing off rather
		// than logging a dropped event for every booking.
		KafkaBrokers: kafkaBrokers(),

		JWTSecret:             env("JWT_SECRET", ""),
		JWTExpiry:             ms(env("JWT_EXPIRATION_MS", "3600000")),            // 1 hour
		JWTRefreshExpiry:      ms(env("JWT_REFRESH_EXPIRATION_MS", "2592000000")), // 30 days, sliding
		ResetPasswordURL:      env("FRONTEND_RESET_PASSWORD_URL", "http://localhost:3000/reset-password"),
		LogOtpCodes:           env("LOG_OTP_CODES", "false") == "true",
		WebhookSecret:         env("PAYMENT_WEBHOOK_SECRET", ""),
		PublicBaseURL:         env("PUBLIC_BASE_URL", ""),
		PublicShareBaseURL:    env("PUBLIC_SHARE_BASE_URL", env("PUBLIC_BASE_URL", "")),
		AndroidAppPackage:     env("ANDROID_APP_PACKAGE", "com.venu"),
		AndroidAppSHA256:      env("ANDROID_APP_SHA256", ""),
		PlayStoreURL:          env("PLAY_STORE_URL", ""),
		PaymentReturnURL:      env("PAYMENT_RETURN_URL", ""),
		AllowMockPayment:      strings.EqualFold(env("ALLOW_MOCK_PAYMENT", "false"), "true"),
		CashfreeEnv:           env("CASHFREE_ENV", "sandbox"),
		CashfreeClientID:      resolveCashfreeClientID(env("CASHFREE_CLIENT_ID", ""), env("CASHFREE_APP_ID", "")),
		CashfreeClientSecret:  env("CASHFREE_CLIENT_SECRET", ""),
		CashfreeWebhookSecret: env("CASHFREE_WEBHOOK_SECRET", env("PAYMENT_WEBHOOK_SECRET", "")),
		CashfreeBaseURL:       env("CASHFREE_BASE_URL", "https://sandbox.cashfree.com"),
		CashfreeAppID:         env("CASHFREE_APP_ID", ""),
		GoogleClientID:        env("GOOGLE_CLIENT_ID", ""),
		GoogleAuthRequired:    !strings.EqualFold(env("GOOGLE_AUTH_REQUIRED", "true"), "false"),
		CORSOrigins:           strings.Split(env("CORS_ORIGINS", "http://localhost:3000"), ","),
	}
}

// kafkaBrokers reads KAFKA_BROKERS, distinguishing "set to empty" (Kafka
// disabled) from "not set at all" (use the local default).
func kafkaBrokers() []string {
	v, ok := os.LookupEnv("KAFKA_BROKERS")
	if !ok {
		return []string{"localhost:9092"}
	}
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func resolveCashfreeClientID(clientID, appID string) string {
	clientID = strings.TrimSpace(clientID)
	appID = strings.TrimSpace(appID)
	if clientID == "" {
		return appID
	}
	// Payment Gateway (PG) App IDs start with TEST (sandbox) or digits (prod),
	// whereas CF... keys belong to Cashfree Secure ID. If both are set and
	// CASHFREE_CLIENT_ID is a Secure ID key, prefer CASHFREE_APP_ID.
	if strings.HasPrefix(strings.ToUpper(clientID), "CF") && appID != "" && !strings.HasPrefix(strings.ToUpper(appID), "CF") {
		return appID
	}
	return clientID
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ponytail: 20-line parser instead of godotenv. No multiline support;
// swap in github.com/joho/godotenv if .env ever needs that.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		// Protect real process/container environment variables from being
		// overwritten by a baked-in .env file.
		if _, present := os.LookupEnv(k); present {
			continue
		}
		os.Setenv(k, v)
	}
}

// envWins lists the keys where a real environment variable beats .env. These
// describe where the process is running rather than what it talks to, so the
// deployment - not a file baked into the image - has the final say.
var envWins = map[string]bool{
	"APP_ENV":                     true,
	"PUBLIC_BASE_URL":             true,
	"PUBLIC_SHARE_BASE_URL":       true,
	"ANDROID_APP_PACKAGE":         true,
	"ANDROID_APP_SHA256":          true,
	"PLAY_STORE_URL":              true,
	"TRUSTED_PROXIES":             true,
	"LOG_LEVEL":                   true,
	"DB_SSLMODE":                  true,
	// Security-relevant switches a deployment must be able to turn off even
	// when a development .env is present in the image.
	"OTP_FIXED_CODE":              true,
	"LOG_OTP_CODES":               true,
	"CORS_ORIGINS":                true,
	"JWT_SECRET":                  true,
	"RATE_LIMIT_DISABLED":         true,
	"FRONTEND_RESET_PASSWORD_URL": true,
	"PAYMENT_RETURN_URL":          true,
	"PAYMENT_WEBHOOK_SECRET":      true,
	"ALLOW_MOCK_PAYMENT":          true,
	"CASHFREE_ENV":                true,
	"CASHFREE_BASE_URL":           true,
	"CASHFREE_CLIENT_ID":          true,
	"CASHFREE_CLIENT_SECRET":      true,
	"CASHFREE_WEBHOOK_SECRET":     true,
	"CASHFREE_APP_ID":             true,
	"GOOGLE_CLIENT_ID":            true,
	"GOOGLE_AUTH_REQUIRED":        true,
}

func ms(v string) time.Duration {
	n, err := strconv.Atoi(v)
	if err != nil {
		panic("invalid duration (want milliseconds): " + v)
	}
	return time.Duration(n) * time.Millisecond
}
