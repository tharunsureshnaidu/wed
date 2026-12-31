package domain

import (
	"slices"
	"testing"
)

func TestResolvePortalRoles(t *testing.T) {
	cases := []struct {
		name       string
		roles      []string
		wantRoles  []string
		wantVendor bool
		wantOK     bool
	}{
		{
			name:       "super admin",
			roles:      []string{RoleSuperAdmin},
			wantRoles:  []string{RoleSuperAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "admin plus customer excludes customer",
			roles:      []string{RoleCustomer, RoleAdmin},
			wantRoles:  []string{RoleAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "staff",
			roles:      []string{RoleStaff},
			wantRoles:  []string{RoleStaff},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "vendor hall owner",
			roles:      []string{RoleHallOwner},
			wantRoles:  []string{RoleHallOwner},
			wantVendor: true,
			wantOK:     true,
		},
		{
			name:       "admin takes precedence over vendor",
			roles:      []string{RoleHallOwner, RoleAdmin},
			wantRoles:  []string{RoleAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "customer only denied",
			roles:      []string{RoleCustomer},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "empty roles denied",
			roles:      nil,
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "unknown role denied",
			roles:      []string{"ROLE_GUEST"},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotRoles, gotVendor, gotOK := ResolvePortalRoles(tc.roles)
			if gotOK != tc.wantOK || gotVendor != tc.wantVendor || !slices.Equal(gotRoles, tc.wantRoles) {
				t.Fatalf("ResolvePortalRoles(%v) = (%v, %v, %v), want (%v, %v, %v)",
					tc.roles, gotRoles, gotVendor, gotOK, tc.wantRoles, tc.wantVendor, tc.wantOK)
			}
		})
	}
}

func TestResolvePortalLoginRoles(t *testing.T) {
	cases := []struct {
		name       string
		roles      []string
		wantRoles  []string
		wantVendor bool
		wantOK     bool
	}{
		{
			name:       "super admin",
			roles:      []string{RoleSuperAdmin},
			wantRoles:  []string{RoleSuperAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "super admin plus admin and customer excludes non-portal-login roles",
			roles:      []string{RoleCustomer, RoleAdmin, RoleSuperAdmin},
			wantRoles:  []string{RoleSuperAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "vendor hall owner",
			roles:      []string{RoleHallOwner},
			wantRoles:  []string{RoleHallOwner},
			wantVendor: true,
			wantOK:     true,
		},
		{
			name:       "vendor plus customer excludes customer",
			roles:      []string{RoleCustomer, RoleHallOwner},
			wantRoles:  []string{RoleHallOwner},
			wantVendor: true,
			wantOK:     true,
		},
		{
			name:       "super admin takes precedence over vendor",
			roles:      []string{RoleHallOwner, RoleSuperAdmin},
			wantRoles:  []string{RoleSuperAdmin},
			wantVendor: false,
			wantOK:     true,
		},
		{
			name:       "admin only denied",
			roles:      []string{RoleAdmin},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "staff only denied",
			roles:      []string{RoleStaff},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "customer only denied",
			roles:      []string{RoleCustomer},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "empty roles denied",
			roles:      nil,
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
		{
			name:       "unknown role denied",
			roles:      []string{"ROLE_GUEST"},
			wantRoles:  nil,
			wantVendor: false,
			wantOK:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotRoles, gotVendor, gotOK := ResolvePortalLoginRoles(tc.roles)
			if gotOK != tc.wantOK || gotVendor != tc.wantVendor || !slices.Equal(gotRoles, tc.wantRoles) {
				t.Fatalf("ResolvePortalLoginRoles(%v) = (%v, %v, %v), want (%v, %v, %v)",
					tc.roles, gotRoles, gotVendor, gotOK, tc.wantRoles, tc.wantVendor, tc.wantOK)
			}
		})
	}
}
