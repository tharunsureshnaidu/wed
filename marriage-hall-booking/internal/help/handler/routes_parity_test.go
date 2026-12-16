package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/help/dto"
	helphandler "github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/help/handler"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestHelpUserListMessagesScopedToCaller(t *testing.T) {
	signer, _ := jwt.NewSigner(testSecret, 3600*1e9)
	var capturedFilter dto.HelpMessageFilter
	svc := &mockService{
		listFunc: func(ctx context.Context, filter dto.HelpMessageFilter) (*httpx.Paged, error) {
			capturedFilter = filter
			paged := httpx.NewPaged([]dto.HelpMessageResponse{}, filter.Page, filter.Limit, 0)
			return &paged, nil
		},
	}
	h := helphandler.NewWithService(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	// Unauthenticated -> 401
	recAnon := httptest.NewRecorder()
	mux.ServeHTTP(recAnon, httptest.NewRequest(http.MethodGet, "/api/v1/help/messages", nil))
	if recAnon.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous GET /api/v1/help/messages, got %d", recAnon.Code)
	}

	// Customer 42 trying to pass ?user_id=999 must still be scoped to 42
	tok, _ := signer.Generate("user42@example.com", "42", "ROLE_CUSTOMER")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/help/messages?user_id=999&page=0&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated GET /api/v1/help/messages, got %d (%s)", rec.Code, rec.Body.String())
	}
	if capturedFilter.UserID == nil || *capturedFilter.UserID != 42 {
		t.Fatalf("expected filter.UserID=42 (ignoring spoofed query param), got %v", capturedFilter.UserID)
	}
}
