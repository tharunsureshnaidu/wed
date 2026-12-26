package handler

import (
	"bytes"
	"context"
	"mime/multipart"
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
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/storage"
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
		{"GET", "/api/v1/facilities/my-facilities", "GET /api/v1/facilities/my-facilities"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/facilities/{id}"},
		{"PUT", "/api/v1/halls/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/halls/{id}"},
		{"DELETE", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000", "DELETE /api/v1/facilities/{id}"},
		{"GET", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/events", "GET /api/v1/facilities/{id}/events"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images/123e4567-e89b-12d3-a456-426614174001/cover", "PUT /api/v1/facilities/{id}/images/{childId}/cover"},
		{"POST", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media", "POST /api/v1/facilities/{id}/media"},
		{"PUT", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media/reorder", "PUT /api/v1/facilities/{id}/media/reorder"},
		{"DELETE", "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media/123e4567-e89b-12d3-a456-426614174001", "DELETE /api/v1/facilities/{id}/media/{childId}"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		_, got := mux.Handler(req)
		if got != tc.wantPattern {
			t.Errorf("%s %s: mux pattern = %q, want %q", tc.method, tc.path, got, tc.wantPattern)
		}
	}

	for _, removed := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/hotels/my-hotels"},
		{http.MethodGet, "/api/v1/halls/my-halls"},
		{http.MethodDelete, "/api/v1/halls/123e4567-e89b-12d3-a456-426614174000"},
		{http.MethodDelete, "/api/v1/hotels/123e4567-e89b-12d3-a456-426614174000"},
		{http.MethodPost, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images"},
		{http.MethodPost, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos"},
		{http.MethodPut, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images/reorder"},
		{http.MethodPut, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos/reorder"},
		{http.MethodDelete, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/images/123e4567-e89b-12d3-a456-426614174001"},
		{http.MethodDelete, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/videos/123e4567-e89b-12d3-a456-426614174001"},
	} {
		req := httptest.NewRequest(removed.method, removed.path, nil)
		_, got := mux.Handler(req)
		if got != "" {
			t.Errorf("%s %s should be unregistered, got pattern %q", removed.method, removed.path, got)
		}
	}
}

func TestMyFacilitiesAuthAndTypeValidation(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	// 1. Unauthenticated -> 401
	recUnauth := httptest.NewRecorder()
	mux.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/v1/facilities/my-facilities", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated got %d, want 401", recUnauth.Code)
	}

	// 2. Customer role -> 403
	custTok, _ := signer.Generate("cust@example.com", "5", "ROLE_CUSTOMER")
	reqCust := httptest.NewRequest(http.MethodGet, "/api/v1/facilities/my-facilities", nil)
	reqCust.Header.Set("Authorization", "Bearer "+custTok)
	recCust := httptest.NewRecorder()
	mux.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusForbidden {
		t.Fatalf("customer got %d, want 403", recCust.Code)
	}

	// 3. Owner with invalid ?type= -> 400
	ownerTok, _ := signer.Generate("owner@example.com", "10", "ROLE_HALL_OWNER")
	reqBadType := httptest.NewRequest(http.MethodGet, "/api/v1/facilities/my-facilities?type=RESORT", nil)
	reqBadType.Header.Set("Authorization", "Bearer "+ownerTok)
	recBadType := httptest.NewRecorder()
	mux.ServeHTTP(recBadType, reqBadType)
	if recBadType.Code != http.StatusBadRequest {
		t.Fatalf("invalid type got %d (%s), want 400", recBadType.Code, recBadType.Body.String())
	}
}

func makeMultipartFileHeader(t *testing.T, field, filename string, data []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	pw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	return req.MultipartForm.File[field][0]
}

func TestAddMediaAuthAndDetectKind(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.RegisterMedia(mux)

	// 1. Unauthenticated -> 401
	recUnauth := httptest.NewRecorder()
	mux.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodPost, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated got %d, want 401", recUnauth.Code)
	}

	// 2. Customer role -> 403
	custTok, _ := signer.Generate("cust@example.com", "5", "ROLE_CUSTOMER")
	reqCust := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media", nil)
	reqCust.Header.Set("Authorization", "Bearer "+custTok)
	recCust := httptest.NewRecorder()
	mux.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusForbidden {
		t.Fatalf("customer got %d, want 403", recCust.Code)
	}

	// 3. Invalid facility UUID -> 400
	ownerTok, _ := signer.Generate("owner@example.com", "10", "ROLE_HALL_OWNER")
	reqBadID := httptest.NewRequest(http.MethodPost, "/api/v1/facilities/not-a-uuid/media", nil)
	reqBadID.Header.Set("Authorization", "Bearer "+ownerTok)
	recBadID := httptest.NewRecorder()
	mux.ServeHTTP(recBadID, reqBadID)
	if recBadID.Code != http.StatusBadRequest {
		t.Fatalf("invalid id got %d, want 400", recBadID.Code)
	}

	// 4. Sniffing detects image, video, and rejects unsupported types
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	if kind, err := detectMediaKind(makeMultipartFileHeader(t, "media", "photo.bin", pngHeader)); err != nil || kind != storage.Image {
		t.Fatalf("png sniff got kind=%v err=%v, want Image/nil", kind, err)
	}

	mp4Header := []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}
	if kind, err := detectMediaKind(makeMultipartFileHeader(t, "media", "clip.bin", mp4Header)); err != nil || kind != storage.Video {
		t.Fatalf("mp4 sniff got kind=%v err=%v, want Video/nil", kind, err)
	}

	htmlPayload := []byte("<html><script>alert(1)</script></html>")
	if _, err := detectMediaKind(makeMultipartFileHeader(t, "media", "fake.jpg", htmlPayload)); err == nil {
		t.Fatal("expected html disguised as jpg to be rejected")
	}
}

func TestReorderMediaAuth(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.RegisterMedia(mux)

	// 1. Unauthenticated -> 401
	recUnauth := httptest.NewRecorder()
	mux.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodPut, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media/reorder", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated got %d, want 401", recUnauth.Code)
	}

	// 2. Customer role -> 403
	custTok, _ := signer.Generate("cust@example.com", "5", "ROLE_CUSTOMER")
	reqCust := httptest.NewRequest(http.MethodPut, "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media/reorder", nil)
	reqCust.Header.Set("Authorization", "Bearer "+custTok)
	recCust := httptest.NewRecorder()
	mux.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusForbidden {
		t.Fatalf("customer got %d, want 403", recCust.Code)
	}

	// 3. Invalid facility UUID -> 400
	ownerTok, _ := signer.Generate("owner@example.com", "10", "ROLE_HALL_OWNER")
	reqBadID := httptest.NewRequest(http.MethodPut, "/api/v1/facilities/not-a-uuid/media/reorder", nil)
	reqBadID.Header.Set("Authorization", "Bearer "+ownerTok)
	recBadID := httptest.NewRecorder()
	mux.ServeHTTP(recBadID, reqBadID)
	if recBadID.Code != http.StatusBadRequest {
		t.Fatalf("invalid id got %d, want 400", recBadID.Code)
	}
}

func TestDeleteMediaAuth(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.RegisterMedia(mux)

	target := "/api/v1/facilities/123e4567-e89b-12d3-a456-426614174000/media/123e4567-e89b-12d3-a456-426614174001"

	// 1. Unauthenticated -> 401
	recUnauth := httptest.NewRecorder()
	mux.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodDelete, target, nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated got %d, want 401", recUnauth.Code)
	}

	// 2. Customer role -> 403
	custTok, _ := signer.Generate("cust@example.com", "5", "ROLE_CUSTOMER")
	reqCust := httptest.NewRequest(http.MethodDelete, target, nil)
	reqCust.Header.Set("Authorization", "Bearer "+custTok)
	recCust := httptest.NewRecorder()
	mux.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusForbidden {
		t.Fatalf("customer got %d, want 403", recCust.Code)
	}

	// 3. Invalid facility UUID -> 400
	ownerTok, _ := signer.Generate("owner@example.com", "10", "ROLE_HALL_OWNER")
	reqBadID := httptest.NewRequest(http.MethodDelete, "/api/v1/facilities/not-a-uuid/media/123e4567-e89b-12d3-a456-426614174001", nil)
	reqBadID.Header.Set("Authorization", "Bearer "+ownerTok)
	recBadID := httptest.NewRecorder()
	mux.ServeHTTP(recBadID, reqBadID)
	if recBadID.Code != http.StatusBadRequest {
		t.Fatalf("invalid id got %d, want 400", recBadID.Code)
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
