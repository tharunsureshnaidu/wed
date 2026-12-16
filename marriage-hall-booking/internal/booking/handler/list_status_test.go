package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListBookingsRejectsInvalidStatusFilter(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/bookings?status=INVALID_TAB", nil)
	rec := httptest.NewRecorder()

	h.list(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}
