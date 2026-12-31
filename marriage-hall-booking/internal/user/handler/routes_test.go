package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestGetMeRouteRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	// Without auth it must be 401 (not 404 or 405 Method Not Allowed).
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/users/me without token status = %d, want 401", rec.Code)
	}
}

func TestUserAvatarRoutesAndURLValidation(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/v1/users/me/avatar"},
		{http.MethodDelete, "/api/v1/users/me/avatar"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token status = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	tok, _ := signer.Generate("u@example.com", "1", "ROLE_CUSTOMER")

	// Missing store on uploadAvatar -> 503
	reqNoStore := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/avatar", nil)
	reqNoStore.Header.Set("Authorization", "Bearer "+tok)
	recNoStore := httptest.NewRecorder()
	mux.ServeHTTP(recNoStore, reqNoStore)
	if recNoStore.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /users/me/avatar without store = %d, want 503", recNoStore.Code)
	}

	// Reject javascript: avatarUrl in PUT /api/v1/users/me
	reqBadURL := httptest.NewRequest(http.MethodPut, "/api/v1/users/me", bytes.NewReader([]byte(`{"firstName":"Test","avatarUrl":"javascript:alert(1)"}`)))
	reqBadURL.Header.Set("Authorization", "Bearer "+tok)
	recBadURL := httptest.NewRecorder()
	mux.ServeHTTP(recBadURL, reqBadURL)
	if recBadURL.Code != http.StatusBadRequest {
		t.Fatalf("PUT /users/me with javascript: avatarUrl = %d, want 400", recBadURL.Code)
	}
}
