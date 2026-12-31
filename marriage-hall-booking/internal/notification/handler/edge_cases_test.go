package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestNotificationHandlerEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	tok, _ := signer.Generate("owner@example.com", "60", domain.RoleHallOwner)

	// Unauthenticated requests must get 401
	for _, ep := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/bookings/e0000000-0000-0000-0000-000000000001/acknowledge"},
		{http.MethodGet, "/api/v1/notifications"},
		{http.MethodGet, "/api/v1/notifications/unread-count"},
		{http.MethodPut, "/api/v1/notifications/e0000000-0000-0000-0000-000000000001/read"},
		{http.MethodPatch, "/api/v1/notifications/e0000000-0000-0000-0000-000000000001/read"},
		{http.MethodPut, "/api/v1/notifications/read-all"},
		{http.MethodPatch, "/api/v1/notifications/read-all"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth: got %d, want 401", ep.method, ep.path, rec.Code)
		}
	}

	badCases := []struct {
		name   string
		method string
		path   string
	}{
		{"ack invalid uuid", http.MethodPost, "/api/v1/bookings/not-a-uuid/acknowledge"},
		{"markRead PUT invalid uuid", http.MethodPut, "/api/v1/notifications/not-a-uuid/read"},
		{"markRead PATCH invalid uuid", http.MethodPatch, "/api/v1/notifications/not-a-uuid/read"},
		{"list invalid before timestamp", http.MethodGet, "/api/v1/notifications?before=not-a-date"},
		{"list invalid before cursor uuid", http.MethodGet, "/api/v1/notifications?before=2026-12-01T00:00:00Z|bad-uuid"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
