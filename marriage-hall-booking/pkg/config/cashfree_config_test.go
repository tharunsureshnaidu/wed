package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCashfreeClientID(t *testing.T) {
	if got := resolveCashfreeClientID("", "TEST123"); got != "TEST123" {
		t.Fatalf("expected fallback to appID TEST123, got %q", got)
	}
	if got := resolveCashfreeClientID("CF11320083DC", "TEST11320083"); got != "TEST11320083" {
		t.Fatalf("expected PG appID to win over Secure ID CF..., got %q", got)
	}
	if got := resolveCashfreeClientID("TEST11320083", "OTHER"); got != "TEST11320083" {
		t.Fatalf("expected TEST clientID to be preserved, got %q", got)
	}
	if got := resolveCashfreeClientID("CF11320083DC", ""); got != "CF11320083DC" {
		t.Fatalf("expected CF clientID when no appID exists, got %q", got)
	}
}

func TestLoadDotEnvStripsQuotes(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "CASHFREE_CLIENT_ID=\"TEST11320083\"\nCASHFREE_CLIENT_SECRET='cfsk_ma_test_abc'\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Unsetenv("CASHFREE_CLIENT_ID")
		os.Unsetenv("CASHFREE_CLIENT_SECRET")
	})

	loadDotEnv(envPath)

	if got := os.Getenv("CASHFREE_CLIENT_ID"); got != "TEST11320083" {
		t.Fatalf("expected unquoted TEST11320083, got %q", got)
	}
	if got := os.Getenv("CASHFREE_CLIENT_SECRET"); got != "cfsk_ma_test_abc" {
		t.Fatalf("expected unquoted cfsk_ma_test_abc, got %q", got)
	}
}
