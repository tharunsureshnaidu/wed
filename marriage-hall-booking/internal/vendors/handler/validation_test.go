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
		{"missing kyc documentUrl", http.MethodPut, "/api/v1/vendors/me", `{"kyc":{"gstNumber":"29ABCDE1234F1Z5"}}`},
		{"bad kyc doc url", http.MethodPut, "/api/v1/vendors/me", `{"kyc":{"documentUrl":"javascript:alert(1)"}}`},
		{"invalid GST", http.MethodPut, "/api/v1/vendors/me", `{"kyc":{"documentUrl":"https://example.com/doc.pdf","gstNumber":"BADGST"}}`},
		{"invalid PAN", http.MethodPut, "/api/v1/vendors/me", `{"kyc":{"documentUrl":"https://example.com/doc.pdf","panNumber":"BADPAN"}}`},
		{"blank kyc businessName", http.MethodPut, "/api/v1/vendors/me", `{"kyc":{"documentUrl":"https://example.com/doc.pdf","businessName":"   "}}`},
		{"invalid IFSC", http.MethodPut, "/api/v1/vendors/me", `{"bankAccount":{"accountNumber":"1234567890","ifsc":"BADIFSC","holderName":"Alice"}}`},
		{"invalid account digits", http.MethodPut, "/api/v1/vendors/me", `{"bankAccount":{"accountNumber":"abc","ifsc":"HDFC0001234","holderName":"Alice"}}`},
		{"missing bank holderName", http.MethodPut, "/api/v1/vendors/me", `{"bankAccount":{"accountNumber":"1234567890","ifsc":"HDFC0001234"}}`},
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

	// Removed standalone routes must no longer be registered.
	removed := []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/api/v1/vendors/me/kyc"},
		{http.MethodPut, "/api/v1/vendors/me/bank-account"},
		{http.MethodGet, "/api/v1/vendors/me/properties"},
	}
	for _, tc := range removed {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+superTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s should be removed, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestValidateVendorReqNormalizesKycTaxIDs(t *testing.T) {
	gst := " 29abcde1234f1z5 "
	pan := " abcde1234f "
	bname := " Verma Royal Venues Pvt Ltd "
	req := &vendorReq{
		Kyc: &kycReq{
			DocumentURL:  "https://example.com/kyc.pdf",
			GstNumber:    &gst,
			PanNumber:    &pan,
			BusinessName: &bname,
		},
	}
	if errs := validateVendorReq(req); len(errs) > 0 {
		t.Fatalf("expected normalized GST/PAN to pass, got %s", errs.Message())
	}
	if *req.Kyc.GstNumber != "29ABCDE1234F1Z5" {
		t.Fatalf("got GST %q, want 29ABCDE1234F1Z5", *req.Kyc.GstNumber)
	}
	if *req.Kyc.PanNumber != "ABCDE1234F" {
		t.Fatalf("got PAN %q, want ABCDE1234F", *req.Kyc.PanNumber)
	}
	if *req.Kyc.BusinessName != "Verma Royal Venues Pvt Ltd" {
		t.Fatalf("got kyc.businessName %q, want trimmed value", *req.Kyc.BusinessName)
	}
}
