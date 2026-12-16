package handler

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/feedback/dto"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestFeedbackAdminRoutesRegistered(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path, wantPattern string
	}{
		{http.MethodGet, "/api/admin/feedback/summary", "GET /api/admin/feedback/summary"},
		{http.MethodGet, "/api/v1/admin/feedback/summary", "GET /api/v1/admin/feedback/summary"},
		{http.MethodGet, "/api/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "GET /api/admin/feedback/{id}"},
		{http.MethodPut, "/api/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "PUT /api/admin/feedback/{id}"},
		{http.MethodGet, "/api/v1/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "GET /api/v1/admin/feedback/{id}"},
		{http.MethodPut, "/api/v1/admin/feedback/123e4567-e89b-12d3-a456-426614174000", "PUT /api/v1/admin/feedback/{id}"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != tc.wantPattern {
			t.Errorf("%s %s: pattern = %q, want %q", tc.method, tc.path, pattern, tc.wantPattern)
		}
	}
}

type noopFeedbackSvc struct{}

func (noopFeedbackSvc) ValidateSubmit(context.Context, int64, dto.CreateFeedbackRequest) error {
	return nil
}
func (noopFeedbackSvc) Submit(context.Context, int64, dto.CreateFeedbackRequest, *string) (*dto.FeedbackResponse, error) {
	return &dto.FeedbackResponse{ID: "id-1"}, nil
}
func (noopFeedbackSvc) GetByID(context.Context, string) (*dto.FeedbackResponse, error) {
	return nil, nil
}
func (noopFeedbackSvc) ListAll(context.Context, dto.FeedbackFilter) (*httpx.Paged, error) {
	return nil, nil
}
func (noopFeedbackSvc) ListMine(context.Context, int64, int, int) (*httpx.Paged, error) {
	return nil, nil
}
func (noopFeedbackSvc) UpdateStatus(context.Context, string, int64, dto.UpdateFeedbackRequest) (*dto.FeedbackResponse, error) {
	return nil, nil
}
func (noopFeedbackSvc) GetSummary(context.Context) (*dto.AdminFeedbackSummaryResponse, error) {
	return nil, nil
}
func (noopFeedbackSvc) SetOnSubmitted(func(context.Context, string, string, *int)) {}

func TestFeedbackAttachmentFailsLoudlyWithoutStorageAndBadRating(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	h := NewWithService(noopFeedbackSvc{}, signer, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	tok, _ := signer.Generate("u@example.com", "10", domain.RoleCustomer)

	// 1. Non-numeric rating in multipart must return 400
	var b1 bytes.Buffer
	w1 := multipart.NewWriter(&b1)
	_ = w1.WriteField("rating", "five")
	_ = w1.WriteField("message", "Nice")
	_ = w1.Close()
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/feedback", &b1)
	r1.Header.Set("Authorization", "Bearer "+tok)
	r1.Header.Set("Content-Type", w1.FormDataContentType())
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, r1)
	if rr1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-numeric multipart rating, got %d", rr1.Code)
	}

	// 2. Uploading an attachment when h.store == nil must return 503 instead of silently dropping it
	var b2 bytes.Buffer
	w2 := multipart.NewWriter(&b2)
	_ = w2.WriteField("message", "Bug screenshot")
	fw, _ := w2.CreateFormFile("attachment", "shot.png")
	_, _ = fw.Write([]byte("fake-bytes"))
	_ = w2.Close()
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/feedback", &b2)
	r2.Header.Set("Authorization", "Bearer "+tok)
	r2.Header.Set("Content-Type", w2.FormDataContentType())
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, r2)
	if rr2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when attachment supplied without store, got %d", rr2.Code)
	}
}
