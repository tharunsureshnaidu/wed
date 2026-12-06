package handler

import (
	"net/http"
	"net/http/httptest"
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
}
