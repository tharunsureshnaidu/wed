package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveShareURL(t *testing.T) {
	h := &Handler{ShareBaseURL: "https://apnavenues.com/"}
	req := httptest.NewRequest(http.MethodGet, "http://internal:8080/api/v1/venues/abc", nil)

	if got := h.resolveShareURL(req, "11111111-1111-1111-1111-111111111111"); got != "https://apnavenues.com/venues/11111111-1111-1111-1111-111111111111" {
		t.Fatalf("configured ShareBaseURL: got %q", got)
	}

	// Falls back to request host + X-Forwarded-Proto when ShareBaseURL is unset.
	h2 := &Handler{}
	req2 := httptest.NewRequest(http.MethodGet, "http://40.192.97.181:8080/api/v1/venues/abc", nil)
	req2.Header.Set("X-Forwarded-Proto", "https")
	if got := h2.resolveShareURL(req2, "11111111-1111-1111-1111-111111111111"); got != "https://40.192.97.181:8080/venues/11111111-1111-1111-1111-111111111111" {
		t.Fatalf("derived X-Forwarded-Proto URL: got %q", got)
	}

	// Rejects non-http(s) configured scheme.
	h3 := &Handler{ShareBaseURL: "javascript://evil"}
	if got := h3.resolveShareURL(req2, "11111111-1111-1111-1111-111111111111"); !strings.HasPrefix(got, "https://40.192.97.181:8080/venues/") {
		t.Fatalf("invalid ShareBaseURL should be ignored, got %q", got)
	}
}

func TestVenueSharePageValidationAndAssetLinks(t *testing.T) {
	h := &Handler{}
	mux := http.NewServeMux()
	h.RegisterShare(mux)

	// Invalid UUID -> 400
	req := httptest.NewRequest(http.MethodGet, "/venues/not-a-uuid", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid uuid status = %d, want 400", w.Code)
	}

	// Unconfigured SHA-256 -> 404 (never serves fake fingerprints)
	req2 := httptest.NewRequest(http.MethodGet, "/.well-known/assetlinks.json", nil)
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, req2)
	if w2.Code != http.StatusNotFound {
		t.Fatalf("unconfigured assetlinks status = %d, want 404", w2.Code)
	}

	// Configured SHA-256 -> valid JSON array
	h.AndroidAppPackage = "com.venu"
	h.AndroidAppSHA256 = "aa:bb:cc, dd:ee:ff"
	w3 := httptest.NewRecorder()
	mux.ServeHTTP(w3, req2)
	if w3.Code != http.StatusOK {
		t.Fatalf("configured assetlinks status = %d, want 200", w3.Code)
	}
	var payload []map[string]any
	if err := json.Unmarshal(w3.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid assetlinks JSON: %v", err)
	}
	if len(payload) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(payload))
	}
	target := payload[0]["target"].(map[string]any)
	if target["package_name"] != "com.venu" {
		t.Fatalf("package_name = %v, want com.venu", target["package_name"])
	}
	fps := target["sha256_cert_fingerprints"].([]any)
	if len(fps) != 2 || fps[0] != "AA:BB:CC" || fps[1] != "DD:EE:FF" {
		t.Fatalf("unexpected fingerprints: %v", fps)
	}
}

func TestFormatINRWhole(t *testing.T) {
	if got := formatINRWhole(195000); got != "₹1,95,000" {
		t.Fatalf("got %q, want ₹1,95,000", got)
	}
	if got := formatINRWhole(1400); got != "₹1,400" {
		t.Fatalf("got %q, want ₹1,400", got)
	}
	if got := formatINRWhole(0); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
