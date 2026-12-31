package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

type mockPortalUsers struct {
	users map[string]*domain.User
	byID  map[int64]*domain.User
}

func (m *mockPortalUsers) FindByEmail(_ context.Context, email string) (*domain.User, error) {
	u, ok := m.users[strings.ToLower(email)]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}
func (m *mockPortalUsers) FindByID(_ context.Context, id int64) (*domain.User, error) {
	u, ok := m.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}
func (m *mockPortalUsers) ClearExpiredLock(context.Context, int64) error { return nil }
func (m *mockPortalUsers) RecordFailedAttempt(context.Context, string, string, string, int, time.Duration) error {
	return nil
}
func (m *mockPortalUsers) RecordSuccessfulAttempt(context.Context, string, string) error {
	return nil
}
func (m *mockPortalUsers) RecordPortalDeniedAttempt(context.Context, string, string, string) error {
	return nil
}

type mockIssuer struct{ signer *jwt.Signer }

func (m *mockIssuer) Issue(_ context.Context, u *domain.User, _, _ string) (string, string, error) {
	tok, err := m.signer.Generate(u.Username(), "1", u.AllRoles()...)
	return tok, "refresh-token-123", err
}

type mockRBAC struct{}

func (m *mockRBAC) PermissionsForRoles(_ context.Context, roles []string) ([]string, error) {
	if slices.Contains(roles, domain.RoleSuperAdmin) {
		return []string{"about_us", "home", "rbac_manage", "settings"}, nil
	}
	if slices.Contains(roles, domain.RoleAdmin) {
		return []string{"about_us", "home", "settings"}, nil
	}
	if slices.Contains(roles, domain.RoleHallOwner) {
		return []string{"home", "my_facilities", "vendor_dashboard"}, nil
	}
	return []string{}, nil
}

func (m *mockRBAC) FindVendorSummaryByUserID(_ context.Context, userID int64) (*domain.VendorSummary, error) {
	if userID == 2 {
		return &domain.VendorSummary{ID: "v-uuid", BusinessName: "Royal Hall", Status: "APPROVED", KycStatus: "APPROVED"}, nil
	}
	return nil, nil
}

