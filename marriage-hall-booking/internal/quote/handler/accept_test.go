package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestExpiredIsInclusiveInIST(t *testing.T) {
	d := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC) // as pgx scans a DATE
	// 23:00 IST on the 10th: still valid.
	if expired(&d, time.Date(2026, 10, 10, 17, 30, 0, 0, time.UTC)) {
		t.Fatal("offer valid until the 10th expired on the 10th")
	}
	// 00:30 IST on the 11th (still the 10th in UTC): expired.
	if !expired(&d, time.Date(2026, 10, 10, 19, 0, 0, 0, time.UTC)) {
		t.Fatal("offer valid until the 10th still open on the 11th IST")
	}
	if expired(nil, time.Now()) {
		t.Fatal("no valid_until means no expiry")
	}
}

func TestQuoteRoutes(t *testing.T) {
	signer, err := jwt.NewSigner("K3p9vL7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(nil, signer, nil).Register(mux)

	const id = "11111111-1111-1111-1111-111111111111"

	removed := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/quotes/owner"},
		{http.MethodGet, "/api/v1/quotes/owner/stats"},
		{http.MethodGet, "/api/v1/quotes/" + id},
		{http.MethodPost, "/api/v1/quotes/" + id + "/reply"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/accept"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/reject"},
		{http.MethodGet, "/api/v1/quotes/" + id + "/messages"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/messages"},
		{http.MethodGet, "/api/v1/quotes/" + id + "/attachments"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/attachments"},
	}
	for _, tc := range removed {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusOK {
			t.Fatalf("%s %s should be removed, got status %d", tc.method, tc.path, rec.Code)
		}
	}

	kept := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/quotes/request"},
		{http.MethodGet, "/api/v1/quotes/my-requests"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/counter"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/cancel"},
		{http.MethodPost, "/api/v1/quotes/" + id + "/convert-to-booking"},
	}
	for _, tc := range kept {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s should remain registered behind auth (want 401 without token), got %d", tc.method, tc.path, rec.Code)
		}
	}
}
