package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestPublicSupportRouteRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/support", nil)
	_, pattern := mux.Handler(getReq)
	if pattern != "GET /api/v1/support" {
		t.Fatalf("mux pattern for GET /api/v1/support = %q, want %q", pattern, "GET /api/v1/support")
	}

	// Clearing both email and phone together must fail validation symmetrically
	// regardless of whether email is cleared first or phone is cleared first.
	msg := h.checkEmailPhoneNotBothBlank(getReq, map[string]string{
		"support.email": "",
		"support.phone": "   ",
	})
	if msg == "" {
		t.Fatal("expected error when both support email and phone are cleared")
	}
	if okMsg := h.checkEmailPhoneNotBothBlank(getReq, map[string]string{
		"support.phone": "",
		"support.email": "help@venu.in",
	}); okMsg != "" {
		t.Fatalf("expected clearing phone while keeping email to pass, got %q", okMsg)
	}
}
