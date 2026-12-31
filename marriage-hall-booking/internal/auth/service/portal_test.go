package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
)

type stubPortalUsers struct {
	users         map[string]*domain.User
	byID          map[int64]*domain.User
	failedCalls   int
	successCalls  int
	deniedCalls   int
	clearedLockID int64
}

func newStubPortalUsers(users ...*domain.User) *stubPortalUsers {
	s := &stubPortalUsers{
		users: make(map[string]*domain.User),
		byID:  make(map[int64]*domain.User),
	}
	for _, u := range users {
		if u.Email != nil {
			s.users[strings.ToLower(*u.Email)] = u
		}
		s.byID[u.ID] = u
	}
	return s
}

func (s *stubPortalUsers) FindByEmail(_ context.Context, email string) (*domain.User, error) {
	u, ok := s.users[strings.ToLower(email)]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

func (s *stubPortalUsers) FindByID(_ context.Context, id int64) (*domain.User, error) {
	u, ok := s.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

func (s *stubPortalUsers) ClearExpiredLock(_ context.Context, userID int64) error {
	s.clearedLockID = userID
	return nil
}

func (s *stubPortalUsers) RecordFailedAttempt(_ context.Context, _, _, _ string, _ int, _ time.Duration) error {
	s.failedCalls++
	return nil
}

func (s *stubPortalUsers) RecordSuccessfulAttempt(_ context.Context, _, _ string) error {
	s.successCalls++
	return nil
}

func (s *stubPortalUsers) RecordPortalDeniedAttempt(_ context.Context, _, _, _ string) error {
	s.deniedCalls++
	return nil
}

type stubTokenIssuer struct {
	calls int
	err   error
}

func (s *stubTokenIssuer) Issue(_ context.Context, u *domain.User, _, _ string) (string, string, error) {
	s.calls++
	if s.err != nil {
		return "", "", s.err
	}
	return "access-" + u.PrimaryRole(), "refresh-" + u.PrimaryRole(), nil
}

type stubRBAC struct {
	permsByRole map[string][]string
	vendors     map[int64]*domain.VendorSummary
	permErr     error
	vendorErr   error
}

func (s *stubRBAC) PermissionsForRoles(_ context.Context, roles []string) ([]string, error) {
	if s.permErr != nil {
		return nil, s.permErr
	}
	seen := map[string]struct{}{}
	for _, r := range roles {
		for _, p := range s.permsByRole[r] {
			seen[p] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func (s *stubRBAC) FindVendorSummaryByUserID(_ context.Context, userID int64) (*domain.VendorSummary, error) {
	if s.vendorErr != nil {
		return nil, s.vendorErr
	}
	return s.vendors[userID], nil
}

type stubRBACAdmin struct {
	*stubRBAC
}

func (s *stubRBACAdmin) ListPermissions(context.Context) ([]domain.Permission, error) {
	return nil, nil
}
func (s *stubRBACAdmin) ListRolesWithPermissions(context.Context) ([]domain.RolePermissionsView, error) {
	return nil, nil
}
func (s *stubRBACAdmin) ReplaceRolePermissions(context.Context, string, []string) error {
	return nil
}

func mustBcrypt(t *testing.T, pw string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

func newPortalTestService(users *stubPortalUsers, issuer *stubTokenIssuer, rbac RBACStore) *AuthService {
	return &AuthService{
		portalUsers: users,
		tokenIssuer: issuer,
		rbac:        rbac,
	}
}

func TestPortalLoginSuperAdminAndVendorSuccess(t *testing.T) {
	hash := mustBcrypt(t, "Secret@123")
	superAdminUser := &domain.User{
		ID:           1,
		FullName:     "Super Admin User",
		Email:        str("superadmin@example.com"),
		PasswordHash: hash,
		Status:       domain.StatusActive,
		Roles:        []string{domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleCustomer},
	}
	vendorUser := &domain.User{
		ID:              2,
		FullName:        "Vendor User",
		Email:           str("vendor@example.com"),
		PasswordHash:    hash,
		IsEmailVerified: true,
		Status:          domain.StatusActive,
		Roles:           []string{domain.RoleHallOwner},
	}
	users := newStubPortalUsers(superAdminUser, vendorUser)
	issuer := &stubTokenIssuer{}
	rbac := &stubRBAC{
		permsByRole: map[string][]string{
			domain.RoleSuperAdmin: {"home", "about_us", "rbac_manage", "settings", "vendors"},
			domain.RoleAdmin:      {"admin_only_should_not_leak"},
			domain.RoleCustomer:   {"should_never_leak"},
			domain.RoleHallOwner:  {"home", "vendor_dashboard", "my_facilities"},
		},
		vendors: map[int64]*domain.VendorSummary{
			2: {ID: "v-1", BusinessName: "Grand Palace", Status: "APPROVED", KycStatus: "APPROVED"},
		},
	}
	svc := newPortalTestService(users, issuer, rbac)

	// Case-insensitive + whitespace-trimmed email for Super Admin
	adminRes, err := svc.PortalLogin(context.Background(), " SUPERADMIN@EXAMPLE.COM ", "Secret@123", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("super admin login failed: %v", err)
	}
	if adminRes.Vendor != nil {
		t.Fatalf("expected nil Vendor for super admin, got %+v", adminRes.Vendor)
	}
	wantAdminPerms := []string{"about_us", "home", "rbac_manage", "settings", "vendors"}
	if !slices.Equal(adminRes.Permissions, wantAdminPerms) {
		t.Fatalf("super admin permissions = %v, want %v", adminRes.Permissions, wantAdminPerms)
	}

	// Vendor login returns vendor summary and vendor permissions
	vendorRes, err := svc.PortalLogin(context.Background(), "vendor@example.com", "Secret@123", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("vendor login failed: %v", err)
	}
	if vendorRes.Vendor == nil || vendorRes.Vendor.ID != "v-1" {
		t.Fatalf("expected vendor summary v-1, got %+v", vendorRes.Vendor)
	}
	wantVendorPerms := []string{"home", "my_facilities", "vendor_dashboard"}
	if !slices.Equal(vendorRes.Permissions, wantVendorPerms) {
		t.Fatalf("vendor permissions = %v, want %v", vendorRes.Permissions, wantVendorPerms)
	}
	if users.successCalls != 2 || issuer.calls != 2 {
		t.Fatalf("unexpected call counts: success=%d issue=%d", users.successCalls, issuer.calls)
	}
}

func TestPortalLoginRejectsDisallowedRolesWith401WithoutLockingAccount(t *testing.T) {
	hash := mustBcrypt(t, "Secret@123")
	cust := &domain.User{
		ID:           3,
		FullName:     "Customer",
		Email:        str("customer@example.com"),
		PasswordHash: hash,
		Status:       domain.StatusActive,
		Roles:        []string{domain.RoleCustomer},
	}
	admin := &domain.User{
		ID:           4,
		FullName:     "Admin",
		Email:        str("admin@example.com"),
		PasswordHash: hash,
		Status:       domain.StatusActive,
		Roles:        []string{domain.RoleAdmin},
	}
	staff := &domain.User{
		ID:           5,
		FullName:     "Staff",
		Email:        str("staff@example.com"),
		PasswordHash: hash,
		Status:       domain.StatusActive,
		Roles:        []string{domain.RoleStaff},
	}
	guest := &domain.User{
		ID:           6,
		FullName:     "Guest",
		Email:        str("guest@example.com"),
		PasswordHash: hash,
		Status:       domain.StatusActive,
		Roles:        []string{"ROLE_GUEST"},
	}
	users := newStubPortalUsers(cust, admin, staff, guest)
	issuer := &stubTokenIssuer{}
	svc := newPortalTestService(users, issuer, &stubRBAC{})

	for _, email := range []string{"customer@example.com", "admin@example.com", "staff@example.com", "guest@example.com"} {
		_, err := svc.PortalLogin(context.Background(), email, "Secret@123", "127.0.0.1", "test")
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized || ae.Code != "ROLE_NOT_ALLOWED" {
			t.Fatalf("%s: want 401 ROLE_NOT_ALLOWED, got %v", email, err)
		}
	}
	if users.failedCalls != 0 {
		t.Fatalf("portal role denial must not increment password lockout counter, got %d", users.failedCalls)
	}
	if users.deniedCalls != 4 {
		t.Fatalf("expected RecordPortalDeniedAttempt to be called 4 times, got %d", users.deniedCalls)
	}
	if issuer.calls != 0 {
		t.Fatalf("denied roles must never receive tokens")
	}
}

func TestPortalLoginSecurityAndEdgeCases(t *testing.T) {
	hash := mustBcrypt(t, "Secret@123")
	future := time.Now().Add(10 * time.Minute)
	past := time.Now().Add(-10 * time.Minute)

	t.Run("anti-enumeration on wrong password vs missing user vs customer wrong password", func(t *testing.T) {
		admin := &domain.User{ID: 1, Email: str("a@example.com"), PasswordHash: hash, Status: domain.StatusActive, Roles: []string{domain.RoleAdmin}}
		cust := &domain.User{ID: 2, Email: str("c@example.com"), PasswordHash: hash, Status: domain.StatusActive, Roles: []string{domain.RoleCustomer}}
		locked := &domain.User{ID: 3, Email: str("l@example.com"), PasswordHash: hash, Status: domain.StatusActive, Roles: []string{domain.RoleAdmin}, AccountLockedUntil: &future}
		oauthOnly := &domain.User{ID: 4, Email: str("g@example.com"), PasswordHash: "", Status: domain.StatusActive, Roles: []string{domain.RoleAdmin}}
		svc := newPortalTestService(newStubPortalUsers(admin, cust, locked, oauthOnly), &stubTokenIssuer{}, &stubRBAC{})

		_, errMissing := svc.PortalLogin(context.Background(), "nobody@example.com", "wrong", "127.0.0.1", "t")
		_, errWrongAdmin := svc.PortalLogin(context.Background(), "a@example.com", "wrong", "127.0.0.1", "t")
		_, errWrongCust := svc.PortalLogin(context.Background(), "c@example.com", "wrong", "127.0.0.1", "t")
		_, errLockedRight := svc.PortalLogin(context.Background(), "l@example.com", "Secret@123", "127.0.0.1", "t")
		_, errOAuth := svc.PortalLogin(context.Background(), "g@example.com", "Secret@123", "127.0.0.1", "t")

		for name, e := range map[string]error{
			"wrongAdmin": errWrongAdmin,
			"wrongCust":  errWrongCust,
			"locked":     errLockedRight,
			"oauthOnly":  errOAuth,
		} {
			if code(t, e) != code(t, errMissing) || e.Error() != errMissing.Error() {
				t.Fatalf("%s diverged from missing user: got (%q, %q), want (%q, %q)",
					name, code(t, e), e.Error(), code(t, errMissing), errMissing.Error())
			}
		}
	})

	t.Run("expired lock clears on valid password", func(t *testing.T) {
		u := &domain.User{
			ID: 10, Email: str("expired@example.com"), PasswordHash: hash,
			Status: domain.StatusActive, Roles: []string{domain.RoleSuperAdmin},
			AccountLockedUntil: &past,
		}
		users := newStubPortalUsers(u)
		svc := newPortalTestService(users, &stubTokenIssuer{}, &stubRBAC{
			permsByRole: map[string][]string{domain.RoleSuperAdmin: {"home"}},
		})
		if _, err := svc.PortalLogin(context.Background(), "expired@example.com", "Secret@123", "127.0.0.1", "t"); err != nil {
			t.Fatalf("expected expired lock to succeed, got %v", err)
		}
		if users.clearedLockID != 10 {
			t.Fatalf("expected ClearExpiredLock(10), got %d", users.clearedLockID)
		}
	})

	t.Run("unverified vendor blocked while suspended and inactive blocked", func(t *testing.T) {
		unverifiedVendor := &domain.User{ID: 11, Email: str("uv@example.com"), PasswordHash: hash, Status: domain.StatusPendingVerification, Roles: []string{domain.RoleHallOwner}}
		suspendedAdmin := &domain.User{ID: 12, Email: str("sa@example.com"), PasswordHash: hash, Status: domain.StatusSuspended, Roles: []string{domain.RoleAdmin}}
		inactiveAdmin := &domain.User{ID: 13, Email: str("ia@example.com"), PasswordHash: hash, Status: domain.StatusInactive, Roles: []string{domain.RoleAdmin}}
		svc := newPortalTestService(newStubPortalUsers(unverifiedVendor, suspendedAdmin, inactiveAdmin), &stubTokenIssuer{}, &stubRBAC{})

		if _, err := svc.PortalLogin(context.Background(), "uv@example.com", "Secret@123", "127.0.0.1", "t"); code(t, err) != "UNVERIFIED_ACCOUNT" {
			t.Fatalf("want UNVERIFIED_ACCOUNT, got %v", err)
		}
		if _, err := svc.PortalLogin(context.Background(), "sa@example.com", "Secret@123", "127.0.0.1", "t"); code(t, err) != "ACCOUNT_SUSPENDED" {
			t.Fatalf("want ACCOUNT_SUSPENDED, got %v", err)
		}
		if _, err := svc.PortalLogin(context.Background(), "ia@example.com", "Secret@123", "127.0.0.1", "t"); code(t, err) != "USER_INACTIVE" {
			t.Fatalf("want USER_INACTIVE, got %v", err)
		}
	})

	t.Run("fails closed if RBAC store errors without issuing tokens", func(t *testing.T) {
		admin := &domain.User{ID: 14, Email: str("a@example.com"), PasswordHash: hash, Status: domain.StatusActive, Roles: []string{domain.RoleSuperAdmin}}
		issuer := &stubTokenIssuer{}
		svc := newPortalTestService(newStubPortalUsers(admin), issuer, &stubRBAC{permErr: errors.New("db down")})

		if _, err := svc.PortalLogin(context.Background(), "a@example.com", "Secret@123", "127.0.0.1", "t"); err == nil {
			t.Fatal("expected error when RBAC fails")
		}
		if issuer.calls != 0 {
			t.Fatalf("must not issue tokens when RBAC lookup fails")
		}
	})
}

func TestPortalAccess(t *testing.T) {
	admin := &domain.User{ID: 1, Email: str("a@example.com"), Status: domain.StatusActive, Roles: []string{domain.RoleSuperAdmin}}
	cust := &domain.User{ID: 2, Email: str("c@example.com"), Status: domain.StatusActive, Roles: []string{domain.RoleCustomer}}
	svc := newPortalTestService(newStubPortalUsers(admin, cust), &stubTokenIssuer{}, &stubRBAC{
		permsByRole: map[string][]string{domain.RoleSuperAdmin: {"home", "rbac_manage"}},
	})

	res, err := svc.PortalAccess(context.Background(), 1)
	if err != nil {
		t.Fatalf("PortalAccess(admin) failed: %v", err)
	}
	if !slices.Equal(res.Permissions, []string{"home", "rbac_manage"}) {
		t.Fatalf("got perms %v", res.Permissions)
	}

	if _, err := svc.PortalAccess(context.Background(), 2); code(t, err) != "ROLE_NOT_ALLOWED" {
		t.Fatalf("want ROLE_NOT_ALLOWED for customer, got %v", err)
	}
	if _, err := svc.PortalAccess(context.Background(), 999); code(t, err) != "INVALID_TOKEN" {
		t.Fatalf("want INVALID_TOKEN for missing user, got %v", err)
	}
}

func TestCachedRBACFallbackAndHasPermission(t *testing.T) {
	backend := &stubRBACAdmin{
		stubRBAC: &stubRBAC{
			permsByRole: map[string][]string{
				domain.RoleAdmin:    {"home", "settings"},
				domain.RoleCustomer: {"customer_only"},
			},
		},
	}
	c := NewCachedRBAC(backend, nil, time.Minute)

	ok, err := c.HasPermission(context.Background(), []string{domain.RoleAdmin, domain.RoleCustomer}, "settings")
	if err != nil || !ok {
		t.Fatalf("expected admin to have settings, got ok=%v err=%v", ok, err)
	}
	// Customer role on a dual-role admin must NOT grant customer-only keys.
	ok, err = c.HasPermission(context.Background(), []string{domain.RoleAdmin, domain.RoleCustomer}, "customer_only")
	if err != nil || ok {
		t.Fatalf("expected dual-role admin not to inherit customer permission, got ok=%v err=%v", ok, err)
	}
	// Pure customer must be denied.
	ok, err = c.HasPermission(context.Background(), []string{domain.RoleCustomer}, "home")
	if err != nil || ok {
		t.Fatalf("expected customer to be denied, got ok=%v err=%v", ok, err)
	}
}

// Integration test against real Postgres + migration 084 when TEST_DATABASE_URL is set.
func TestPortalLoginIntegrationWithMigration(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()

	if err := svc.RegisterVendor(ctx, RegisterInput{
		FullName: "Portal Vendor",
		Email:    str(email),
		Password: "Passw0rd!!",
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	raw := mintOtp(t, svc, repo, email, domain.OtpEmailVerification)
	if _, err := svc.VerifyOtp(ctx, email, raw, "127.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	res, err := svc.PortalLogin(ctx, email, "Passw0rd!!", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("PortalLogin integration failed: %v", err)
	}
	if !slices.Contains(res.Permissions, "home") || !slices.Contains(res.Permissions, "vendor_dashboard") {
		t.Fatalf("expected seeded vendor permissions, got %v", res.Permissions)
	}
}