func setupPortalUnitMux(t *testing.T) (*http.ServeMux, *jwt.Signer) {
	t.Helper()
	signer, err := jwt.NewSigner(testSecret, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("Password@123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	admin := &domain.User{
		ID: 1, FullName: "Admin", Email: str("admin@example.com"),
		PasswordHash: string(hash), Status: domain.StatusActive,
		Roles: []string{domain.RoleAdmin, domain.RoleCustomer},
	}
	vendor := &domain.User{
		ID: 2, FullName: "Vendor", Email: str("vendor@example.com"),
		PasswordHash: string(hash), Status: domain.StatusActive, IsEmailVerified: true,
		Roles: []string{domain.RoleHallOwner},
	}
	customer := &domain.User{
		ID: 3, FullName: "Customer", Email: str("customer@example.com"),
		PasswordHash: string(hash), Status: domain.StatusActive,
		Roles: []string{domain.RoleCustomer},
	}
	superAdmin := &domain.User{
		ID: 4, FullName: "Super Admin", Email: str("superadmin@example.com"),
		PasswordHash: string(hash), Status: domain.StatusActive,
		Roles: []string{domain.RoleSuperAdmin, domain.RoleCustomer},
	}
	staff := &domain.User{
		ID: 5, FullName: "Staff", Email: str("staff@example.com"),
		PasswordHash: string(hash), Status: domain.StatusActive,
		Roles: []string{domain.RoleStaff},
	}

	users := &mockPortalUsers{
		users: map[string]*domain.User{
			"admin@example.com":      admin,
			"vendor@example.com":     vendor,
			"customer@example.com":   customer,
			"superadmin@example.com": superAdmin,
			"staff@example.com":      staff,
		},
		byID: map[int64]*domain.User{1: admin, 2: vendor, 3: customer, 4: superAdmin, 5: staff},
	}
	svc := service.NewAuthService(nil, nil, nil, "")
	svc.SetPortalStores(users, &mockIssuer{signer: signer}, &mockRBAC{})
	h := New(svc, signer)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, signer
}

func str(s string) *string { return &s }

func TestPortalLoginEndpointShapeAndBehavior(t *testing.T) {
	mux, _ := setupPortalUnitMux(t)

	cases := []struct {
		name       string
		body       string
		wantCode   int
		wantErr    string
		checkAdmin bool
	}{
		{
			name:       "super admin login returns 200 with permissions and no forbidden keys",
			body:       `{"email":"  superadmin@example.com ","password":"Password@123"}`,
			wantCode:   http.StatusOK,
			checkAdmin: true,
		},
		{
			name:     "vendor login returns 200 with permissions and vendor summary",
			body:     `{"email":"vendor@example.com","password":"Password@123"}`,
			wantCode: http.StatusOK,
		},
		{
			name:     "admin rejected with 401",
			body:     `{"email":"admin@example.com","password":"Password@123"}`,
			wantCode: http.StatusUnauthorized,
			wantErr:  "ROLE_NOT_ALLOWED",
		},
		{
			name:     "staff rejected with 401",
			body:     `{"email":"staff@example.com","password":"Password@123"}`,
			wantCode: http.StatusUnauthorized,
			wantErr:  "ROLE_NOT_ALLOWED",
		},
		{
			name:     "customer rejected with 401",
			body:     `{"email":"customer@example.com","password":"Password@123"}`,
			wantCode: http.StatusUnauthorized,
			wantErr:  "ROLE_NOT_ALLOWED",
		},
		{
			name:     "wrong password rejected with 401",
			body:     `{"email":"superadmin@example.com","password":"wrong"}`,
			wantCode: http.StatusUnauthorized,
			wantErr:  "INVALID_CREDENTIALS",
		},
		{
			name:     "invalid email format rejected with 400",
			body:     `{"email":"not-an-email","password":"Password@123"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "VALIDATION_ERROR",
		},
		{
			name:     "display name email rejected with 400",
			body:     `{"email":"Admin <admin@example.com>","password":"Password@123"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "VALIDATION_ERROR",
		},
		{
			name:     "missing password rejected with 400",
			body:     `{"email":"admin@example.com"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "VALIDATION_ERROR",
		},
		{
			name:     "malformed json rejected with 400",
			body:     `{"email":`,
			wantCode: http.StatusBadRequest,
			wantErr:  "MALFORMED_JSON",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/portal/login", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}

			var resp apiResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("invalid json: %v", err)
			}
			if tc.wantErr != "" {
				if resp.ErrorCode != tc.wantErr {
					t.Fatalf("errorCode = %q, want %q", resp.ErrorCode, tc.wantErr)
				}
				return
			}

			var data map[string]any
			if err := json.Unmarshal(resp.Data, &data); err != nil {
				t.Fatalf("decode data: %v", err)
			}
			// Explicitly ensure removed keys are absent.
			for _, forbidden := range []string{"menus", "activeRole", "portal"} {
				if _, exists := data[forbidden]; exists {
					t.Fatalf("response data must NOT contain %q key: %s", forbidden, string(resp.Data))
				}
			}
			if _, ok := data["permissions"]; !ok {
				t.Fatalf("expected permissions key in data: %s", string(resp.Data))
			}
			if tc.checkAdmin {
				if _, exists := data["vendor"]; exists {
					t.Fatalf("admin response should omit vendor key: %s", string(resp.Data))
				}
			} else {
				if _, exists := data["vendor"]; !exists {
					t.Fatalf("vendor response should include vendor key: %s", string(resp.Data))
				}
			}
		})
	}
}

func TestMeAccessEndpoint(t *testing.T) {
	mux, signer := setupPortalUnitMux(t)

	// Unauthenticated -> 401
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me/access", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 without token, got %d", rec.Code)
	}

	// Admin -> 200 with permissions
	adminTok, _ := signer.Generate("admin@example.com", "1", domain.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me/access", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200 for admin, got %d: %s", rec.Code, rec.Body.String())
	}

	// Customer -> 403
	custTok, _ := signer.Generate("customer@example.com", "3", domain.RoleCustomer)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me/access", nil)
	req.Header.Set("Authorization", "Bearer "+custTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403 for customer, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestVerifyEmailRouteRemovedAndVerifyPhoneKept(t *testing.T) {
	mux, _ := setupPortalUnitMux(t)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register/verify-email", strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("verify-email should be removed, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register/verify-phone", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("verify-phone should still be registered (want 400 on empty body), got %d: %s", rec.Code, rec.Body.String())
	}

	// Email target must be rejected by verify-phone.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register/verify-phone", strings.NewReader(`{"target":"vendor@example.com","otpCode":"123456"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("verify-phone should reject email target with 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// Vendor registration must require phoneNumber since verify-email is removed.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/register/vendor", strings.NewReader(`{"fullName":"V","email":"v@example.com","password":"Password@123"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("vendor registration without phoneNumber should return 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// Unused import guard for bytes when needed by callers.
var _ = bytes.NewReader
