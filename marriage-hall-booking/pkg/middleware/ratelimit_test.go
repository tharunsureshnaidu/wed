package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitBucketMatchingAndRuntimeDisable(t *testing.T) {
	// Prefix isolation: /register/verify-email must NOT consume /register's 5/hr budget.
	if b := matchRateBucket("/api/v1/auth/register"); b.prefix != "register" {
		t.Fatalf("got %q, want register", b.prefix)
	}
	if b := matchRateBucket("/api/v1/auth/register/vendor"); b.prefix != "register" {
		t.Fatalf("got %q, want register", b.prefix)
	}
	if b := matchRateBucket("/api/v1/auth/portal/login"); b.prefix != "login" {
		t.Fatalf("/api/v1/auth/portal/login got %q, want login", b.prefix)
	}
	if b := matchRateBucket("/api/v1/auth/register/verify-email"); b.prefix != "global" {
		t.Fatalf("verify-email collided with register bucket: got %q", b.prefix)
	}
	if b := matchRateBucket("/api/v1/auth/register/verify-phone"); b.prefix != "global" {
		t.Fatalf("verify-phone collided with register bucket: got %q", b.prefix)
	}
	if b := matchRateBucket("/api/contact-us"); b.prefix != "contact_us" {
		t.Fatalf("/api/contact-us got %q, want contact_us", b.prefix)
	}

	t.Setenv("RATE_LIMIT_DISABLED", "true")
	called := false
	mw := RateLimit(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil))
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("expected runtime RATE_LIMIT_DISABLED=true to bypass limiter cleanly")
	}
}
