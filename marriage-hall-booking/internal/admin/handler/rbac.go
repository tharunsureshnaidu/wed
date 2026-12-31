package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/audit"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

// RBACStore provides role and permission management backed by PostgreSQL + Redis.
type RBACStore interface {
	ListPermissions(ctx context.Context) ([]domain.Permission, error)
	ListRolesWithPermissions(ctx context.Context) ([]domain.RolePermissionsView, error)
	ReplaceRolePermissions(ctx context.Context, roleName string, permKeys []string) error
}

func (h *Handler) SetRBACStore(store RBACStore) {
	h.rbac = store
}

func (h *Handler) listRBACRoles(w http.ResponseWriter, r *http.Request) {
	if h.rbac == nil {
		response.Error(w, http.StatusServiceUnavailable, "RBAC store not configured", "RBAC_NOT_CONFIGURED")
		return
	}
	roles, err := h.rbac.ListRolesWithPermissions(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	perms, err := h.rbac.ListPermissions(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Roles and permissions retrieved successfully", map[string]any{
		"roles":       roles,
		"permissions": perms,
	})
}

type updateRolePermissionsReq struct {
	Permissions []string `json:"permissions"`
}

func (h *Handler) updateRolePermissions(w http.ResponseWriter, r *http.Request) {
	if h.rbac == nil {
		response.Error(w, http.StatusServiceUnavailable, "RBAC store not configured", "RBAC_NOT_CONFIGURED")
		return
	}
	roleName := strings.TrimSpace(r.PathValue("roleName"))
	if roleName == "" {
		response.Error(w, http.StatusBadRequest, "Role name is required", "VALIDATION_ERROR")
		return
	}
	var req updateRolePermissionsReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	if req.Permissions == nil {
		response.Error(w, http.StatusBadRequest, "permissions array is required", "VALIDATION_ERROR")
		return
	}
	if err := h.rbac.ReplaceRolePermissions(r.Context(), roleName, req.Permissions); err != nil {
		switch {
		case errors.Is(err, repository.ErrUnknownRole):
			response.Error(w, http.StatusNotFound, "Role not found", "ROLE_NOT_FOUND")
		case errors.Is(err, repository.ErrUnknownPermission), errors.Is(err, repository.ErrSuperAdminLockout):
			response.Error(w, http.StatusBadRequest, err.Error(), "VALIDATION_ERROR")
		default:
			httpx.Fail(w, err)
		}
		return
	}

	actor, _ := middleware.UserID(r.Context())
	audit.Record(r.Context(), h.db, audit.Decision{
		Actor: actor, Action: "UPDATE_ROLE_PERMISSIONS",
		Entity: "role", EntityID: roleName,
		Status: "UPDATED", IP: httpx.IP(r),
		Extra: map[string]any{"permissions": req.Permissions},
	})
	response.OK(w, "Role permissions updated successfully", nil)
}
