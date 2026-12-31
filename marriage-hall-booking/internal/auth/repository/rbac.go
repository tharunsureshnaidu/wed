package repository

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
)

var (
	ErrUnknownRole               = errors.New("unknown role")
	ErrUnknownPermission         = errors.New("unknown permission key")
	ErrSuperAdminLockout         = errors.New("ROLE_SUPER_ADMIN must retain rbac_manage permission")
)

// PermissionsForRoles returns the deduplicated, sorted permission keys granted
// to any role in roles.
func (r *Repo) PermissionsForRoles(ctx context.Context, roles []string) ([]string, error) {
	if len(roles) == 0 {
		return []string{}, nil
	}
	rows, err := r.db.Query(ctx,
		`SELECT DISTINCT p.perm_key
		   FROM role_permissions rp
		   JOIN roles r ON r.id = rp.role_id
		   JOIN permissions p ON p.id = rp.permission_id
		  WHERE r.role_name = ANY($1)
		  ORDER BY p.perm_key ASC`, roles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	perms := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		perms = append(perms, key)
	}
	return perms, rows.Err()
}

// FindVendorSummaryByUserID returns the active vendor business record for userID,
// or (nil, nil) if the account has no vendor row.
func (r *Repo) FindVendorSummaryByUserID(ctx context.Context, userID int64) (*domain.VendorSummary, error) {
	var v domain.VendorSummary
	err := r.db.QueryRow(ctx,
		`SELECT id::text, business_name, status, kyc_status
		   FROM vendors
		  WHERE user_id = $1 AND is_deleted = FALSE
		  LIMIT 1`, userID).
		Scan(&v.ID, &v.BusinessName, &v.Status, &v.KycStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// ListPermissions returns every registered permission key ordered by module and key.
func (r *Repo) ListPermissions(ctx context.Context) ([]domain.Permission, error) {
	rows, err := r.db.Query(ctx,
		`SELECT perm_key, module, description
		   FROM permissions
		  ORDER BY module ASC, perm_key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.Permission{}
	for rows.Next() {
		var p domain.Permission
		if err := rows.Scan(&p.Key, &p.Module, &p.Description); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListRolesWithPermissions returns all roles and their assigned permission keys.
func (r *Repo) ListRolesWithPermissions(ctx context.Context) ([]domain.RolePermissionsView, error) {
	rows, err := r.db.Query(ctx,
		`SELECT r.role_name,
		        COALESCE(array_agg(p.perm_key ORDER BY p.perm_key) FILTER (WHERE p.perm_key IS NOT NULL), '{}')
		   FROM roles r
		   LEFT JOIN role_permissions rp ON rp.role_id = r.id
		   LEFT JOIN permissions p ON p.id = rp.permission_id
		  GROUP BY r.id, r.role_name
		  ORDER BY r.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.RolePermissionsView{}
	for rows.Next() {
		var v domain.RolePermissionsView
		if err := rows.Scan(&v.Role, &v.Permissions); err != nil {
			return nil, err
		}
		if v.Permissions == nil {
			v.Permissions = []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ReplaceRolePermissions atomically replaces all permission keys assigned to roleName.
func (r *Repo) ReplaceRolePermissions(ctx context.Context, roleName string, permKeys []string) error {
	clean := normalizeKeys(permKeys)
	if roleName == domain.RoleSuperAdmin && !slices.Contains(clean, "rbac_manage") {
		return ErrSuperAdminLockout
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var roleID int
	err = tx.QueryRow(ctx, `SELECT id FROM roles WHERE role_name = $1`, roleName).Scan(&roleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownRole
	}
	if err != nil {
		return err
	}

	permIDs := make([]int, 0, len(clean))
	if len(clean) > 0 {
		rows, err := tx.Query(ctx,
			`SELECT id, perm_key FROM permissions WHERE perm_key = ANY($1)`, clean)
		if err != nil {
			return err
		}
		found := make(map[string]int, len(clean))
		for rows.Next() {
			var id int
			var key string
			if err := rows.Scan(&id, &key); err != nil {
				rows.Close()
				return err
			}
			found[key] = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, k := range clean {
			id, ok := found[k]
			if !ok {
				return ErrUnknownPermission
			}
			permIDs = append(permIDs, id)
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role_id = $1`, roleID); err != nil {
		return err
	}
	if len(permIDs) > 0 {
		if _, err := tx.Exec(ctx,
			`INSERT INTO role_permissions (role_id, permission_id)
			 SELECT $1, unnest($2::int[])
			 ON CONFLICT DO NOTHING`, roleID, permIDs); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func normalizeKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	slices.Sort(out)
	return out
}
