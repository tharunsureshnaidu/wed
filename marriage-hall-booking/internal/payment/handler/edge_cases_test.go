package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestPaymentPolicyAndRefundEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterPolicyRoutes(mux)

	ownerTok, _ := signer.Generate("owner@example.com", "50", domain.RoleHallOwner)
	custTok, _ := signer.Generate("cust@example.com", "51", domain.RoleCustomer)
	const id = "d0000000-0000-0000-0000-000000000001"

	// Auth & role gates
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/facilities/" + id + "/payment-policy"},
		{http.MethodPut, "/api/v1/facilities/" + id + "/payment-policy"},
		{http.MethodPost, "/api/v1/refunds/" + id + "?amount=100"},
		{http.MethodPost, "/api/v1/refunds/" + id + "/sync"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth: got %d, want 401", ep.method, ep.path, rec.Code)
		}
	}

	for _, ep := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/refunds/" + id + "?amount=100"},
		{http.MethodPost, "/api/v1/refunds/" + id + "/sync"},
		{http.MethodPut, "/api/v1/facilities/" + id + "/payment-policy"},
	} {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		req.Header.Set("Authorization", "Bearer "+custTok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s customer: got %d, want 403", ep.method, ep.path, rec.Code)
		}
	}

	badCases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"get policy invalid uuid", http.MethodGet, "/api/v1/facilities/bad-id/payment-policy", ""},
		{"put policy invalid uuid", http.MethodPut, "/api/v1/facilities/bad-id/payment-policy", "{}"},
		{"refund invalid payment uuid", http.MethodPost, "/api/v1/refunds/bad-id?amount=100", ""},
		{"refund missing amount", http.MethodPost, "/api/v1/refunds/" + id, ""},
		{"refund zero amount", http.MethodPost, "/api/v1/refunds/" + id + "?amount=0", ""},
		{"refund negative amount", http.MethodPost, "/api/v1/refunds/" + id + "?amount=-50", ""},
		{"refund non-numeric amount", http.MethodPost, "/api/v1/refunds/" + id + "?amount=abc", ""},
		{"refund reason over 255 runes", http.MethodPost, "/api/v1/refunds/" + id + "?amount=100&reason=" + strings.Repeat("r", 256), ""},
		{"sync refund invalid uuid", http.MethodPost, "/api/v1/refunds/bad-id/sync", ""},
		{"get payment invalid uuid", http.MethodGet, "/api/v1/payments/bad-id", ""},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+ownerTok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
