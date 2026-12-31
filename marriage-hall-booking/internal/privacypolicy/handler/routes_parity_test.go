package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestPrivacyPolicyRoutesRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path, wantPattern string
	}{
		{http.MethodGet, "/api/v1/privacy-policy", "GET /api/v1/privacy-policy"},
		{http.MethodGet, "/api/admin/privacy-policy/1", "GET /api/admin/privacy-policy/{id}"},
		{http.MethodPost, "/api/admin/privacy-policy/1/activate", "POST /api/admin/privacy-policy/{id}/activate"},
		{http.MethodPost, "/api/admin/privacy-policy/1/deactivate", "POST /api/admin/privacy-policy/{id}/deactivate"},
		{http.MethodGet, "/api/v1/admin/privacy-policy/1", "GET /api/v1/admin/privacy-policy/{id}"},
		{http.MethodPost, "/api/v1/admin/privacy-policy/1/activate", "POST /api/v1/admin/privacy-policy/{id}/activate"},
		{http.MethodPost, "/api/v1/admin/privacy-policy/1/deactivate", "POST /api/v1/admin/privacy-policy/{id}/deactivate"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != tc.wantPattern {
			t.Errorf("%s %s: pattern = %q, want %q", tc.method, tc.path, pattern, tc.wantPattern)
		}
	}
}
