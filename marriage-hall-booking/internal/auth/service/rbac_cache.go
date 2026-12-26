package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
)

// RBACStore abstracts role-to-permission resolution and vendor summary lookups
// so AuthService and middleware can work with a Redis-cached or direct store.
type RBACStore interface {
	PermissionsForRoles(ctx context.Context, roles []string) ([]string, error)
	FindVendorSummaryByUserID(ctx context.Context, userID int64) (*domain.VendorSummary, error)
}

// RBACAdminStore extends RBACStore with management operations for super-admins.
type RBACAdminStore interface {
	RBACStore
	ListPermissions(ctx context.Context) ([]domain.Permission, error)
	ListRolesWithPermissions(ctx context.Context) ([]domain.RolePermissionsView, error)
	ReplaceRolePermissions(ctx context.Context, roleName string, permKeys []string) error
}

// CachedRBAC caches role->permission lists in Redis with automatic invalidation
// on updates and strict fail-closed fallback to PostgreSQL on Redis outages.
type CachedRBAC struct {
	store RBACAdminStore
	rdb   *redis.Client
	ttl   time.Duration
}

const rbacCachePrefix = "rbac:role_perms:"

func NewCachedRBAC(store RBACAdminStore, rdb *redis.Client, ttl time.Duration) *CachedRBAC {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &CachedRBAC{store: store, rdb: rdb, ttl: ttl}
}

func (c *CachedRBAC) PermissionsForRoles(ctx context.Context, roles []string) ([]string, error) {
	if len(roles) == 0 {
		return []string{}, nil
	}
	if c.rdb == nil {
		return c.store.PermissionsForRoles(ctx, roles)
	}

	merged := make(map[string]struct{})
	var missed []string
	for _, role := range roles {
		raw, err := c.rdb.Get(ctx, rbacCachePrefix+role).Bytes()
		if errors.Is(err, redis.Nil) {
			missed = append(missed, role)
			continue
		}
		if err != nil {
			logger.Warn("rbac cache read failed, falling back to DB", "role", role, logger.Err(err))
			missed = append(missed, role)
			continue
		}
		var perms []string
		if uErr := json.Unmarshal(raw, &perms); uErr != nil {
			missed = append(missed, role)
			continue
		}
		for _, p := range perms {
			merged[p] = struct{}{}
		}
	}

	for _, role := range missed {
		perms, err := c.store.PermissionsForRoles(ctx, []string{role})
		if err != nil {
			return nil, err
		}
		for _, p := range perms {
			merged[p] = struct{}{}
		}
		if data, err := json.Marshal(perms); err == nil {
			if setErr := c.rdb.Set(ctx, rbacCachePrefix+role, data, c.ttl).Err(); setErr != nil {
				logger.Warn("rbac cache write failed", "role", role, logger.Err(setErr))
			}
		}
	}

	out := make([]string, 0, len(merged))
	for p := range merged {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func (c *CachedRBAC) FindVendorSummaryByUserID(ctx context.Context, userID int64) (*domain.VendorSummary, error) {
	return c.store.FindVendorSummaryByUserID(ctx, userID)
}

func (c *CachedRBAC) ListPermissions(ctx context.Context) ([]domain.Permission, error) {
	return c.store.ListPermissions(ctx)
}

func (c *CachedRBAC) ListRolesWithPermissions(ctx context.Context) ([]domain.RolePermissionsView, error) {
	return c.store.ListRolesWithPermissions(ctx)
}

func (c *CachedRBAC) ReplaceRolePermissions(ctx context.Context, roleName string, permKeys []string) error {
	if err := c.store.ReplaceRolePermissions(ctx, roleName, permKeys); err != nil {
		return err
	}
	if c.rdb != nil {
		if err := c.rdb.Del(ctx, rbacCachePrefix+roleName).Err(); err != nil {
			logger.Warn("rbac cache invalidation failed", "role", roleName, logger.Err(err))
		}
	}
	return nil
}

// HasPermission implements middleware.PermissionChecker. Only portal roles
// (Admin/Staff/SuperAdmin or HallOwner) grant portal permissions; ROLE_CUSTOMER
// is excluded even on dual-role admin accounts.
func (c *CachedRBAC) HasPermission(ctx context.Context, roles []string, perm string) (bool, error) {
	effective, _, allowed := domain.ResolvePortalRoles(roles)
	if !allowed {
		return false, nil
	}
	perms, err := c.PermissionsForRoles(ctx, effective)
	if err != nil {
		return false, err
	}
	return slices.Contains(perms, perm), nil
}
