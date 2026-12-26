package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

const testAdminSecret = "Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3"

func TestAdminSuperAdminSelfBlockAndValidationGuards(t *testing.T) {
	signer, err := jwt.NewSigner(testAdminSecret, time.Hour)
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterFacilityAdmin(mux)

	superTok, _ := signer.Generate("super@example.com", "42", domain.RoleSuperAdmin)

	t.Run("blockUser rejects self-block for acting admin", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"userId": 42,
			"action": "BLOCK",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/block", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+superTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on self-block, got %d (%s)", rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), "SELF_BLOCK_FORBIDDEN") {
			t.Fatalf("expected SELF_BLOCK_FORBIDDEN code, got %s", rr.Body.String())
		}
	})

	t.Run("patchFacility validates website URL, coordinates, length, and negative capacity", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"website":     "javascript:alert(1)",
			"lat":         99.5,
			"capacityPax": -5,
		})
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/facilities/550e8400-e29b-41d4-a716-446655440000", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+superTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on invalid patchFacility fields, got %d (%s)", rr.Code, rr.Body.String())
		}
	})

	t.Run("listFacilities rejects invalid type query param", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/facilities?type=CASTLE", nil)
		req.Header.Set("Authorization", "Bearer "+superTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid facility type filter, got %d", rr.Code)
		}
	})

	t.Run("approveFacility rejects malformed JSON body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/facilities/550e8400-e29b-41d4-a716-446655440000/approve", bytes.NewBufferString("{bad"))
		req.Header.Set("Authorization", "Bearer "+superTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for malformed JSON body, got %d", rr.Code)
		}
	})
}
