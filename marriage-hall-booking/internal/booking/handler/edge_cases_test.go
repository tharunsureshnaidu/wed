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

func TestParseDecisionTypeEdgeCases(t *testing.T) {
	cases := []struct {
		tVal, aVal, sVal string
		wantConfirm      bool
		wantOK           bool
	}{
		{"confirm", "", "", true, true},
		{" CONFIRMED ", "", "", true, true},
		{"", "reject", "", false, true},
		{"", "", "REJECTED", false, true},
		{"maybe", "", "", false, false},
		{"", "", "", false, false},
	}
	for _, tc := range cases {
		gotConfirm, gotOK := parseDecisionType(tc.tVal, tc.aVal, tc.sVal)
		if gotConfirm != tc.wantConfirm || gotOK != tc.wantOK {
			t.Fatalf("parseDecisionType(%q,%q,%q) = (%v,%v), want (%v,%v)",
				tc.tVal, tc.aVal, tc.sVal, gotConfirm, gotOK, tc.wantConfirm, tc.wantOK)
		}
	}
}

func TestOwnerBookingStatusAndFilterEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	ownerTok, _ := signer.Generate("owner@example.com", "30", domain.RoleHallOwner)
	custTok, _ := signer.Generate("cust@example.com", "31", domain.RoleCustomer)
	const id = "b0000000-0000-0000-0000-000000000001"

	// Auth and role enforcement for all decision methods + owner inbox
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/bookings/owner"},
		{http.MethodPost, "/api/v1/bookings/" + id + "/status"},
		{http.MethodPut, "/api/v1/bookings/" + id + "/status"},
		{http.MethodPatch, "/api/v1/bookings/" + id + "/status"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth: got %d, want 401", ep.method, ep.path, rec.Code)
		}

		req := httptest.NewRequest(ep.method, ep.path, strings.NewReader(`{"type":"confirm"}`))
		req.Header.Set("Authorization", "Bearer "+custTok)
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s customer: got %d, want 403", ep.method, ep.path, rec.Code)
		}
	}

	// Bad payloads & invalid status filters
	badCases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"invalid status filter", http.MethodGet, "/api/v1/bookings/owner?status=BOGUS", ""},
		{"invalid status filter with referenceId", http.MethodGet, "/api/v1/bookings/owner?referenceId=BK-123&status=BOGUS", ""},
		{"malformed json on status", http.MethodPost, "/api/v1/bookings/" + id + "/status", `{`},
		{"missing type on status", http.MethodPost, "/api/v1/bookings/" + id + "/status", `{}`},
		{"invalid type on status", http.MethodPatch, "/api/v1/bookings/" + id + "/status", `{"type":"approve"}`},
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
