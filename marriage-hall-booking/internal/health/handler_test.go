package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthLivezAndDrainReadyz(t *testing.T) {
	h := NewHandler(nil, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	// /livez requires no dependencies and always reports 200 UP.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/livez", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/livez got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Success bool              `json:"success"`
		Data    map[string]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if !body.Success || body.Data["status"] != "UP" {
		t.Fatalf("unexpected /livez body: %+v", body)
	}

	// After Drain(), /readyz must immediately fail with 503 DRAINING without touching db.
	h.Drain()
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz after Drain got %d, want 503: %s", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Success   bool   `json:"success"`
		ErrorCode string `json:"errorCode"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if errBody.Success || errBody.ErrorCode != "DRAINING" {
		t.Fatalf("unexpected /readyz draining body: %+v", errBody)
	}
}
