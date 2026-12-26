package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/api/idtoken"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
)

const (
	bcryptCost         = 12 // matches the Java BCryptPasswordEncoder(12)
	maxFailedAttempts  = 5
	lockoutDuration    = 15 * time.Minute
	invalidCredentials = "Invalid credentials"
)

// decoyHash is compared against on the user-not-found login path so that path
// costs the same bcrypt work as a real one. Without it, "no such user" returns
// in microseconds while "wrong password" takes ~100ms, and that timing gap alone
// tells an attacker which identifiers are registered.
var decoyHash []byte

func init() {
	decoyHash, _ = bcrypt.GenerateFromPassword([]byte("decoy-password"), bcryptCost)
}

type GoogleClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
	GivenName     string
	FamilyName    string
}

type GoogleVerifier interface {
	Verify(ctx context.Context, idToken string) (*GoogleClaims, error)
}

type defaultGoogleVerifier struct {
	clientID string
}

func NewGoogleVerifier(clientID string) GoogleVerifier {
	return &defaultGoogleVerifier{clientID: clientID}
}

func (v *defaultGoogleVerifier) Verify(ctx context.Context, tokenString string) (*GoogleClaims, error) {
	payload, err := idtoken.Validate(ctx, tokenString, v.clientID)
	if err != nil {
		return nil, err
	}
	claims := &GoogleClaims{
		Subject: payload.Subject,
	}
	if email, ok := payload.Claims["email"].(string); ok {
		claims.Email = email
	}
	if verified, ok := payload.Claims["email_verified"].(bool); ok {
		claims.EmailVerified = verified
	}
	if name, ok := payload.Claims["name"].(string); ok {
		claims.Name = name
	}
	if pic, ok := payload.Claims["picture"].(string); ok {
		claims.Picture = pic
	}
	if gn, ok := payload.Claims["given_name"].(string); ok {
		claims.GivenName = gn
	}
	if fn, ok := payload.Claims["family_name"].(string); ok {
		claims.FamilyName = fn
	}
	return claims, nil
}

type PortalUserStore interface {
	FindByEmail(ctx context.Context, email string) (*domain.User, error)
	FindByID(ctx context.Context, id int64) (*domain.User, error)
	ClearExpiredLock(ctx context.Context, userID int64) error
	RecordFailedAttempt(ctx context.Context, identifier, ip, reason string, maxAttempts int, lockFor time.Duration) error
	RecordSuccessfulAttempt(ctx context.Context, identifier, ip string) error
	RecordPortalDeniedAttempt(ctx context.Context, identifier, ip, reason string) error
}

type PortalTokenIssuer interface {
	Issue(ctx context.Context, u *domain.User, ip, device string) (access, refresh string, err error)
}

type AuthService struct {
	repo        *repository.Repo
	portalUsers PortalUserStore
	otp         *OtpService
	tokens      *TokenService
	tokenIssuer PortalTokenIssuer
	rbac        RBACStore
	resetURL    string

	googleVerifier GoogleVerifier

	// OnUserCreated creates the matching user_profiles row, plus an addresses
	// row when the signup gave one (addr is nil otherwise). A func rather than a
	// package dependency so auth does not import the user module.
	OnUserCreated func(ctx context.Context, userID int64, firstName string, lastName *string, addr *Address) error

	// OnVendorCreated creates the vendors row behind a vendor signup. Without
	// it /auth/register/vendor produced an account that could not act as a
	// vendor: it granted ROLE_HALL_OWNER but left no vendors row, so the very
	// next call - POST /facilities - returned 403 VENDOR_REQUIRED telling the
	// user to "create your vendor business first", which is exactly what they
	// believed registering had done.
	//
	// businessAddress is the signup address on one line, nil when none was given.
	OnVendorCreated func(ctx context.Context, userID int64, businessName string, businessAddress *string) error
}

func (s *AuthService) SetGoogleVerifier(v GoogleVerifier) {
	s.googleVerifier = v
}

func NewAuthService(repo *repository.Repo, otp *OtpService, tokens *TokenService, resetURL string) *AuthService {
	s := &AuthService{repo: repo, otp: otp, tokens: tokens, resetURL: resetURL}
	if repo != nil {
		s.portalUsers = repo
		s.rbac = repo
	}
	if tokens != nil {
		s.tokenIssuer = tokens
	}
	return s
}

