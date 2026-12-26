package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchRoutesRegistered(t *testing.T) {
	h := &Handler{}
	mux := http.NewServeMux()
	h.Register(mux)

	for _, tc := range []struct {
		method, path, wantPattern string
	}{
		{http.MethodGet, "/api/v1/search/autocomplete", "GET /api/v1/search/autocomplete"},
		{http.MethodGet, "/api/v1/search/suggestions", "GET /api/v1/search/suggestions"},
		{http.MethodGet, "/api/v1/search/similar/123e4567-e89b-12d3-a456-426614174000", "GET /api/v1/search/similar/{id}"},
		{http.MethodGet, "/api/v1/venues/123e4567-e89b-12d3-a456-426614174000/similar", "GET /api/v1/venues/{id}/similar"},
		{http.MethodPost, "/api/v1/search/views/123e4567-e89b-12d3-a456-426614174000", "POST /api/v1/search/views/{id}"},
		{http.MethodGet, "/api/v1/search/recent", "GET /api/v1/search/recent"},
		{http.MethodDelete, "/api/v1/search/recent", "DELETE /api/v1/search/recent"},
		{http.MethodDelete, "/api/v1/search/recent/taj%20palace", "DELETE /api/v1/search/recent/{term}"},
		{http.MethodGet, "/api/v1/search/recently-viewed", "GET /api/v1/search/recently-viewed"},
		{http.MethodGet, "/api/v1/search/trending", "GET /api/v1/search/trending"},
		{http.MethodGet, "/api/v1/search/popular-cities", "GET /api/v1/search/popular-cities"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(tc.method, tc.path, nil))
		if pattern != tc.wantPattern {
			t.Errorf("%s %s: pattern = %q, want %q", tc.method, tc.path, pattern, tc.wantPattern)
		}
	}
}
