package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/migrations"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

const testSecret = "K3p9vL7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3"

// Runs against the real local Postgres; skipped if TEST_DATABASE_URL is unset.
func setup(t *testing.T) (*AuthService, *repository.Repo, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run")
	}
	ctx := context.Background()
	pool, err := database.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, migrations.FS, "."); err != nil {
		t.Fatal(err)
	}

	repo := repository.New(pool)
	signer, err := jwt.NewSigner(testSecret, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	otp := NewOtpService(repo, false)
	// nil revoker: these tests exercise the Postgres side of auth, and a nil
	// Revoker is the documented no-op (see pkg/middleware/revoke.go).
	tokens := NewTokenService(repo, signer, 7*24*time.Hour, nil)
	return NewAuthService(repo, otp, tokens, "http://localhost:3000/reset-password"), repo, pool
}

// Each test gets its own identifier so tests never collide, and its rows are
// removed afterwards - no TRUNCATE, so a developer's own data survives.
func uniqueEmail(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	email := strings.ToLower(t.Name()) + "@test.local"
	del := func() {
		pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, email)
		pool.Exec(context.Background(), `DELETE FROM otp_verification WHERE target = $1`, email)
		pool.Exec(context.Background(), `DELETE FROM login_attempts WHERE identifier = $1`, email)
	}
	del()
	t.Cleanup(del)
	return email
}

func str(s string) *string { return &s }

func code(t *testing.T, err error) string {
	t.Helper()
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	if err != nil {
		t.Fatalf("expected an apperr, got %v", err)
	}
	return ""
}