func (s *AuthService) SetRBAC(rbac RBACStore) {
	s.rbac = rbac
}

// SetPortalStores configures the user, token, and RBAC dependencies used by
// portal authentication.
func (s *AuthService) SetPortalStores(users PortalUserStore, issuer PortalTokenIssuer, rbac RBACStore) {
	s.portalUsers = users
	s.tokenIssuer = issuer
	s.rbac = rbac
}

type AuthResult struct {
	AccessToken  string   `json:"accessToken"`
	RefreshToken string   `json:"refreshToken"`
	User         UserView `json:"user"`
}

// PortalAuthResult is returned by POST /api/v1/auth/portal/login for Admin and
// Vendor accounts with resolved DB permission keys.
type PortalAuthResult struct {
	AccessToken  string                `json:"accessToken"`
	RefreshToken string                `json:"refreshToken"`
	Permissions  []string              `json:"permissions"`
	Vendor       *domain.VendorSummary `json:"vendor,omitempty"`
	User         UserView              `json:"user"`
}

// PortalAccessResult is returned by GET /api/v1/auth/me/access for live
// permission refreshes on active Admin or Vendor sessions.
type PortalAccessResult struct {
	Permissions []string              `json:"permissions"`
	Vendor      *domain.VendorSummary `json:"vendor,omitempty"`
	User        UserView              `json:"user"`
}

type UserView struct {
	ID          int64    `json:"id"`
	FullName    string   `json:"fullName"`
	Email       *string  `json:"email"`
	PhoneNumber *string  `json:"phoneNumber"`
	Address     *string  `json:"address"`
	Status      string   `json:"status"`
	Roles       []string `json:"roles"`
}

type RegisterInput struct {
	FullName    string
	Email       *string
	PhoneNumber *string
	Address     *string // one line, stored in users.address
	Password    string
	// AddressParts is the structured form, saved to the addresses table; its
	// joined line fills users.address when Address is nil. Nil means none given.
	AddressParts *Address
	AcceptTerms  *bool
}

// Address is the optional signup address, in the shape of the addresses table.
// Every part is optional: a signup form asking only for a city is still useful.
type Address struct {
	Street  *string `json:"street"`
	City    *string `json:"city"`
	State   *string `json:"state"`
	ZipCode *string `json:"zipCode"`
	Country *string `json:"country"`
}

