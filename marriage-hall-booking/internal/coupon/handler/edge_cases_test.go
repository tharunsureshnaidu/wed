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

func TestAdminScopeEdgeCases(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", hallType, true},
		{"HALL", hallType, true},
		{"marriage_hall", hallType, true},
		{"HOTEL", "HOTEL", true},
		{" all ", scopeAll, true},
		{"INVALID", "", false},
	}
	for _, tc := range cases {
		got, ok := adminScope(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("adminScope(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCouponHandlerEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	vendorTok, _ := signer.Generate("vendor@example.com", "20", domain.RoleHallOwner)
	custTok, _ := signer.Generate("cust@example.com", "21", domain.RoleCustomer)
	adminTok, _ := signer.Generate("admin@example.com", "22", domain.RoleAdmin)
	const validID = "a0000000-0000-0000-0000-000000000001"

	// Auth & role gates
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/coupons"},
		{http.MethodPost, "/api/v1/coupons"},
		{http.MethodPut, "/api/v1/coupons/" + validID},
		{http.MethodDelete, "/api/v1/coupons/" + validID},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth: got %d, want 401", ep.method, ep.path, rec.Code)
		}
		req := httptest.NewRequest(ep.method, ep.path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+custTok)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s customer: got %d, want 403", ep.method, ep.path, rec.Code)
		}
	}

	cases := []struct {
		name     string
		tok      string
		method   string
		path     string
		body     string
		wantCode int
	}{
		{"put invalid uuid", vendorTok, http.MethodPut, "/api/v1/coupons/not-a-uuid", `{}`, http.StatusBadRequest},
		{"delete invalid uuid", vendorTok, http.MethodDelete, "/api/v1/coupons/not-a-uuid", ``, http.StatusBadRequest},
		{"put malformed json", vendorTok, http.MethodPut, "/api/v1/coupons/" + validID, `{`, http.StatusBadRequest},
		{"percent over 100", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"PERCENT","discountValue":101}`, http.StatusBadRequest},
		{"percent zero", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"PERCENT","discountValue":0}`, http.StatusBadRequest},
		{"flat negative", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":-10}`, http.StatusBadRequest},
		{"unknown discountType", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"BOGO","discountValue":10}`, http.StatusBadRequest},
		{"code over 50 chars", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"` + strings.Repeat("A", 51) + `","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10}`, http.StatusBadRequest},
		{"negative minBookingAmount", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10,"minBookingAmount":-1}`, http.StatusBadRequest},
		{"zero maxDiscount", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"PERCENT","discountValue":10,"maxDiscount":0}`, http.StatusBadRequest},
		{"zero usageLimit", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10,"usageLimit":0}`, http.StatusBadRequest},
		{"invalid facilityId", vendorTok, http.MethodPut, "/api/v1/coupons/" + validID, `{"code":"C1","facilityId":"bad-id","discountType":"FLAT","discountValue":10}`, http.StatusBadRequest},
		{"end_date before start_date", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10,"validFrom":"2027-01-10","validUntil":"2027-01-01"}`, http.StatusBadRequest},
		{"bad banner url scheme", vendorTok, http.MethodPost, "/api/v1/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10,"bannerImage":"javascript:alert(1)"}`, http.StatusBadRequest},
		{"admin coupon rejects facilityId", adminTok, http.MethodPost, "/api/v1/admin/coupons", `{"code":"C1","facilityId":"` + validID + `","discountType":"FLAT","discountValue":10}`, http.StatusBadRequest},
		{"admin coupon rejects bad appliesTo", adminTok, http.MethodPost, "/api/v1/admin/coupons", `{"code":"C1","appliesTo":"VILLA","discountType":"FLAT","discountValue":10}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+tc.tok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}
