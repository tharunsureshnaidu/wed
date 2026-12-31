package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
)

func clampRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func normOtpTarget(target string) string {
	return strings.ToLower(strings.TrimSpace(target))
}

// --- OTP ---

func (r *Repo) LatestOtp(ctx context.Context, target string, t domain.OtpType) (*domain.Otp, error) {
	norm := normOtpTarget(target)
	var o domain.Otp
	err := r.db.QueryRow(ctx,
		`SELECT id, user_id, otp_code, otp_type, target, expires_at, verified, attempt_count, created_at
		 FROM otp_verification WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2
		 ORDER BY id DESC LIMIT 1`, norm, t).
		Scan(&o.ID, &o.UserID, &o.OtpCode, &o.OtpType, &o.Target,
			&o.ExpiresAt, &o.Verified, &o.AttemptCount, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &o, err
}

// LatestOtpForUser scopes OTP lookup to the requesting authenticated user so
// one account can never consume a code issued for another user.
func (r *Repo) LatestOtpForUser(ctx context.Context, userID int64, target string, t domain.OtpType) (*domain.Otp, error) {
	norm := normOtpTarget(target)
	var o domain.Otp
	err := r.db.QueryRow(ctx,
		`SELECT id, user_id, otp_code, otp_type, target, expires_at, verified, attempt_count, created_at
		 FROM otp_verification
		 WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2 AND user_id = $3
		 ORDER BY id DESC LIMIT 1`, norm, t, userID).
		Scan(&o.ID, &o.UserID, &o.OtpCode, &o.OtpType, &o.Target,
			&o.ExpiresAt, &o.Verified, &o.AttemptCount, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &o, err
}

func (r *Repo) CountOtpSince(ctx context.Context, target string, t domain.OtpType, since time.Time) (int, error) {
	norm := normOtpTarget(target)
	var n int
	err := r.db.QueryRow(ctx,
		`SELECT count(*) FROM otp_verification
		 WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2 AND created_at > $3`, norm, t, since).Scan(&n)
	return n, err
}

// CreateOtp invalidates any outstanding unverified OTP for this target/type and
// inserts the new one, so only the newest code is ever usable.
func (r *Repo) CreateOtp(ctx context.Context, o *domain.Otp, ip string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	norm := normOtpTarget(o.Target)
	if _, err := tx.Exec(ctx,
		`UPDATE otp_verification SET verified = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2 AND verified = FALSE`, norm, o.OtpType); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO otp_verification (user_id, otp_code, otp_type, target, expires_at, ip_address)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		o.UserID, o.OtpCode, o.OtpType, norm, o.ExpiresAt, ip); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// StoreOtpAtomic acquires a per-(target, type) transaction advisory lock before
// enforcing cooldown and hourly caps so concurrent resend requests cannot race.
func (r *Repo) StoreOtpAtomic(ctx context.Context, o *domain.Otp, ip string, cooldown time.Duration, maxPerHour int) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	norm := normOtpTarget(o.Target)
	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1 || ':' || $2))`, norm, string(o.OtpType)); err != nil {
		return err
	}

	var lastCreated time.Time
	err = tx.QueryRow(ctx,
		`SELECT created_at FROM otp_verification
		  WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2
		  ORDER BY id DESC LIMIT 1`, norm, o.OtpType).Scan(&lastCreated)
	if err == nil && time.Since(lastCreated) < cooldown {
		return ErrOtpCooldown
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM otp_verification
		  WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2 AND created_at > $3`,
		norm, o.OtpType, time.Now().Add(-time.Hour)).Scan(&count); err != nil {
		return err
	}
	if count >= maxPerHour {
		return ErrOtpRateLimit
	}

	if _, err := tx.Exec(ctx,
		`UPDATE otp_verification SET verified = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE LOWER(TRIM(target)) = $1 AND otp_type = $2 AND verified = FALSE`, norm, o.OtpType); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO otp_verification (user_id, otp_code, otp_type, target, expires_at, ip_address)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		o.UserID, o.OtpCode, o.OtpType, norm, o.ExpiresAt, ip); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// BumpOtpAttempt spends one attempt on an OTP and reports whether one was left.
// Conditional in the UPDATE itself: read-compare-bump in separate statements let
// N parallel guesses all see attempt_count 0, and let one correct code be
// consumed twice.
func (r *Repo) BumpOtpAttempt(ctx context.Context, id int64, verified bool, maxAttempts int) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE otp_verification SET attempt_count = attempt_count + 1, verified = $2,
		    updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND attempt_count < $3 AND verified = FALSE`, id, verified, maxAttempts)
	return tag.RowsAffected() == 1, err
}

// --- Refresh tokens ---

func (r *Repo) CreateRefreshToken(ctx context.Context, userID int64, hash, ip, device string, expiresAt time.Time) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, device_info, ip_address, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`, userID, hash, clampRunes(device, 500), ip, expiresAt)
	return err
}

// RotateRefreshTokenTx atomically verifies, revokes oldHash, and inserts newHash
// inside one transaction after validateUser succeeds so a downstream failure never burns
// the caller's session token.
var (
	ErrInvalidRefresh = errors.New("invalid refresh token")
	ErrExpiredRefresh = errors.New("expired refresh token")
	ErrReuseDetected  = errors.New("refresh token reuse detected")
)

func (r *Repo) RotateRefreshTokenTx(
	ctx context.Context,
	oldHash, newHash, ip, device string,
	expiresAt time.Time,
	validateUser func(ctx context.Context, userID int64) error,
) (int64, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var id, userID int64
	var expires time.Time
	var revoked bool
	err = tx.QueryRow(ctx,
		`SELECT id, user_id, expires_at, revoked FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE`,
		oldHash).Scan(&id, &userID, &expires, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidRefresh
	}
	if err != nil {
		return 0, err
	}
	if revoked {
		return userID, ErrReuseDetected
	}
	if time.Now().After(expires) {
		return 0, ErrExpiredRefresh
	}
	if validateUser != nil {
		if err := validateUser(ctx, userID); err != nil {
			return 0, err
		}
	}
	tag, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND revoked = FALSE`, id)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != 1 {
		return userID, ErrReuseDetected
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, device_info, ip_address, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		userID, newHash, clampRunes(device, 500), ip, expiresAt); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return userID, nil
}

func (r *Repo) FindRefreshToken(ctx context.Context, hash string) (*domain.RefreshToken, error) {
	var t domain.RefreshToken
	err := r.db.QueryRow(ctx,
		`SELECT id, user_id, token_hash, expires_at, revoked FROM refresh_tokens
		 WHERE token_hash = $1`, hash).
		Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &t.Revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, err
}

// RevokeRefreshToken flips revoked only if it is currently false, and reports
// whether it actually did. Two concurrent refreshes with the same token then
// have exactly one winner - the loser sees false and is treated as reuse.
func (r *Repo) RevokeRefreshToken(ctx context.Context, id int64) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND revoked = FALSE`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RevokeRefreshTokenByHash revokes one live token and returns whose it was, so the
// caller can also kill that user's access tokens. Ignores already-revoked tokens so stale
// logout replays cannot invalidate active sessions.
func (r *Repo) RevokeRefreshTokenByHash(ctx context.Context, hash string) (int64, error) {
	var userID int64
	err := r.db.QueryRow(ctx,
		`UPDATE refresh_tokens SET revoked = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE token_hash = $1 AND revoked = FALSE RETURNING user_id`, hash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return userID, err
}

func (r *Repo) RevokeAllUserTokens(ctx context.Context, userID int64) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE user_id = $1 AND revoked = FALSE`, userID)
	return err
}