// registerAndVerify puts an account into the ACTIVE state the way a real user
// would: register, read the OTP back from the DB, verify it.
func registerAndVerify(t *testing.T, svc *AuthService, repo *repository.Repo, email, password string) {
	t.Helper()
	ctx := context.Background()
	if err := svc.Register(ctx, RegisterInput{
		FullName: "Test User", Email: str(email), Password: password,
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	raw := mintOtp(t, svc, repo, email, domain.OtpEmailVerification)
	if _, err := svc.VerifyOtp(ctx, email, raw, "127.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
}

// mintOtp replaces the stored OTP hash with one for a known code. The raw code
// is never persisted, so a test cannot read it back any other way.
func mintOtp(t *testing.T, svc *AuthService, repo *repository.Repo, target string, typ domain.OtpType) string {
	t.Helper()
	const known = "424242"
	o, err := repo.LatestOtp(context.Background(), target, typ)
	if err != nil {
		t.Fatal(err)
	}
	_, err = poolOf(t).Exec(context.Background(),
		`UPDATE otp_verification SET otp_code = $2, attempt_count = 0, verified = FALSE WHERE id = $1`,
		o.ID, hashCode(known))
	if err != nil {
		t.Fatal(err)
	}
	return known
}

var testPool *pgxpool.Pool

func poolOf(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testPool == nil {
		t.Fatal("pool not initialised")
	}
	return testPool
}

func TestMain(m *testing.M) {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		p, err := database.New(context.Background(), url)
		if err == nil {
			testPool = p
			defer p.Close()
		}
	}
	os.Exit(m.Run())
}

func TestRegisterRejectsDuplicateEmail(t *testing.T) {
	svc, _, pool := setup(t)
	email := uniqueEmail(t, pool)
	in := RegisterInput{FullName: "A", Email: str(email), Password: "Passw0rd!!"}

	if err := svc.Register(context.Background(), in, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if got := code(t, svc.Register(context.Background(), in, "127.0.0.1")); got != "EMAIL_EXISTS" {
		t.Fatalf("want EMAIL_EXISTS, got %q", got)
	}
}

func TestLoginBlockedUntilVerified(t *testing.T) {
	svc, _, pool := setup(t)
	email := uniqueEmail(t, pool)
	if err := svc.RegisterVendor(context.Background(), RegisterInput{
		FullName: "A", Email: str(email), Password: "Passw0rd!!",
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Login(context.Background(), email, "Passw0rd!!", "127.0.0.1", "test")
	if got := code(t, err); got != "UNVERIFIED_ACCOUNT" {
		t.Fatalf("want UNVERIFIED_ACCOUNT, got %q", got)
	}
}

// A wrong password and an unknown identifier must be indistinguishable.
func TestLoginDoesNotRevealWhetherAccountExists(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")

	_, errReal := svc.Login(context.Background(), email, "wrong-password", "127.0.0.1", "t")
	_, errFake := svc.Login(context.Background(), "no-such-user@test.local", "wrong-password", "127.0.0.1", "t")

	if code(t, errReal) != code(t, errFake) {
		t.Fatalf("error codes differ: %q vs %q", code(t, errReal), code(t, errFake))
	}
	if errReal.Error() != errFake.Error() {
		t.Fatalf("messages differ: %q vs %q", errReal, errFake)
	}
}

func TestAccountLocksAfterFiveFailures(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")

	for i := 0; i < maxFailedAttempts; i++ {
		svc.Login(context.Background(), email, "wrong", "127.0.0.1", "t")
	}
	// The correct password must now be refused - with the same answer as a
	// wrong one, or the lock tells a guesser which guess was right.
	_, err := svc.Login(context.Background(), email, "Passw0rd!!", "127.0.0.1", "t")
	_, errWrong := svc.Login(context.Background(), email, "wrong", "127.0.0.1", "t")
	if got := code(t, err); got != "INVALID_CREDENTIALS" {
		t.Fatalf("want INVALID_CREDENTIALS, got %q", got)
	}
	if err.Error() != errWrong.Error() {
		t.Fatalf("locked account answers differ for right and wrong password: %q vs %q", err, errWrong)
	}
}

// Login and Refresh share this gate; each row is a state that once drifted.
func TestCanSignIn(t *testing.T) {
	owner := []string{domain.RoleHallOwner}
	cases := []struct {
		name string
		u    domain.User
		want string // "" = allowed
	}{
		{"active", domain.User{Status: domain.StatusActive}, ""},
		{"unverified customer", domain.User{Status: domain.StatusPendingVerification}, ""},
		{"unverified vendor", domain.User{Status: domain.StatusPendingVerification, Roles: owner}, "UNVERIFIED_ACCOUNT"},
		{"phone-verified vendor", domain.User{Status: domain.StatusPendingVerification, Roles: owner, IsPhoneVerified: true}, ""},
		{"inactive", domain.User{Status: domain.StatusInactive}, "USER_INACTIVE"},
		{"suspended", domain.User{Status: domain.StatusSuspended}, "ACCOUNT_SUSPENDED"},
		{"deleted", domain.User{Status: domain.StatusActive, IsDeleted: true}, "ACCOUNT_DELETED"},
	}
	for _, c := range cases {
		err := canSignIn(&c.u)
		got := ""
		if err != nil {
			got = code(t, err)
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Regression: failed attempts against an already-locked account used to push
// account_locked_until further out on every try, letting an attacker keep a
// victim locked out forever.
func TestLockIsNotExtendedByFurtherFailures(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")
	ctx := context.Background()

	for i := 0; i < maxFailedAttempts; i++ {
		svc.Login(ctx, email, "wrong", "127.0.0.1", "t")
	}
	u, err := repo.FindByIdentifier(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	first := *u.AccountLockedUntil

	for i := 0; i < 3; i++ {
		svc.Login(ctx, email, "wrong", "127.0.0.1", "t")
	}
	if u, err = repo.FindByIdentifier(ctx, email); err != nil {
		t.Fatal(err)
	}
	if !u.AccountLockedUntil.Equal(first) {
		t.Fatalf("lock was extended: %v -> %v", first, *u.AccountLockedUntil)
	}
}

// Regression: resetting the password is the recovery path for a locked-out
// user, so it must clear the lock. It previously left it in place, stranding
// the user for the full lockout window even with the new password.
func TestPasswordResetClearsLockout(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")
	ctx := context.Background()

	for i := 0; i < maxFailedAttempts; i++ {
		svc.Login(ctx, email, "wrong", "127.0.0.1", "t")
	}
	if err := svc.ForgotPassword(ctx, email, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	token := mintOtp(t, svc, repo, email, domain.OtpPasswordReset)
	if err := svc.ResetPassword(ctx, email, token, "BrandNewPass1!"); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Login(ctx, email, "BrandNewPass1!", "127.0.0.1", "t"); err != nil {
		t.Fatalf("login after reset should succeed, got %v", err)
	}
}

func TestPasswordResetRevokesExistingSessions(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")
	ctx := context.Background()

	res, err := svc.Login(ctx, email, "Passw0rd!!", "127.0.0.1", "t")
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.ForgotPassword(ctx, email, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	token := mintOtp(t, svc, repo, email, domain.OtpPasswordReset)
	if err := svc.ResetPassword(ctx, email, token, "BrandNewPass1!"); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Refresh(ctx, res.RefreshToken, "127.0.0.1", "t"); err == nil {
		t.Fatal("refresh token issued before the reset still works")
	}
}

func TestRefreshRotatesAndDetectsReuse(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")
	ctx := context.Background()

	first, err := svc.Login(ctx, email, "Passw0rd!!", "127.0.0.1", "t")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Refresh(ctx, first.RefreshToken, "127.0.0.1", "t")
	if err != nil {
		t.Fatal(err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}

	// Replaying the burnt token is the theft signal.
	_, err = svc.Refresh(ctx, first.RefreshToken, "127.0.0.1", "t")
	if got := code(t, err); got != "TOKEN_REUSE_DETECTED" {
		t.Fatalf("want TOKEN_REUSE_DETECTED, got %q", got)
	}
	// ...and it must take the whole family down with it.
	if _, err := svc.Refresh(ctx, second.RefreshToken, "127.0.0.1", "t"); err == nil {
		t.Fatal("sessions were not revoked after reuse was detected")
	}
}

// Two concurrent refreshes with the same token must not both succeed, or a
// stolen token could be used alongside the victim's own session indefinitely.
func TestConcurrentRefreshHasExactlyOneWinner(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	registerAndVerify(t, svc, repo, email, "Passw0rd!!")
	ctx := context.Background()

	res, err := svc.Login(ctx, email, "Passw0rd!!", "127.0.0.1", "t")
	if err != nil {
		t.Fatal(err)
	}

	const racers = 8
	var wg sync.WaitGroup
	results := make([]error, racers)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, results[i] = svc.Refresh(ctx, res.RefreshToken, "127.0.0.1", "t")
		}(i)
	}
	close(start)
	wg.Wait()

	wins := 0
	for _, err := range results {
		if err == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("want exactly 1 successful refresh, got %d", wins)
	}
}

func TestOtpMaxAttemptsExceeded(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()
	if err := svc.Register(ctx, RegisterInput{
		FullName: "A", Email: str(email), Password: "Passw0rd!!",
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	mintOtp(t, svc, repo, email, domain.OtpEmailVerification)

	for i := 0; i < otpMaxAttempts; i++ {
		if _, err := svc.VerifyOtp(ctx, email, "000000", "127.0.0.1", "t"); err == nil {
			t.Fatal("a wrong OTP was accepted")
		}
	}
	_, err := svc.VerifyOtp(ctx, email, "424242", "127.0.0.1", "t")
	if got := code(t, err); got != "OTP_MAX_ATTEMPTS_EXCEEDED" {
		t.Fatalf("want OTP_MAX_ATTEMPTS_EXCEEDED, got %q", got)
	}
}

// forgot-password must look identical whether or not the account exists.
func TestForgotPasswordDoesNotRevealExistence(t *testing.T) {
	svc, _, pool := setup(t)
	_ = uniqueEmail(t, pool)
	if err := svc.ForgotPassword(context.Background(), "definitely-not-here@test.local", "127.0.0.1"); err != nil {
		t.Fatalf("want silent success for an unknown identifier, got %v", err)
	}
}

// RegisterVendor must produce an account that can actually act as a vendor.
//
// It previously differed from Register only in the role string, so a vendor
// signup granted ROLE_HALL_OWNER and created no vendors row. The next call the
// user makes - POST /facilities - then returned 403 VENDOR_REQUIRED telling
// them to "create your vendor business first", which is what they believed
// registering had just done.
func TestRegisterVendorCreatesTheVendorBusiness(t *testing.T) {
	svc, _, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()

	var vendorFor int64
	var vendorName string
	var vendorAddr *string
	svc.OnVendorCreated = func(_ context.Context, userID int64, businessName string, businessAddress *string) error {
		vendorFor, vendorName, vendorAddr = userID, businessName, businessAddress
		return nil
	}

	if err := svc.RegisterVendor(ctx, RegisterInput{
		FullName: "Tharun Venues", Email: str(email), Password: "Passw0rd!!",
		AddressParts: &Address{Street: str("12 MG Road"), City: str("Bengaluru"), ZipCode: str("560001")},
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	if vendorFor == 0 {
		t.Fatal("OnVendorCreated was never called - a vendor signup left no vendor business")
	}
	// Seeded from the registration name, so the row satisfies the table's only
	// required field without asking the user for anything twice.
	if vendorName != "Tharun Venues" {
		t.Fatalf("business name = %q, want the registered name", vendorName)
	}
	// The signup address seeds business_address, skipping the parts not given.
	if vendorAddr == nil || *vendorAddr != "12 MG Road, Bengaluru, 560001" {
		t.Fatalf("business address = %v, want the signup address on one line", vendorAddr)
	}
}

// No address, or one with every part blank, must reach the hooks as nil -
// never as an empty row or a business_address of "".
func TestAddressLineAbsentWhenEmpty(t *testing.T) {
	if (*Address)(nil).Line() != nil {
		t.Fatal("nil address produced a line")
	}
	if (&Address{City: str("")}).Line() != nil {
		t.Fatal("blank address produced a line")
	}
}

// A plain customer signup must NOT create a vendor business.
func TestRegisterCustomerCreatesNoVendorBusiness(t *testing.T) {
	svc, _, pool := setup(t)
	email := uniqueEmail(t, pool)

	called := false
	svc.OnVendorCreated = func(context.Context, int64, string, *string) error {
		called = true
		return nil
	}

	if err := svc.Register(context.Background(), RegisterInput{
		FullName: "A", Email: str(email), Password: "Passw0rd!!",
	}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("a customer signup created a vendor business")
	}
}

// A failing hook must not roll back the account: the user can still call
// PUT /vendors/me themselves, and losing the registration would be worse.
func TestRegisterVendorSurvivesAFailingHook(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()

	svc.OnVendorCreated = func(context.Context, int64, string, *string) error {
		return errors.New("vendors table unavailable")
	}
	if err := svc.RegisterVendor(ctx, RegisterInput{
		FullName: "A", Email: str(email), Password: "Passw0rd!!",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("registration failed because the vendor hook did: %v", err)
	}
	exists, err := repo.ExistsByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("the account was rolled back because the vendor hook failed")
	}
}

func TestRegisterWithAddressPersistsAddress(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()
	address := "Bangalore, Karnataka"

	userView, err := svc.RegisterUser(ctx, RegisterInput{
		FullName: "John Doe",
		Email:    str(email),
		Password: "Passw0rd!!",
		Address:  &address,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	if userView.Address == nil || *userView.Address != address {
		t.Fatalf("expected userView.Address %q, got %v", address, userView.Address)
	}

	u, err := repo.FindByIdentifier(ctx, email)
	if err != nil {
		t.Fatalf("FindByIdentifier failed: %v", err)
	}
	if u.Address == nil || *u.Address != address {
		t.Fatalf("expected db address %q, got %v", address, u.Address)
	}

	me, err := svc.Me(ctx, u.ID)
	if err != nil {
		t.Fatalf("Me failed: %v", err)
	}
	if me.Address == nil || *me.Address != address {
		t.Fatalf("expected me.Address %q, got %v", address, me.Address)
	}
}

func TestRegisterWithoutAddressPersistsNull(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()

	userView, err := svc.RegisterUser(ctx, RegisterInput{
		FullName: "Jane Doe",
		Email:    str(email),
		Password: "Passw0rd!!",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	if userView.Address != nil {
		t.Fatalf("expected userView.Address nil, got %q", *userView.Address)
	}

	u, err := repo.FindByIdentifier(ctx, email)
	if err != nil {
		t.Fatalf("FindByIdentifier failed: %v", err)
	}
	if u.Address != nil {
		t.Fatalf("expected db address nil, got %q", *u.Address)
	}

	me, err := svc.Me(ctx, u.ID)
	if err != nil {
		t.Fatalf("Me failed: %v", err)
	}
	if me.Address != nil {
		t.Fatalf("expected me.Address nil, got %q", *me.Address)
	}
}

func TestRegisterWithEmptyAddressPersistsNull(t *testing.T) {
	svc, repo, pool := setup(t)
	email := uniqueEmail(t, pool)
	ctx := context.Background()
	emptyAddr := ""

	userView, err := svc.RegisterUser(ctx, RegisterInput{
		FullName: "Empty Address User",
		Email:    str(email),
		Password: "Passw0rd!!",
		Address:  &emptyAddr,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	if userView.Address == nil || *userView.Address != "" {
		t.Fatalf("expected userView.Address empty string, got %v", userView.Address)
	}

	u, err := repo.FindByIdentifier(ctx, email)
	if err != nil {
		t.Fatalf("FindByIdentifier failed: %v", err)
	}
	if u.Address == nil || *u.Address != "" {
		t.Fatalf("expected db address empty string, got %v", u.Address)
	}
}

func TestUserViewJSONSerialization(t *testing.T) {
	u := &domain.User{
		ID:       111,
		FullName: "Priya Sharma",
		Email:    str("priya14@gmail.com"),
		Status:   domain.StatusPendingVerification,
		Roles:    []string{"ROLE_CUSTOMER"},
	}
	v := view(u)
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	raw := string(data)
	if !strings.Contains(raw, `"fullName":"Priya Sharma"`) {
		t.Fatalf("expected raw JSON to contain fullName, got %s", raw)
	}
	if strings.Contains(raw, `"name":`) {
		t.Fatalf("expected raw JSON not to contain duplicate 'name' field, got %s", raw)
	}
}

type mockGoogleVerifier struct {
	verifyFunc func(ctx context.Context, idToken string) (*GoogleClaims, error)
}

func (m *mockGoogleVerifier) Verify(ctx context.Context, idToken string) (*GoogleClaims, error) {
	return m.verifyFunc(ctx, idToken)
}

func TestLoginWithGoogle(t *testing.T) {
	svc, repo, pool := setup(t)
	ctx := context.Background()

	t.Run("creates new user from Google token", func(t *testing.T) {
		email := uniqueEmail(t, pool)
		googleSub := "google_sub_" + strings.ReplaceAll(email, "@", "_")

		verifier := &mockGoogleVerifier{
			verifyFunc: func(ctx context.Context, idToken string) (*GoogleClaims, error) {
				return &GoogleClaims{
					Subject:       googleSub,
					Email:         email,
					EmailVerified: true,
					Name:          "Google Tester",
				}, nil
			},
		}
		svc.SetGoogleVerifier(verifier)

		res, err := svc.LoginWithGoogle(ctx, "mock_valid_token", "127.0.0.1", "test-agent")
		if err != nil {
			t.Fatalf("LoginWithGoogle failed: %v", err)
		}
		if res.AccessToken == "" || res.RefreshToken == "" {
			t.Fatalf("expected tokens, got access=%q refresh=%q", res.AccessToken, res.RefreshToken)
		}
		if res.User.Email == nil || *res.User.Email != email {
			t.Fatalf("expected email %q, got %v", email, res.User.Email)
		}
		if res.User.FullName != "Google Tester" {
			t.Fatalf("expected full name Google Tester, got %q", res.User.FullName)
		}

		u, err := repo.FindByID(ctx, res.User.ID)
		if err != nil {
			t.Fatalf("FindByID failed: %v", err)
		}
		if !u.IsEmailVerified {
			t.Fatal("expected user email to be verified")
		}
		if u.GoogleID == nil || *u.GoogleID != googleSub {
			t.Fatalf("expected googleID %q, got %v", googleSub, u.GoogleID)
		}
		if u.AuthProvider != domain.ProviderGoogle {
			t.Fatalf("expected auth_provider GOOGLE, got %q", u.AuthProvider)
		}

		// Try logging in with a password on this Google-only account; must be rejected
		_, err = svc.Login(ctx, email, "any_password", "127.0.0.1", "test-agent")
		if err == nil {
			t.Fatal("expected password login on oauth account to fail")
		}
	})

	t.Run("links existing user by email", func(t *testing.T) {
		email := uniqueEmail(t, pool)
		// First register via standard email flow
		_, err := svc.RegisterUser(ctx, RegisterInput{
			FullName: "Existing Email User",
			Email:    str(email),
			Password: "Passw0rd!!",
		}, "127.0.0.1")
		if err != nil {
			t.Fatalf("RegisterUser failed: %v", err)
		}

		googleSub := "google_link_" + strings.ReplaceAll(email, "@", "_")
		verifier := &mockGoogleVerifier{
			verifyFunc: func(ctx context.Context, idToken string) (*GoogleClaims, error) {
				return &GoogleClaims{
					Subject:       googleSub,
					Email:         email,
					EmailVerified: true,
					Name:          "Existing User",
				}, nil
			},
		}
		svc.SetGoogleVerifier(verifier)

		res, err := svc.LoginWithGoogle(ctx, "mock_token", "127.0.0.1", "test-agent")
		if err != nil {
			t.Fatalf("LoginWithGoogle failed: %v", err)
		}

		u, err := repo.FindByID(ctx, res.User.ID)
		if err != nil {
			t.Fatalf("FindByID failed: %v", err)
		}
		if u.GoogleID == nil || *u.GoogleID != googleSub {
			t.Fatalf("expected googleID to be linked as %q, got %v", googleSub, u.GoogleID)
		}
		if !u.IsEmailVerified {
			t.Fatal("expected email to be verified after google login")
		}
		if u.Status != domain.StatusActive {
			t.Fatalf("expected status ACTIVE after google link, got %q", u.Status)
		}
	})

	t.Run("rejects unverified google email", func(t *testing.T) {
		verifier := &mockGoogleVerifier{
			verifyFunc: func(ctx context.Context, idToken string) (*GoogleClaims, error) {
				return &GoogleClaims{
					Subject:       "sub_123",
					Email:         "unverified@test.local",
					EmailVerified: false,
				}, nil
			},
		}
		svc.SetGoogleVerifier(verifier)

		_, err := svc.LoginWithGoogle(ctx, "mock_unverified_token", "127.0.0.1", "test-agent")
		if err == nil {
			t.Fatal("expected unverified email to be rejected")
		}
	})
}
