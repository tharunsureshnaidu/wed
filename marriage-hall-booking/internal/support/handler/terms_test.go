package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTermsRoutesRegisteredPublicly(t *testing.T) {
	h := New(nil, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	for _, path := range []string{"/api/terms-conditions", "/api/v1/terms-conditions"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		// Public endpoint must never return 401 or 404; nil DB yields 503.
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET %s with nil DB status = %d, want 503", path, rec.Code)
		}
	}
}
