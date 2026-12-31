package handler

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestFacilityValidationAndAuthEdgeCases(t *testing.T) {
	signer, _ := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	h := New(nil, signer, nil)
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterMedia(mux)

	ownerTok, _ := signer.Generate("owner@example.com", "40", domain.RoleHallOwner)
	custTok, _ := signer.Generate("cust@example.com", "41", domain.RoleCustomer)
	const fid = "c0000000-0000-0000-0000-000000000001"

	// Role/auth gates
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/facilities/my-facilities"},
		{http.MethodPost, "/api/v1/facilities"},
		{http.MethodPost, "/api/v1/facilities/" + fid + "/media"},
		{http.MethodPut, "/api/v1/facilities/" + fid + "/media/reorder"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(ep.method, ep.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauth: got %d, want 401", ep.method, ep.path, rec.Code)
		}
		req := httptest.NewRequest(ep.method, ep.path, nil)
		req.Header.Set("Authorization", "Bearer "+custTok)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s customer: got %d, want 403", ep.method, ep.path, rec.Code)
		}
	}

	cases := []struct {
		name     string
		method   string
		path     string
		body     string
		wantCode int
	}{
		{"my-facilities invalid type", http.MethodGet, "/api/v1/facilities/my-facilities?type=CASTLE", "", http.StatusBadRequest},
		{"get invalid uuid", http.MethodGet, "/api/v1/facilities/not-a-uuid", "", http.StatusBadRequest},
		{"create missing name", http.MethodPost, "/api/v1/facilities", `{"type":"HALL","images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create invalid type", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"VILLA","images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create missing image", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL"}`, http.StatusBadRequest},
		{"create javascript image url", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL","images":["javascript:alert(1)"]}`, http.StatusBadRequest},
		{"create image url over 500", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL","images":["https://example.com/` + strings.Repeat("a", 500) + `"]}`, http.StatusBadRequest},
		{"create starRating 0", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HOTEL","starRating":0,"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create starRating 6", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HOTEL","starRating":6,"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create negative basePricePerDay", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL","basePricePerDay":-1,"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create hourly on hall", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL","hourlyBooking":{"enabled":true,"options":[{"hours":3,"price":1000}]},"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create hourly >3 options", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HOTEL","hourlyBooking":{"enabled":true,"options":[{"hours":2,"price":100},{"hours":3,"price":200},{"hours":4,"price":300},{"hours":6,"price":400}]},"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create hourly duplicate hours", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HOTEL","hourlyBooking":{"enabled":true,"options":[{"hours":3,"price":100},{"hours":3,"price":200}]},"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create hourly invalid hours 25", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HOTEL","hourlyBooking":{"enabled":true,"options":[{"hours":25,"price":100}]},"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create unknown event code", http.MethodPost, "/api/v1/facilities", `{"name":"X","type":"HALL","events":["INVALID_EVENT"],"images":["https://example.com/a.jpg"]}`, http.StatusBadRequest},
		{"create malformed json", http.MethodPost, "/api/v1/facilities", `{`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+ownerTok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}

	// Multipart create with non-image file must be rejected with 400 before DB write.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("data", `{"name":"Grand Hall","type":"HALL"}`)
	part, _ := mw.CreateFormFile("images", "evil.html")
	_, _ = part.Write([]byte("<html><script>alert(1)</script></html>"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/facilities", &buf)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("multipart html upload should return 400 before DB write, got %d: %s", rec.Code, rec.Body.String())
	}
}