// Line joins the parts that are present, for the free-text vendors.business_address.
func (a *Address) Line() *string {
	if a == nil {
		return nil
	}
	var parts []string
	for _, p := range []*string{a.Street, a.City, a.State, a.ZipCode, a.Country} {
		if p != nil && *p != "" {
			parts = append(parts, *p)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	line := strings.Join(parts, ", ")
	return &line
}

func (s *AuthService) Register(ctx context.Context, in RegisterInput, ip string) error {
	_, err := s.createAccount(ctx, in, ip, domain.RoleCustomer)
	return err
}

func (s *AuthService) RegisterVendor(ctx context.Context, in RegisterInput, ip string) error {
	_, err := s.createAccount(ctx, in, ip, domain.RoleHallOwner)
	return err
}

func (s *AuthService) RegisterUser(ctx context.Context, in RegisterInput, ip string) (*UserView, error) {
	u, err := s.createAccount(ctx, in, ip, domain.RoleCustomer)
	if err != nil {
		return nil, err
	}
	v := view(u)
	return &v, nil
}

func (s *AuthService) RegisterVendorUser(ctx context.Context, in RegisterInput, ip string) (*UserView, error) {
	u, err := s.createAccount(ctx, in, ip, domain.RoleHallOwner)
	if err != nil {
		return nil, err
	}
	v := view(u)
	return &v, nil
}

func (s *AuthService) createAccount(ctx context.Context, in RegisterInput, ip, role string) (*domain.User, error) {
	if in.Email != nil {
		exists, err := s.repo.ExistsByEmail(ctx, *in.Email)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, apperr.Conflict("EMAIL_EXISTS", "Email already exists")
		}
	}
	if in.PhoneNumber != nil {
		exists, err := s.repo.ExistsByPhone(ctx, *in.PhoneNumber)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, apperr.Conflict("PHONE_EXISTS", "Phone number already exists")
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
	if err != nil {
		return nil, err
	}

	line := in.Address
	if line == nil {
		line = in.AddressParts.Line()
	}
	u := &domain.User{
		FullName:     in.FullName,
		Email:        in.Email,
		PhoneNumber:  in.PhoneNumber,
		Address:      line,
		PasswordHash: string(hash),
		Status:       domain.StatusPendingVerification,
		Roles:        []string{role},
	}

	id, err := s.repo.CreateUser(ctx, u, role)
	if err != nil {
		if errors.Is(err, repository.ErrDuplicateEmail) {
			return nil, apperr.Conflict("EMAIL_EXISTS", "Email already exists")
		}
		if errors.Is(err, repository.ErrDuplicatePhone) {
			return nil, apperr.Conflict("PHONE_EXISTS", "Phone number already exists")
		}
		if errors.Is(err, repository.ErrDuplicateUser) {
			return nil, apperr.Conflict("ACCOUNT_EXISTS", "An account with these details already exists")
		}
		return nil, err
	}
	u.ID = id

	if in.AcceptTerms != nil && *in.AcceptTerms {
		if err := s.repo.RecordTermsAcceptance(ctx, id); err != nil {
			logger.Error("record terms acceptance on register", "userId", id, logger.Err(err))
		}
	}

	if s.OnUserCreated != nil {
		first, last := splitName(in.FullName)
		if err := s.OnUserCreated(ctx, id, first, last, in.AddressParts); err != nil {
			logger.Error("create profile", "userId", id, logger.Err(err))
		}
	}

	// A vendor signup gets its business straight away, seeded with the name
	// they registered under. business_name is the only field the table
	// requires. The signup address, if any, seeds business_address the same
	// way; PUT /api/v1/vendors/me remains how phone and KYC details are filled in.
	//
	// Best-effort like the profile above: a failed insert must not roll back a
	// created account. The user can still call PUT /vendors/me themselves.
	if role == domain.RoleHallOwner && s.OnVendorCreated != nil {
		if err := s.OnVendorCreated(ctx, id, in.FullName, line); err != nil {
			logger.Error("create vendor business", "userId", id, logger.Err(err))
		}
	}

	// Best-effort: a failed OTP send must not roll back a created account -
	// the user can always hit /otp/resend.
	if in.Email != nil {
		if _, err := s.otp.Generate(ctx, &id, *in.Email, domain.OtpEmailVerification, ip); err != nil {
			logger.Warn("email OTP not sent", "userId", id, logger.Err(err))
		}
	}
	if in.PhoneNumber != nil {
		if _, err := s.otp.Generate(ctx, &id, *in.PhoneNumber, domain.OtpPhoneVerification, ip); err != nil {
			logger.Warn("phone OTP not sent", "userId", id, logger.Err(err))
		}
	}
	return u, nil
}

// Login checks the password before any account state except the lock, so
// suspension and verification states are only learnable by someone who already
// proved they know the password.
func (s *AuthService) Login(ctx context.Context, identifier, password, ip, device string) (*AuthResult, error) {
	u, err := s.repo.FindByIdentifier(ctx, identifier)
	if errors.Is(err, repository.ErrNotFound) {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordFailure(ctx, identifier, ip, "User not found")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}
	if err != nil {
		return nil, err
	}

	// A lock is refused before the password is looked at, with the same 401 as
	// a wrong one. Checked after the password, it never slowed guessing - it
	// only told a distributed guesser, by a 423, exactly which guess was right.
	// The decoy compare keeps this path as slow as a real one.
	if u.AccountLockedUntil != nil && u.AccountLockedUntil.After(time.Now()) {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordFailure(ctx, identifier, ip, "Account locked")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if u.PasswordHash == "" {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordFailure(ctx, identifier, ip, "Password login not supported for OAuth account")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		s.recordFailure(ctx, identifier, ip, "Invalid password")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if u.AccountLockedUntil != nil {
		// Lock elapsed - clear it so the counter starts fresh.
		if err := s.repo.ClearExpiredLock(ctx, u.ID); err != nil {
			return nil, err
		}
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}

	if err := s.repo.RecordSuccessfulAttempt(ctx, identifier, ip); err != nil {
		return nil, err
	}
	return s.issue(ctx, u, ip, device)
}

<<<<<<< HEAD
// RecordTermsAcceptance persists explicit Terms & Conditions / Privacy Policy
// consent for an authenticated user (non-fatal audit update on login/signup).
func (s *AuthService) RecordTermsAcceptance(ctx context.Context, userID int64) {
	if userID <= 0 {
		return
	}
	if err := s.repo.RecordTermsAcceptance(ctx, userID); err != nil {
		logger.Error("record terms acceptance", "userId", userID, logger.Err(err))
=======
// PortalLogin authenticates Admin (ROLE_SUPER_ADMIN, ROLE_ADMIN, ROLE_STAFF)
// and Vendor (ROLE_HALL_OWNER) users by email and password, detects their role
// internally, and returns JWT tokens alongside resolved permission keys.
//
// Role validation runs strictly AFTER password verification so attackers cannot
// enumerate which emails belong to admins, vendors, or customers.
func (s *AuthService) PortalLogin(ctx context.Context, email, password, ip, device string) (*PortalAuthResult, error) {
	if s.portalUsers == nil || s.tokenIssuer == nil || s.rbac == nil {
		return nil, apperr.Internal("CONFIG_ERROR", "Portal authentication is not configured")
	}
	email = strings.TrimSpace(email)
	u, err := s.portalUsers.FindByEmail(ctx, email)
	if errors.Is(err, repository.ErrNotFound) {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordPortalFailure(ctx, email, ip, "User not found")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}
	if err != nil {
		return nil, err
	}

	if u.AccountLockedUntil != nil && u.AccountLockedUntil.After(time.Now()) {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordPortalFailure(ctx, email, ip, "Account locked")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if u.PasswordHash == "" {
		bcrypt.CompareHashAndPassword(decoyHash, []byte(password))
		s.recordPortalFailure(ctx, email, ip, "Password login not supported for OAuth account")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		s.recordPortalFailure(ctx, email, ip, "Invalid password")
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}

	if u.AccountLockedUntil != nil {
		if err := s.portalUsers.ClearExpiredLock(ctx, u.ID); err != nil {
			return nil, err
		}
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}

	effectiveRoles, isVendor, allowed := domain.ResolvePortalRoles(u.Roles)
	if !allowed {
		if logErr := s.portalUsers.RecordPortalDeniedAttempt(ctx, email, ip, "Role not allowed for portal"); logErr != nil {
			logger.Error("record portal denied attempt", logger.Err(logErr))
		}
		return nil, apperr.Forbidden("ROLE_NOT_ALLOWED", "Only Admin or Vendor accounts can access this portal")
	}

	perms, vendor, err := s.resolvePortalContext(ctx, u.ID, effectiveRoles, isVendor)
	if err != nil {
		return nil, err
	}

	if err := s.portalUsers.RecordSuccessfulAttempt(ctx, email, ip); err != nil {
		return nil, err
	}
	access, refresh, err := s.tokenIssuer.Issue(ctx, u, ip, device)
	if err != nil {
		return nil, err
	}
	return &PortalAuthResult{
		AccessToken:  access,
		RefreshToken: refresh,
		Permissions:  perms,
		Vendor:       vendor,
		User:         view(u),
	}, nil
}

// PortalAccess resolves the live permission keys (and vendor snapshot if
// applicable) for an already-authenticated Admin or Vendor session.
func (s *AuthService) PortalAccess(ctx context.Context, userID int64) (*PortalAccessResult, error) {
	if s.portalUsers == nil || s.rbac == nil {
		return nil, apperr.Internal("CONFIG_ERROR", "Portal authentication is not configured")
	}
	u, err := s.portalUsers.FindByID(ctx, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.Unauthorized("INVALID_TOKEN", "Invalid or expired token")
	}
	if err != nil {
		return nil, err
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}
	effectiveRoles, isVendor, allowed := domain.ResolvePortalRoles(u.Roles)
	if !allowed {
		return nil, apperr.Forbidden("ROLE_NOT_ALLOWED", "Only Admin or Vendor accounts can access this portal")
	}
	perms, vendor, err := s.resolvePortalContext(ctx, u.ID, effectiveRoles, isVendor)
	if err != nil {
		return nil, err
	}
	return &PortalAccessResult{
		Permissions: perms,
		Vendor:      vendor,
		User:        view(u),
	}, nil
}

func (s *AuthService) resolvePortalContext(ctx context.Context, userID int64, effectiveRoles []string, isVendor bool) ([]string, *domain.VendorSummary, error) {
	perms, err := s.rbac.PermissionsForRoles(ctx, effectiveRoles)
	if err != nil {
		return nil, nil, err
	}
	if perms == nil {
		perms = []string{}
	}
	var vendor *domain.VendorSummary
	if isVendor {
		vendor, err = s.rbac.FindVendorSummaryByUserID(ctx, userID)
		if err != nil {
			return nil, nil, err
		}
	}
	return perms, vendor, nil
}

func (s *AuthService) recordPortalFailure(ctx context.Context, identifier, ip, reason string) {
	if err := s.portalUsers.RecordFailedAttempt(ctx, identifier, ip, reason, maxFailedAttempts, lockoutDuration); err != nil {
		logger.Error("record failed login attempt", logger.Err(err))
>>>>>>> 427dcd19b6ce58c3d6b17745a51404cc8b168d51
	}
}

// LoginWithGoogle validates an OpenID Connect Google ID Token, links or creates
// the user account with ROLE_CUSTOMER, and issues access & refresh tokens.
func (s *AuthService) LoginWithGoogle(ctx context.Context, idToken, ip, device string) (*AuthResult, error) {
	if s.googleVerifier == nil {
		return nil, apperr.Internal("CONFIG_ERROR", "Google authentication is not configured")
	}
	claims, err := s.googleVerifier.Verify(ctx, idToken)
	if err != nil {
		logger.Warn("google id token verification failed", logger.Err(err))
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", "Google authentication failed. Please try again.")
	}
	claims.Subject = strings.TrimSpace(claims.Subject)
	claims.Email = strings.ToLower(strings.TrimSpace(claims.Email))
	if claims.Subject == "" {
		return nil, apperr.BadRequest("INVALID_TOKEN", "Google profile did not contain a valid subject")
	}
	if claims.Email == "" {
		return nil, apperr.BadRequest("INVALID_TOKEN", "Google profile did not contain an email address")
	}
	if !claims.EmailVerified {
		return nil, apperr.BadRequest("UNVERIFIED_EMAIL", "Google email is not verified")
	}

	// 1. Try finding user by google_id
	u, err := s.repo.FindByGoogleID(ctx, claims.Subject)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	// 2. If not found by google_id, try finding by email
	if u == nil {
		u, err = s.repo.FindByIdentifier(ctx, claims.Email)
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return nil, err
		}
		if u != nil {
			// Check deletion, suspension, inactive, and lock state BEFORE linking google_id.
			if u.IsDeleted {
				return nil, apperr.Forbidden("ACCOUNT_DELETED", "Account has been deleted")
			}
			if u.Status == domain.StatusSuspended {
				return nil, apperr.Forbidden("ACCOUNT_SUSPENDED", "Account is suspended")
			}
			if u.Status == domain.StatusInactive {
				return nil, apperr.Forbidden("USER_INACTIVE", "User account is inactive or disabled")
			}
			if u.AccountLockedUntil != nil && u.AccountLockedUntil.After(time.Now()) {
				return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
			}
			// Found existing user by email: link google_id and strip unverified password to stop pre-hijack.
			if err := s.repo.LinkGoogleAccount(ctx, u.ID, claims.Subject); err != nil {
				return nil, err
			}
			u.GoogleID = &claims.Subject
			u.IsEmailVerified = true
			if u.Status == domain.StatusPendingVerification {
				u.PasswordHash = ""
				u.Status = domain.StatusActive
			}
		}
	}

	// 3. If user still does not exist, create a new one
	if u == nil {
		fullName := strings.TrimSpace(claims.Name)
		if fullName == "" {
			parts := strings.Split(claims.Email, "@")
			fullName = parts[0]
		}
		if r := []rune(fullName); len(r) > 100 {
			fullName = string(r[:100])
		}
		id, err := s.repo.CreateGoogleUser(ctx, fullName, claims.Email, claims.Subject)
		if err != nil {
			return nil, err
		}
		u, err = s.repo.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}

		if s.OnUserCreated != nil {
			first, last := splitName(fullName)
			if err := s.OnUserCreated(ctx, id, first, last, nil); err != nil {
				logger.Error("google user post-create hook", "userId", id, logger.Err(err))
			}
		}
	}

	if u.AccountLockedUntil != nil && u.AccountLockedUntil.After(time.Now()) {
		return nil, apperr.Unauthorized("INVALID_CREDENTIALS", invalidCredentials)
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}

	if err := s.repo.RecordSuccessfulAttempt(ctx, claims.Email, ip); err != nil {
		return nil, err
	}

	return s.issue(ctx, u, ip, device)
}

// canSignIn is the one account-state gate for issuing a session from a
// password or a refresh token. Login and Refresh used to carry their own copies
// and drifted: an INACTIVE user could log in, then was signed out at the first
// refresh - the worst of both behaviours.
//
// Verification gates vendors, not customers. A customer who signed up and has
// not yet opened the OTP mail should still be able to browse and book; locking
// them out of an account they just created is the surest way to lose them. A
// vendor's listing carries a contact real customers will rely on, so it is
// confirmed first. The status is left as PENDING_VERIFICATION rather than
// flipped to ACTIVE, so "never verified" stays visible to ops.
func canSignIn(u *domain.User) error {
	switch {
	case u.IsDeleted:
		return apperr.Forbidden("ACCOUNT_DELETED", "Account has been deleted")
	case u.Status == domain.StatusSuspended:
		return apperr.Forbidden("ACCOUNT_SUSPENDED", "Account is suspended")
	case u.Status == domain.StatusPendingVerification:
		if u.HasRole(domain.RoleHallOwner) && !u.IsVerified() {
			return apperr.Forbidden("UNVERIFIED_ACCOUNT",
				"Verify your email or phone to access your vendor account")
		}
		return nil
	case u.Status == domain.StatusActive:
		return nil
	default: // INACTIVE, or a status added later: closed until someone opens it
		return apperr.Forbidden("USER_INACTIVE", "User account is inactive or disabled")
	}
}

func (s *AuthService) recordFailure(ctx context.Context, identifier, ip, reason string) {
	if err := s.repo.RecordFailedAttempt(ctx, identifier, ip, reason, maxFailedAttempts, lockoutDuration); err != nil {
		logger.Error("record failed login attempt", logger.Err(err))
	}
}

// VerifyOtp verifies an email or phone code and auto-logs the user in, matching
// the Java /register/verify-email behaviour.
func (s *AuthService) VerifyOtp(ctx context.Context, target, code, ip, device string) (*AuthResult, error) {
	isEmail := strings.Contains(target, "@")
	otpType := domain.OtpPhoneVerification
	if isEmail {
		otpType = domain.OtpEmailVerification
	}

	u, err := s.repo.FindByIdentifier(ctx, target)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.BadRequest("USER_NOT_FOUND", "No account for that target")
	}
	if err != nil {
		return nil, err
	}
	if u.IsDeleted {
		return nil, apperr.Forbidden("ACCOUNT_DELETED", "Account has been deleted")
	}
	if u.Status == domain.StatusSuspended {
		return nil, apperr.Forbidden("ACCOUNT_SUSPENDED", "Account is suspended")
	}
	if u.Status == domain.StatusInactive {
		return nil, apperr.Forbidden("USER_INACTIVE", "User account is inactive or disabled")
	}

	if err := s.otp.Verify(ctx, target, otpType, code); err != nil {
		return nil, err
	}

	if err := s.repo.MarkVerified(ctx, u.ID, isEmail); err != nil {
		return nil, err
	}
	// Re-read so the response carries the post-verification status.
	if u, err = s.repo.FindByID(ctx, u.ID); err != nil {
		return nil, err
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}
	return s.issue(ctx, u, ip, device)
}

// ResendOtp rejects password reset OTP requests and inactive/suspended/deleted accounts.
func (s *AuthService) ResendOtp(ctx context.Context, target string, t domain.OtpType, ip string) error {
	if t == domain.OtpPasswordReset {
		return apperr.BadRequest("INVALID_OTP_TYPE", "Password reset links cannot be resent via /otp/resend")
	}
	u, err := s.repo.FindByIdentifier(ctx, target)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if u.IsDeleted {
		return apperr.Forbidden("ACCOUNT_DELETED", "Account has been deleted")
	}
	if u.Status == domain.StatusSuspended {
		return apperr.Forbidden("ACCOUNT_SUSPENDED", "Account is suspended")
	}
	if u.Status == domain.StatusInactive {
		return apperr.Forbidden("USER_INACTIVE", "User account is inactive or disabled")
	}
	_, err = s.otp.Generate(ctx, &u.ID, target, t, ip)
	return err
}

func (s *AuthService) Refresh(ctx context.Context, raw, ip, device string) (*AuthResult, error) {
	access, refresh, u, err := s.tokens.RotateAndIssue(ctx, raw, ip, device, func(ctx context.Context, userID int64) (*domain.User, error) {
		u, err := s.repo.FindByID(ctx, userID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apperr.Unauthorized("INVALID_REFRESH_TOKEN", "Invalid refresh token")
		}
		if err != nil {
			return nil, err
		}
		if err := canSignIn(u); err != nil {
			return nil, err
		}
		return u, nil
	})
	if err != nil {
		return nil, err
	}
	return &AuthResult{AccessToken: access, RefreshToken: refresh, User: view(u)}, nil
}

func (s *AuthService) Logout(ctx context.Context, raw string) error {
	return s.tokens.Revoke(ctx, raw)
}

func (s *AuthService) LogoutAllDevices(ctx context.Context, userID int64) error {
	return s.tokens.RevokeAll(ctx, userID)
}

// ForgotPassword always reports success to the caller; only a real account
// actually gets a link, so this cannot be used to enumerate identifiers.
func (s *AuthService) ForgotPassword(ctx context.Context, identifier, ip string) error {
	u, err := s.repo.FindByIdentifier(ctx, identifier)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if u.IsDeleted || u.Status == domain.StatusSuspended || u.Status == domain.StatusInactive {
		return nil
	}
	token, err := s.otp.GenerateResetToken(ctx, &u.ID, identifier, ip)
	if err != nil {
		// Cooldown/limit errors must not leak either - the caller still sees success.
		logger.Warn("password reset token not issued", "identifier", identifier, logger.Err(err))
		return nil
	}
	link := fmt.Sprintf("%s?identifier=%s&token=%s", s.resetURL, url.QueryEscape(identifier), token)
	// The link is a password reset for this account: anyone who can read the
	// log could take it over. Logged only under the same dev switch as OTPs.
	if s.otp.LogCodes {
		logger.Warn("password reset link logged (LOG_OTP_CODES=true)", "identifier", identifier, "link", link)
	}
	s.otp.deliver(ctx, identifier, "Reset your password",
		fmt.Sprintf("Use this link to reset your password. It expires in %d minutes and works once. "+
			"If you did not ask for it, ignore this message.\n\n%s", int(otpExpiry.Minutes()), link))
	return nil
}

// ResetPassword collapses every failure into one generic error: which of
// expired/used/not-found applies is information an attacker should not get.
func (s *AuthService) ResetPassword(ctx context.Context, identifier, token, newPassword string) error {
	invalid := apperr.BadRequest("INVALID_RESET_TOKEN", "Invalid or expired reset link")

	if err := s.otp.Verify(ctx, identifier, domain.OtpPasswordReset, token); err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			return invalid
		}
		return err
	}
	u, err := s.repo.FindByIdentifier(ctx, identifier)
	if errors.Is(err, repository.ErrNotFound) {
		return invalid
	}
	if err != nil {
		return err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcryptCost)
	if err != nil {
		return err
	}
	if err := s.repo.UpdatePassword(ctx, u.ID, string(hash)); err != nil {
		return err
	}
	// A password reset ends every existing session, not just future logins.
	return s.tokens.RevokeAll(ctx, u.ID)
}

func (s *AuthService) Me(ctx context.Context, userID int64) (*UserView, error) {
	u, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := canSignIn(u); err != nil {
		return nil, err
	}
	v := view(u)
	return &v, nil
}

func (s *AuthService) issue(ctx context.Context, u *domain.User, ip, device string) (*AuthResult, error) {
	access, refresh, err := s.tokens.Issue(ctx, u, ip, device)
	if err != nil {
		return nil, err
	}
	return &AuthResult{AccessToken: access, RefreshToken: refresh, User: view(u)}, nil
}

func view(u *domain.User) UserView {
	roles := u.Roles
	if roles == nil {
		roles = []string{}
	}
	return UserView{
		ID:          u.ID,
		FullName:    u.FullName,
		Email:       u.Email,
		PhoneNumber: u.PhoneNumber,
		Address:     u.Address,
		Status:      string(u.Status),
		Roles:       roles,
	}
}

// splitName splits the single fullName field on the first space so the profile
// row starts with a sensible first/last name rather than everything in first.
func splitName(fullName string) (string, *string) {
	trimmed := strings.TrimSpace(fullName)
	first, rest, found := strings.Cut(trimmed, " ")
	if !found {
		return trimmed, nil
	}
	rest = strings.TrimSpace(rest)
	return first, &rest
}
