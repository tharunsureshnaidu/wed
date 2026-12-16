package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/migrations"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestFacilityUnwiredRoutesNowRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterInventory(mux)
	h.RegisterMedia(mux)
	h.RegisterCancellation(mux)

	cases := []struct {
		method, path, wantPattern string
	}{
		{"GET", "/api/v1/hotels/my-hotels", "GET /api/v1/hotels/my-hotels"},
		{"GET", "/api/v1/halls/my-halls", "GET /api/v1/halls/my-halls"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/facilities/{id}"},
		{"PUT", "/api/v1/halls/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/halls/{id}"},
		{"DELETE", "/api/v1/hotels/123e4567-e89b-12d3-a456-426614174000", "DELETE /api/v1/hotels/{id}"},
		{"GET", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/events", "GET /api/v1/facilities/{id}/events"},
		{"GET", "/api/v1/halls/123e4567-e89b-12d3-a456-426614174000/addons", "GET /api/v1/halls/{id}/addons"},
		{"GET", "/api/v1/halls/123e4567-e89b-12d3-a456-426614174000/advance-rules", "GET /api/v1/halls/{id}/advance-rules"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images/123e4567-e89b-12d3-a456-426614174001/cover", "PUT /api/v1/facilities/{id}/images/{childId}/cover"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images/reorder", "PUT /api/v1/facilities/{id}/images/reorder"},
		{"POST", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos", "POST /api/v1/facilities/{id}/videos"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos/reorder", "PUT /api/v1/facilities/{id}/videos/reorder"},
		{"DELETE", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos/123e4567-e89b-12d3-a456-426614174001", "DELETE /api/v1/facilities/{id}/videos/{childId}"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		_, got := mux.Handler(req)
		if got != tc.wantPattern {
			t.Errorf("%s %s: mux pattern = %q, want %q", tc.method, tc.path, got, tc.wantPattern)
		}
	}
}

func TestUnblockEndpointRejectsNonAdminRoles(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.RegisterMedia(mux)

	ownerTok, _ := signer.Generate("owner@example.com", "10", "ROLE_HALL_OWNER")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/unblock", nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("owner calling /unblock got status %d, want 403", rec.Code)
	}
}

func TestBlockEndpointOwnerCannotUnblockDB(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run")
	}
	ctx := context.Background()
	pool, err := database.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}

	var ownerID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE is_deleted = FALSE LIMIT 1`).Scan(&ownerID); err != nil {
		t.Skip("no user in test db")
	}
	var facilityID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO facilities (owner_id, name, type, status) VALUES ($1, 'Block Guard Hall', 'MARRIAGE_HALL', 'BLOCKED') RETURNING id`,
		ownerID).Scan(&facilityID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM facilities WHERE id = $1`, facilityID)
	})

	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := New(repository.New(pool), signer, nil)
	mux := http.NewServeMux()
	h.RegisterMedia(mux)

	ownerTok, _ := signer.Generate("owner@example.com", strconv.FormatInt(ownerID, 10), "ROLE_HALL_OWNER")
	superTok, _ := signer.Generate("super@example.com", "999999", "ROLE_SUPER_ADMIN")

	// 1. Owner sending action=UNBLOCK must be 403.
	reqUnblock := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/"+facilityID+"/block", bytes.NewReader([]byte(`{"action":"UNBLOCK"}`)))
	reqUnblock.Header.Set("Authorization", "Bearer "+ownerTok)
	recUnblock := httptest.NewRecorder()
	mux.ServeHTTP(recUnblock, reqUnblock)
	if recUnblock.Code != http.StatusForbidden {
		t.Fatalf("owner action=UNBLOCK got %d, want 403", recUnblock.Code)
	}

	// 2. Owner sending empty body on BLOCKED venue must stay BLOCKED (409 conflict, not toggle to APPROVED).
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/"+facilityID+"/block", nil)
	reqEmpty.Header.Set("Authorization", "Bearer "+ownerTok)
	recEmpty := httptest.NewRecorder()
	mux.ServeHTTP(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusConflict {
		t.Fatalf("owner empty block on BLOCKED venue got %d, want 409", recEmpty.Code)
	}

	// 3. ROLE_SUPER_ADMIN sending action=UNBLOCK succeeds -> APPROVED.
	reqSuper := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/"+facilityID+"/block", bytes.NewReader([]byte(`{"action":"UNBLOCK"}`)))
	reqSuper.Header.Set("Authorization", "Bearer "+superTok)
	recSuper := httptest.NewRecorder()
	mux.ServeHTTP(recSuper, reqSuper)
	if recSuper.Code != http.StatusOK {
		t.Fatalf("super-admin UNBLOCK got %d (%s), want 200", recSuper.Code, recSuper.Body.String())
	}
}
