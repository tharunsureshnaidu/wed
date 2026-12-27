package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

type stubGoogleVerifier struct {
	err error
}

func (s *stubGoogleVerifier) Verify(_ context.Context, _ string) (*service.GoogleClaims, error) {
	return nil, s.err
}

func newTestGoogleMux(verifier service.GoogleVerifier) *http.ServeMux {
	signer, _ := jwt.NewSigner(testSecret, 15*time.Minute)
	svc := service.NewAuthService(nil, nil, nil, "http://localhost:3000/reset-password")
	if verifier != nil {
		svc.SetGoogleVerifier(verifier)
	}
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func TestGoogleLoginRouteAndValidation(t *testing.T) {
	t.Run("route is registered on POST /api/v1/auth/google", func(t *testing.T) {
		mux := newTestGoogleMux(nil)
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", nil))
		if pattern != "POST /api/v1/auth/google" {
			t.Fatalf("expected pattern POST /api/v1/auth/google, got %q", pattern)
		}
	})

	t.Run("rejects malformed JSON with 400", func(t *testing.T) {
		mux := newTestGoogleMux(nil)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", bytes.NewBufferString("{bad"))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rr.Code, rr.Body.String())
		}
	})

	t.Run("rejects missing or blank idToken with 400 VALIDATION_ERROR", func(t *testing.T) {
		mux := newTestGoogleMux(nil)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", bytes.NewBufferString(`{"idToken":"   "}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rr.Code, rr.Body.String())
		}
		var body apiResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json response: %v", err)
		}
		if body.ErrorCode != "VALIDATION_ERROR" {
			t.Fatalf("expected VALIDATION_ERROR, got %q", body.ErrorCode)
		}
	})

	t.Run("rejects explicit acceptTerms false with 400", func(t *testing.T) {
		mux := newTestGoogleMux(nil)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", bytes.NewBufferString(`{"idToken":"tok","acceptTerms":false}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rr.Code, rr.Body.String())
		}
	})

	t.Run("returns 500 CONFIG_ERROR when verifier is not configured", func(t *testing.T) {
		mux := newTestGoogleMux(nil)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", bytes.NewBufferString(`{"idToken":"valid-looking-token"}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d (%s)", rr.Code, rr.Body.String())
		}
	})

	t.Run("returns 401 INVALID_CREDENTIALS when token verification fails", func(t *testing.T) {
		mux := newTestGoogleMux(&stubGoogleVerifier{err: errors.New("audience mismatch")})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google", bytes.NewBufferString(`{"idToken":"bad-token"}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d (%s)", rr.Code, rr.Body.String())
		}
		var body apiResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json response: %v", err)
		}
		if body.ErrorCode != "INVALID_CREDENTIALS" {
			t.Fatalf("expected INVALID_CREDENTIALS, got %q", body.ErrorCode)
		}
	})
}
