package middleware

import (
	"context"
	"net/http"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

// PermissionChecker resolves whether a caller's roles hold a permission key.
type PermissionChecker interface {
	HasPermission(ctx context.Context, roles []string, perm string) (bool, error)
}

var permChecker PermissionChecker

// SetPermissionChecker installs the global RBAC permission checker at startup.
func SetPermissionChecker(c PermissionChecker) { permChecker = c }

// Roles returns every role attached to the authenticated request context.
func Roles(ctx context.Context) []string {
	if roles, ok := ctx.Value(ctxRoles).([]string); ok && len(roles) > 0 {
		return roles
	}
	if primary := Role(ctx); primary != "" {
		return []string{primary}
	}
	return nil
}

// RequirePermission enforces that the authenticated caller holds at least one
// of the required permission keys. Must be chained after RequireAuth.
// Fails closed if no PermissionChecker is installed or if checking fails.
func RequirePermission(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serveWithPermission(w, r, next, permChecker, perms)
		})
	}
}

// RequirePermissionWith is the explicit-checker variant for unit testing or
// modular wiring without relying on package-level state.
func RequirePermissionWith(checker PermissionChecker, perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serveWithPermission(w, r, next, checker, perms)
		})
	}
}

func serveWithPermission(w http.ResponseWriter, r *http.Request, next http.Handler, checker PermissionChecker, perms []string) {
	if _, ok := UserID(r.Context()); !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}
	if checker == nil {
		logger.Error("permission check failed closed: checker is nil")
		response.Error(w, http.StatusInternalServerError, "Authorization service unavailable", "INTERNAL_ERROR")
		return
	}
	roles := Roles(r.Context())
	for _, perm := range perms {
		ok, err := checker.HasPermission(r.Context(), roles, perm)
		if err != nil {
			logger.Error("permission check failed closed", "perm", perm, logger.Err(err))
			response.Error(w, http.StatusInternalServerError, "Something went wrong", "INTERNAL_ERROR")
			return
		}
		if ok {
			next.ServeHTTP(w, r)
			return
		}
	}
	response.Error(w, http.StatusForbidden, "Insufficient permissions", "FORBIDDEN")
}
