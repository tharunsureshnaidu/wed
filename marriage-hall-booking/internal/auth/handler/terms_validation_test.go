package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthRejectsExplicitlyDeclinedTerms(t *testing.T) {
	h := &Handler{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.HandleFunc("POST /api/v1/auth/register", h.register)

	cases := []struct {
		name string
		path string
		body map[string]any
	}{
		{
			name: "login rejects acceptTerms=false",
			path: "/api/v1/auth/login",
			body: map[string]any{
				"identifier":  "user@example.com",
				"password":    "Password@123",
				"acceptTerms": false,
			},
		},
		{
			name: "register rejects acceptTerms=false",
			path: "/api/v1/auth/register",
			body: map[string]any{
				"fullName":    "Test User",
				"email":       "user@example.com",
				"phoneNumber": "9876543210",
				"password":    "Password@123",
				"acceptTerms": false,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
			}
			var resp apiResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("invalid json response: %v; body = %s", err, w.Body.String())
			}
			if !strings.Contains(resp.Message, "Terms & Conditions") {
				t.Fatalf("expected terms validation message, got %q", resp.Message)
			}
		})
	}
}
