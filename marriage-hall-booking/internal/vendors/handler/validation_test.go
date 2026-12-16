package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestVendorValidationEdgeCasesAndSuperAdmin(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	superTok, _ := signer.Generate("super@example.com", "1", domain.RoleSuperAdmin)

	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"blank business name", http.MethodPut, "/api/v1/vendors/me", `{"businessName":"   "}`},
		{"xss logo url", http.MethodPut, "/api/v1/vendors/me", `{"businessName":"Royal","businessLogoUrl":"javascript:alert(1)"}`},
		{"bad kyc doc url", http.MethodPut, "/api/v1/vendors/me/kyc", `{"documentUrl":"javascript:alert(1)"}`},
		{"invalid IFSC", http.MethodPut, "/api/v1/vendors/me/bank-account", `{"accountNumber":"1234567890","ifsc":"BADIFSC","holderName":"Alice"}`},
		{"invalid account digits", http.MethodPut, "/api/v1/vendors/me/bank-account", `{"accountNumber":"abc","ifsc":"HDFC0001234","holderName":"Alice"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Authorization", "Bearer "+superTok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}
