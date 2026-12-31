package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestVendorAuthAndValidationEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	vendorTok, _ := signer.Generate("vendor@example.com", "10", domain.RoleHallOwner)
	custTok, _ := signer.Generate("cust@example.com", "11", domain.RoleCustomer)

	// Unauthenticated and customer role gates
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/vendors/me"},
		{http.MethodPut, "/api/v1/vendors/me"},
		{http.MethodGet, "/api/v1/vendors/dashboard"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token: got %d, want 401", ep.method, ep.path, rec.Code)
		}

		req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+custTok)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s as customer: got %d, want 403", ep.method, ep.path, rec.Code)
		}
	}

	// Extended validation edge cases on PUT /api/v1/vendors/me
	cases := []struct {
		name     string
		body     string
		wantCode int
	}{
		{"malformed json", `{`, http.StatusBadRequest},
		{"businessName too long", `{"businessName":"` + strings.Repeat("a", 256) + `"}`, http.StatusBadRequest},
		{"businessAddress too long", `{"businessAddress":"` + strings.Repeat("a", 2001) + `"}`, http.StatusBadRequest},
		{"businessPhone invalid", `{"businessPhone":"0987654321"}`, http.StatusBadRequest},
		{"businessEmail invalid", `{"businessEmail":"not-email"}`, http.StatusBadRequest},
		{"website invalid scheme", `{"website":"ftp://example.com"}`, http.StatusBadRequest},
		{"upiId invalid", `{"upiId":"bad-upi"}`, http.StatusBadRequest},
		{"coverImageUrl too long", `{"coverImageUrl":"https://example.com/` + strings.Repeat("a", 500) + `"}`, http.StatusBadRequest},
		{"kyc documentUrl too long", `{"kyc":{"documentUrl":"https://example.com/` + strings.Repeat("a", 500) + `"}}`, http.StatusBadRequest},
		{"kyc businessName too long", `{"kyc":{"documentUrl":"https://example.com/k.pdf","businessName":"` + strings.Repeat("a", 256) + `"}}`, http.StatusBadRequest},
		{"bank account 8 digits", `{"bankAccount":{"accountNumber":"12345678","ifsc":"ICIC0001234","holderName":"Raj"}}`, http.StatusBadRequest},
		{"bank account 19 digits", `{"bankAccount":{"accountNumber":"1234567890123456789","ifsc":"ICIC0001234","holderName":"Raj"}}`, http.StatusBadRequest},
		{"bank holderName too long", `{"bankAccount":{"accountNumber":"123456789012","ifsc":"ICIC0001234","holderName":"` + strings.Repeat("a", 151) + `"}}`, http.StatusBadRequest},
		{"bank ifsc missing 0 at 5th char", `{"bankAccount":{"accountNumber":"123456789012","ifsc":"ICIC1001234","holderName":"Raj"}}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/v1/vendors/me", strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+vendorTok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestMaskAccountEdgeCases(t *testing.T) {
	cases := map[string]string{
		"":                   "",
		"123":                "***",
		"1234":               "****",
		"123456789":          "*****6789",
		" 123456789012 ":     "********9012",
		"123456789012345678": "**************5678",
	}
	for in, want := range cases {
		if got := mask(in); got != want {
			t.Fatalf("mask(%q) = %q, want %q", in, got, want)
		}
	}
}
