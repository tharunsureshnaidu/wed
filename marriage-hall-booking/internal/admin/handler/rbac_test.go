package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

type stubRBACAdminStore struct {
	err error
}

func (s *stubRBACAdminStore) ListPermissions(context.Context) ([]domain.Permission, error) {
	return []domain.Permission{{Key: "home", Module: "common"}}, nil
}

func (s *stubRBACAdminStore) ListRolesWithPermissions(context.Context) ([]domain.RolePermissionsView, error) {
	return []domain.RolePermissionsView{{Role: domain.RoleAdmin, Permissions: []string{"home"}}}, nil
}

func (s *stubRBACAdminStore) ReplaceRolePermissions(_ context.Context, roleName string, permKeys []string) error {
	if s.err != nil {
		return s.err
	}
	if roleName == "ROLE_UNKNOWN" {
		return repository.ErrUnknownRole
	}
	return nil
}

func TestAdminRBACEndpointsAuthorizationAndValidation(t *testing.T) {
	signer, err := jwt.NewSigner("K3p9vL7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	h := New(nil, signer)
	store := &stubRBACAdminStore{}
	h.SetRBACStore(store)
	mux := http.NewServeMux()
	h.Register(mux)

	adminTok, _ := signer.Generate("admin@example.com", "1", domain.RoleAdmin)
	superTok, _ := signer.Generate("super@example.com", "2", domain.RoleSuperAdmin)

	// Regular ROLE_ADMIN must get 403 on super-admin RBAC endpoints.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/rbac/roles", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403 for non-super-admin, got %d", rec.Code)
	}

	// Super admin can list roles & permissions.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/rbac/roles", nil)
	req.Header.Set("Authorization", "Bearer "+superTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200 for super-admin, got %d: %s", rec.Code, rec.Body.String())
	}

	// Missing permissions array -> 400.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/rbac/roles/ROLE_STAFF/permissions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+superTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 when permissions missing, got %d", rec.Code)
	}

	// Unknown role -> 404.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/rbac/roles/ROLE_UNKNOWN/permissions", strings.NewReader(`{"permissions":["home"]}`))
	req.Header.Set("Authorization", "Bearer "+superTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404 for unknown role, got %d", rec.Code)
	}

	// Unknown permission / lockout guard -> 400.
	store.err = repository.ErrSuperAdminLockout
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/rbac/roles/ROLE_SUPER_ADMIN/permissions", strings.NewReader(`{"permissions":["home"]}`))
	req.Header.Set("Authorization", "Bearer "+superTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 on super-admin lockout guard, got %d", rec.Code)
	}
}
