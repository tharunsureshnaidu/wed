package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

type stubPermChecker struct {
	granted map[string]bool
	err     error
}

func (s *stubPermChecker) HasPermission(_ context.Context, _ []string, perm string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.granted[perm], nil
}

func TestRequirePermissionWith(t *testing.T) {
	signer, err := jwt.NewSigner(secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := signer.Generate("admin@example.com", "1", "ROLE_ADMIN")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("missing auth returns 401", func(t *testing.T) {
		h := RequirePermissionWith(&stubPermChecker{granted: map[string]bool{"home": true}}, "home")(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
		)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", rec.Code)
		}
	})

	t.Run("nil checker fails closed with 500", func(t *testing.T) {
		h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
			RequireAuth(signer), RequirePermissionWith(nil, "home"))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("want 500 when checker is nil, got %d", rec.Code)
		}
	})

	t.Run("checker error fails closed with 500", func(t *testing.T) {
		h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
			RequireAuth(signer), RequirePermissionWith(&stubPermChecker{err: errors.New("boom")}, "home"))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("want 500 when checker errors, got %d", rec.Code)
		}
	})

	t.Run("denied permission returns 403", func(t *testing.T) {
		h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
			RequireAuth(signer), RequirePermissionWith(&stubPermChecker{granted: map[string]bool{"home": true}}, "settings"))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("want 403, got %d", rec.Code)
		}
	})

	t.Run("any matching permission grants 200", func(t *testing.T) {
		h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
			RequireAuth(signer), RequirePermissionWith(&stubPermChecker{granted: map[string]bool{"settings": true}}, "home", "settings"))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("want 200, got %d", rec.Code)
		}
	})

	t.Run("Roles context helper returns all roles", func(t *testing.T) {
		multiTok, _ := signer.Generate("a@b.com", "9", "ROLE_ADMIN", "ROLE_CUSTOMER")
		var got []string
		h := RequireAuth(signer)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = Roles(r.Context())
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+multiTok)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if !slices.Equal(got, []string{"ROLE_ADMIN", "ROLE_CUSTOMER"}) {
			t.Fatalf("got roles %v", got)
		}
	})
}
