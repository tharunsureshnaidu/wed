package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestFeedbackAdminRoutesRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path, wantPattern string
	}{
		{http.MethodGet, "/api/admin/feedback/summary", "GET /api/admin/feedback/summary"},
		{http.MethodGet, "/api/v1/admin/feedback/summary", "GET /api/v1/admin/feedback/summary"},
		{http.MethodGet, "/api/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "GET /api/admin/feedback/{id}"},
		{http.MethodPut, "/api/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "PUT /api/admin/feedback/{id}"},
		{http.MethodGet, "/api/v1/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "GET /api/v1/admin/feedback/{id}"},
		{http.MethodPut, "/api/v1/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/admin/feedback/{id}"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != tc.wantPattern {
			t.Errorf("%s %s: pattern = %q, want %q", tc.method, tc.path, pattern, tc.wantPattern)
		}
	}
}
