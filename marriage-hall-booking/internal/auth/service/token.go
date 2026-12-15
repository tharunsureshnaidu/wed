package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
)

type TokenService struct {
	repo       *repository.Repo
	signer     *jwt.Signer
	refreshTTL time.Duration
	revoker    *middleware.Revoker
}

func NewTokenService(repo *repository.Repo, signer *jwt.Signer, refreshTTL time.Duration, revoker *middleware.Revoker) *TokenService {
	return &TokenService{repo: repo, signer: signer, refreshTTL: refreshTTL, revoker: revoker}
}

// Issue returns a fresh access/refresh pair. The refresh token is returned raw
// to the caller but only its SHA-256 hash is stored, so a database leak alone
// does not yield usable tokens.
func (s *TokenService) Issue(ctx context.Context, u *domain.User, ip, device string) (access, refresh string, err error) {
	// Every session starts here - login, OTP verification and refresh alike.
	// The new token's iat must land strictly after an earlier logout's cutoff,
	// or a user who logs out could not log back in. The cutoff itself stays, so
	// tokens from before it remain dead.
	if s.revoker != nil {
		s.revoker.WaitPast(ctx, u.ID)
	}

	access, err = s.signer.Generate(u.Username(), strconv.FormatInt(u.ID, 10), u.AllRoles()...)
	if err != nil {
		return "", "", err
	}

	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	refresh = base64.RawURLEncoding.EncodeToString(buf)

	err = s.repo.CreateRefreshToken(ctx, u.ID, hashCode(refresh), ip, device,
		time.Now().Add(s.refreshTTL))
	if err != nil {
		return "", "", err
	}
	return access, refresh, nil
}

// RotateAndIssue validates the user and swaps the old refresh token for a fresh
// pair inside a single database transaction so the old token is never burned
// unless the replacement token persists cleanly.
func (s *TokenService) RotateAndIssue(
	ctx context.Context,
	raw, ip, device string,
	loadAndValidate func(ctx context.Context, userID int64) (*domain.User, error),
) (access, refresh string, user *domain.User, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", nil, err
	}
	refresh = base64.RawURLEncoding.EncodeToString(buf)

	userID, err := s.repo.RotateRefreshTokenTx(
		ctx,
		hashCode(raw),
		hashCode(refresh),
		ip,
		device,
		time.Now().Add(s.refreshTTL),
		func(ctx context.Context, uid int64) error {
			u, loadErr := loadAndValidate(ctx, uid)
			if loadErr != nil {
				return loadErr
			}
			user = u
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, repository.ErrReuseDetected) {
			if revErr := s.RevokeAll(ctx, userID); revErr != nil {
				return "", "", nil, revErr
			}
			return "", "", nil, apperr.Unauthorized("TOKEN_REUSE_DETECTED",
				"Token reuse detected. All sessions revoked. Please login again.")
		}
		if errors.Is(err, repository.ErrInvalidRefresh) {
			return "", "", nil, apperr.Unauthorized("INVALID_REFRESH_TOKEN", "Invalid refresh token")
		}
		if errors.Is(err, repository.ErrExpiredRefresh) {
			return "", "", nil, apperr.Unauthorized("REFRESH_TOKEN_EXPIRED", "Refresh token is expired")
		}
		return "", "", nil, err
	}

	if s.revoker != nil {
		s.revoker.WaitPast(ctx, user.ID)
	}
	access, err = s.signer.Generate(user.Username(), strconv.FormatInt(user.ID, 10), user.AllRoles()...)
	if err != nil {
		return "", "", nil, err
	}
	return access, refresh, user, nil
}

// Rotate validates a refresh token and burns it, returning the owning user id.
//
// A token presented after it was already revoked means the same token was used
// twice: either it was stolen, or the legitimate holder's rotation was replayed.
// Either way every session for that user is revoked, per the original design's
// reuse-detection requirement.
func (s *TokenService) Rotate(ctx context.Context, raw string) (int64, error) {
	t, err := s.repo.FindRefreshToken(ctx, hashCode(raw))
	if errors.Is(err, repository.ErrNotFound) {
		return 0, apperr.Unauthorized("INVALID_REFRESH_TOKEN", "Invalid refresh token")
	}
	if err != nil {
		return 0, err
	}
	if time.Now().After(t.ExpiresAt) {
		return 0, apperr.Unauthorized("REFRESH_TOKEN_EXPIRED", "Refresh token is expired")
	}

	// Claim the token. The UPDATE only matches while revoked is still false, so
	// of two concurrent refreshes exactly one wins; the other falls through to
	// reuse detection rather than both minting new sessions.
	claimed, err := s.repo.RevokeRefreshToken(ctx, t.ID)
	if err != nil {
		return 0, err
	}
	if !claimed {
		// RevokeAll, not just the refresh rows: whoever replayed the token may
		// already hold an access token from it, and that must die now rather
		// than at expiry.
		if err := s.RevokeAll(ctx, t.UserID); err != nil {
			return 0, err
		}
		return 0, apperr.Unauthorized("TOKEN_REUSE_DETECTED",
			"Token reuse detected. All sessions revoked. Please login again.")
	}
	return t.UserID, nil
}

// Revoke ends the single session this refresh token belongs to without
// invalidating the user's other active devices (use RevokeAll for logout-all).
func (s *TokenService) Revoke(ctx context.Context, raw string) error {
	_, err := s.repo.RevokeRefreshTokenByHash(ctx, hashCode(raw))
	return err
}

func (s *TokenService) RevokeAll(ctx context.Context, userID int64) error {
	if err := s.repo.RevokeAllUserTokens(ctx, userID); err != nil {
		return err
	}
	return s.killAccessTokens(ctx, userID)
}

// killAccessTokens is best-effort: the refresh token is already revoked in
// Postgres, so a Redis outage degrades logout to its previous behaviour rather
// than failing the request and leaving the user unsure whether they logged out.
func (s *TokenService) killAccessTokens(ctx context.Context, userID int64) error {
	if s.revoker == nil {
		return nil
	}
	if err := s.revoker.RevokeAll(ctx, userID); err != nil {
		logger.Warn("could not revoke access tokens", "userId", userID, logger.Err(err))
	}
	return nil
}
