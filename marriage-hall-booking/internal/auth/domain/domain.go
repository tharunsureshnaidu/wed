package domain

import "time"

type UserStatus string

const (
	StatusActive              UserStatus = "ACTIVE"
	StatusInactive            UserStatus = "INACTIVE"
	StatusSuspended           UserStatus = "SUSPENDED"
	StatusPendingVerification UserStatus = "PENDING_VERIFICATION"
)

type OtpType string

const (
	OtpEmailVerification OtpType = "EMAIL_VERIFICATION"
	OtpPhoneVerification OtpType = "PHONE_VERIFICATION"
	OtpPhoneChange       OtpType = "PHONE_CHANGE"
	OtpPasswordReset     OtpType = "PASSWORD_RESET"
	OtpLogin2FA          OtpType = "LOGIN_2FA"
)

func (t OtpType) Valid() bool {
	switch t {
	case OtpEmailVerification, OtpPhoneVerification, OtpPasswordReset, OtpLogin2FA:
		return true
	}
	return false
}

const (
	RoleCustomer   = "ROLE_CUSTOMER"
	RoleHallOwner  = "ROLE_HALL_OWNER"
	RoleAdmin      = "ROLE_ADMIN"
	RoleStaff      = "ROLE_STAFF"
	RoleSuperAdmin = "ROLE_SUPER_ADMIN"
)

const (
	ProviderLocal  = "LOCAL"
	ProviderGoogle = "GOOGLE"
)

type User struct {
	ID                  int64
	FullName            string
	Email               *string
	PhoneNumber         *string
	Address             *string
	PasswordHash        string
	IsEmailVerified     bool
	IsPhoneVerified     bool
	Status              UserStatus
	FailedLoginAttempts int
	AccountLockedUntil  *time.Time
	LastLoginAt         *time.Time
	IsDeleted           bool
	Roles               []string
	AuthProvider        string
	GoogleID            *string
}

// Username is the JWT subject: email if present, else phone. Mirrors the Java
// UserDetails principal so tokens issued by either service mean the same thing.
func (u *User) Username() string {
	if u.Email != nil && *u.Email != "" {
		return *u.Email
	}
	if u.PhoneNumber != nil {
		return *u.PhoneNumber
	}
	return ""
}

func (u *User) PrimaryRole() string {
	if len(u.Roles) == 0 {
		return RoleCustomer
	}
	return u.Roles[0]
}

// HasRole reports whether the account holds a role.
func (u *User) HasRole(name string) bool {
	for _, r := range u.AllRoles() {
		if r == name {
			return true
		}
	}
	return false
}

// IsVerified is true once either contact has been confirmed. Either, not both:
// a vendor who registered by phone has no email to verify, and requiring both
// would lock them out of their own listing forever.
func (u *User) IsVerified() bool {
	return u.IsEmailVerified || u.IsPhoneVerified
}

// AllRoles is what goes into the token. A user with no roles still gets
// ROLE_CUSTOMER so authorization always has something concrete to check.
func (u *User) AllRoles() []string {
	if len(u.Roles) == 0 {
		return []string{RoleCustomer}
	}
	return u.Roles
}

type Otp struct {
	ID           int64
	UserID       *int64
	OtpCode      string // SHA-256 hash, never the raw code
	OtpType      OtpType
	Target       string
	ExpiresAt    time.Time
	Verified     bool
	AttemptCount int
	CreatedAt    time.Time
}

type RefreshToken struct {
	ID        int64
	UserID    int64
	TokenHash string
	ExpiresAt time.Time
	Revoked   bool
}
