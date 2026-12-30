package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoveRecentSearchHandler(t *testing.T) {
	h := &Handler{}
	mux := http.NewServeMux()
	h.Register(mux)

	t.Run("rejects whitespace-only term", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/search/recent/%20%20", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	t.Run("succeeds with 200 for valid term when Redis is not wired", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/search/recent/Taj%20Palace", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
		}
		var body struct {
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if !body.Success {
			t.Fatalf("expected success=true, got false")
		}
	})
}

func TestSearchVenuesMinRatingValidation(t *testing.T) {
	h := &Handler{}

	for _, tc := range []struct {
		name  string
		query string
	}{
		{"negative minRating", "/api/v1/search/venues?minRating=-1"},
		{"non-numeric minRating", "/api/v1/search/venues?minRating=high"},
		{"above 5 minRating", "/api/v1/search/venues?minRating=5.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.query, nil)
			rec := httptest.NewRecorder()
			h.searchVenues(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d, want %d (body: %s)", tc.name, rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

func TestSearchVenuesHotelPolicyBooleanValidation(t *testing.T) {
	h := &Handler{}

	for _, tc := range []struct {
		name  string
		query string
	}{
		{"invalid coupleFriendly", "/api/v1/search/venues?coupleFriendly=maybe"},
		{"invalid localIdAccepted", "/api/v1/search/venues?localIdAccepted=yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.query, nil)
			rec := httptest.NewRecorder()
			h.searchVenues(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d, want %d (body: %s)", tc.name, rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}

	// Verify helper parsing for valid values
	for _, tc := range []struct {
		raw     string
		want    bool
		wantBad bool
	}{
		{"", false, false},
		{"false", false, false},
		{"0", false, false},
		{"true", true, false},
		{"TRUE", true, false},
		{"1", true, false},
		{"maybe", false, true},
	} {
		got, bad := parseBoolFilter(tc.raw)
		if got != tc.want || bad != tc.wantBad {
			t.Errorf("parseBoolFilter(%q) = (%v, %v), want (%v, %v)", tc.raw, got, bad, tc.want, tc.wantBad)
		}
	}
}
