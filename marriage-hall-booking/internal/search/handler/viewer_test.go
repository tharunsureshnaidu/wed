package handler

import (
	"encoding/base64"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

// Anonymous callers must not share one search-history bucket.
//
// They used to: viewer() returned the literal "anonymous" for everyone without
// a token, so one logged-out visitor's recent searches were served to the next
// person who opened the app. Confirmed live before the fix - a search for
// "divorce party venue" came back in a different caller's history.
func TestAnonymousViewersAreNotPooled(t *testing.T) {
	h := &Handler{}

	req := func(ip, ua string) string {
		r := httptest.NewRequest("GET", "/api/v1/search/recent", nil)
		r.RemoteAddr = ip + ":54321"
		r.Header.Set("User-Agent", ua)
		return h.viewer(r)
	}

	a := req("203.0.113.10", "Mozilla/5.0 BrowserA")
	b := req("203.0.113.11", "Mozilla/5.0 BrowserB")

	if a == b {
		t.Fatalf("two different anonymous callers share the key %q - history leaks between them", a)
	}
	if a == "anonymous" || b == "anonymous" {
		t.Error(`viewer() returned the shared "anonymous" key`)
	}
	// Stable for the same caller, or the list would reset on every request.
	if again := req("203.0.113.10", "Mozilla/5.0 BrowserA"); again != a {
		t.Errorf("same caller got two keys: %q then %q", a, again)
	}
	// The key is a hash, not the raw address - it is stored in Redis and
	// should not carry a readable IP around.
	if a == "203.0.113.10" || len(a) < 8 {
		t.Errorf("anonymous key %q looks like raw caller data", a)
	}
}

func TestViewerRequiresBearerAndParseAmenities(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	signer, err := jwt.NewSigner(secret, time.Hour)
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	tok, err := signer.Generate("u@example.com", "42", "ROLE_USER")
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	h := New(nil, nil, signer)

	rBearer := httptest.NewRequest("GET", "/api/v1/search/recent", nil)
	rBearer.Header.Set("Authorization", "Bearer "+tok)
	if got := h.viewer(rBearer); got != "42" {
		t.Fatalf("expected user id 42 for valid Bearer token, got %q", got)
	}

	rNonBearer := httptest.NewRequest("GET", "/api/v1/search/recent", nil)
	rNonBearer.RemoteAddr = "198.51.100.2:1234"
	rNonBearer.Header.Set("Authorization", "Token "+tok)
	if got := h.viewer(rNonBearer); got == "42" {
		t.Fatalf("expected non-Bearer scheme to be ignored, got %q", got)
	}

	gotAmenities := parseAmenitiesParam([]string{"PARKING, WIFI", "AC", "parking", " , "})
	wantAmenities := []string{"PARKING", "WIFI", "AC"}
	if !reflect.DeepEqual(gotAmenities, wantAmenities) {
		t.Fatalf("parseAmenitiesParam got %#v, want %#v", gotAmenities, wantAmenities)
	}

	if clamped := clampRunes("こんにちは", 3); clamped != "こんに" {
		t.Fatalf("clampRunes got %q, want %q", clamped, "こんに")
	}
}
