package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestNotificationPatchAndPutAliasesRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path, wantPattern string
	}{
		{http.MethodPut, "/api/v1/notifications/read-all", "PUT /api/v1/notifications/read-all"},
		{http.MethodPatch, "/api/v1/notifications/read-all", "PATCH /api/v1/notifications/read-all"},
		{http.MethodPut, "/api/v1/notifications/123e4567-e89b-12d3-a456-426614174000/read", "PUT /api/v1/notifications/{id}/read"},
		{http.MethodPatch, "/api/v1/notifications/123e4567-e89b-12d3-a456-426614174000/read", "PATCH /api/v1/notifications/{id}/read"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != tc.wantPattern {
			t.Errorf("%s %s: pattern = %q, want %q", tc.method, tc.path, pattern, tc.wantPattern)
		}
	}

	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/v1/devices"},
		{http.MethodPost, "/api/v1/devices"},
		{http.MethodDelete, "/api/v1/devices/sample-token"},
		{http.MethodGet, "/api/v1/notifications/preferences"},
		{http.MethodPut, "/api/v1/notifications/preferences"},
		{http.MethodPatch, "/api/v1/notifications/preferences"},
		{http.MethodGet, "/api/v1/notifications/123e4567-e89b-12d3-a456-426614174000/deliveries"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != "" {
			t.Errorf("%s %s: expected removed route to not match, got pattern %q", tc.method, tc.path, pattern)
		}
	}
}

func TestAckAndDeclineGetDoesNotMutateAndCompositeCursor(t *testing.T) {
	h := &Handler{}
	mux := http.NewServeMux()
	h.Register(mux)

	// Safe with nil svc: GET must only render the confirmation form, never hit DB/service.
	for _, path := range []string{"/ack/sample-token-123", "/decline/sample-token-123"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d", path, rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, `method="POST"`) || !strings.Contains(body, path) {
			t.Fatalf("GET %s expected confirmation POST form, got %s", path, body)
		}
	}

	ts, id, errMsg := parseBeforeCursor("2026-12-15T10:00:00Z|d7f7c967-4ccb-4374-8c05-b027a7312427")
	if errMsg != "" || ts == nil || id == nil || *id != "d7f7c967-4ccb-4374-8c05-b027a7312427" {
		t.Fatalf("unexpected composite cursor parse: ts=%v id=%v err=%q", ts, id, errMsg)
	}
	if _, _, msg := parseBeforeCursor("2026-12-15T10:00:00Z|bad-uuid"); msg == "" {
		t.Fatal("expected invalid UUID suffix in composite cursor to fail")
	}
}
