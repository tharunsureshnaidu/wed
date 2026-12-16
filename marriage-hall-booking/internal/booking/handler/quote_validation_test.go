package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestQuoteRatesMatchBookingCheckoutZeroMarkup(t *testing.T) {
	if serviceFeeRate != 0 || gstRate != 0 {
		t.Fatalf("quote rates must match CreateVenueBooking (0 fee, 0 tax), got fee=%v gst=%v", serviceFeeRate, gstRate)
	}
}

func TestVenueAndHotelBookingValidationEdgeCases(t *testing.T) {
	signer, err := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{signer: signer}
	mux := http.NewServeMux()
	h.Register(mux)
	custTok, _ := signer.Generate("cust@example.com", "10", domain.RoleCustomer)

	cases := []struct {
		name    string
		path    string
		payload map[string]any
	}{
		{
			name: "invalid package UUID",
			path: "/api/v1/bookings/venues",
			payload: map[string]any{
				"venueId":    "11111111-1111-1111-1111-111111111111",
				"startDate":  "2027-06-10",
				"packageIds": []string{"not-a-uuid"},
			},
		},
		{
			name: "duplicate package UUID",
			path: "/api/v1/bookings/venues",
			payload: map[string]any{
				"venueId":    "11111111-1111-1111-1111-111111111111",
				"startDate":  "2027-06-10",
				"packageIds": []string{"22222222-2222-2222-2222-222222222222", "22222222-2222-2222-2222-222222222222"},
			},
		},
		{
			name: "guestName exceeding 100 chars",
			path: "/api/v1/bookings/venues",
			payload: map[string]any{
				"venueId":   "11111111-1111-1111-1111-111111111111",
				"startDate": "2027-06-10",
				"guestName": strings.Repeat("A", 101),
			},
		},
		{
			name: "invalid roomTypeId UUID",
			path: "/api/v1/bookings/hotels",
			payload: map[string]any{
				"hotelId":  "11111111-1111-1111-1111-111111111111",
				"checkIn":  "2027-06-10",
				"checkOut": "2027-06-11",
				"rooms":    []map[string]any{{"roomTypeId": "bad-room", "quantity": 1}},
			},
		},
		{
			name: "duplicate roomTypeId",
			path: "/api/v1/bookings/hotels",
			payload: map[string]any{
				"hotelId":  "11111111-1111-1111-1111-111111111111",
				"checkIn":  "2027-06-10",
				"checkOut": "2027-06-11",
				"rooms": []map[string]any{
					{"roomTypeId": "33333333-3333-3333-3333-333333333333", "quantity": 1},
					{"roomTypeId": "33333333-3333-3333-3333-333333333333", "quantity": 2},
				},
			},
		},
		{
			name: "quote rejects invalid package UUID",
			path: "/api/v1/bookings/quote",
			payload: map[string]any{
				"venueId":    "11111111-1111-1111-1111-111111111111",
				"startDate":  "2027-06-10",
				"packageIds": []string{"not-uuid"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.payload)
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+custTok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestDecodeOptionalJSONHandlesChunkedBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bookings/id/reject", io.NopCloser(strings.NewReader(`{"reason":"Conflict"}`)))
	req.ContentLength = -1 // simulate chunked transfer encoding
	rec := httptest.NewRecorder()
	var d decideReq
	if !decodeOptionalJSON(rec, req, &d) {
		t.Fatal("expected decodeOptionalJSON to decode chunked body")
	}
	if d.Reason != "Conflict" {
		t.Fatalf("got reason %q, want Conflict", d.Reason)
	}
}
