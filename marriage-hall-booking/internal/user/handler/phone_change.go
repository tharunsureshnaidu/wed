package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/user/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
)

// PhoneChangeOTP decouples the user module from internal/auth while reusing
// auth's atomic OTP storage, cooldown/rate limits, hashing, and SMS sender.
type PhoneChangeOTP interface {
	RequestPhoneChange(ctx context.Context, userID int64, phone, ip string) (expiresInSeconds, cooldownSeconds int, err error)
	VerifyPhoneChange(ctx context.Context, userID int64, phone, code string) error
}

// phoneUserStore abstracts the profile/user DB calls required by phone change
// so unit tests can exercise every branch without a live PostgreSQL pool.
type phoneUserStore interface {
	Get(ctx context.Context, userID int64) (*repository.Profile, error)
	PhoneExistsForOtherUser(ctx context.Context, phone string, excludeUserID int64) (bool, error)
	UpdatePhoneNumber(ctx context.Context, userID int64, phone string) error
}

func (h *Handler) userPhoneStore() phoneUserStore {
	if h.phoneStore != nil {
		return h.phoneStore
	}
	if h.repo == nil {
		return nil
	}
	return h.repo
}

// SetPhoneChangeOTP enables OTP-verified mobile number changes.
func (h *Handler) SetPhoneChangeOTP(svc PhoneChangeOTP) {
	if h == nil {
		return
	}
	h.phoneOTP = svc
}

type requestPhoneChangeOtpReq struct {
	PhoneNumber string `json:"phoneNumber"`
}

type requestPhoneChangeOtpData struct {
	PhoneNumber      string `json:"phoneNumber"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
	CooldownSeconds  int    `json:"cooldownSeconds"`
}

type verifyPhoneChangeOtpReq struct {
	PhoneNumber string `json:"phoneNumber"`
	OtpCode     string `json:"otpCode"`
}

func validateNewPhone(phone string) (string, string) {
	trimmed := strings.TrimSpace(phone)
	if trimmed == "" {
		return "", "Mobile number is required"
	}
	if len(trimmed) > 20 {
		return "", "Mobile number must be at most 20 characters"
	}
	var e validate.Errors
	e.Phone("phoneNumber", &trimmed)
	if len(e) > 0 {
		return "", e.Message()
	}
	digits := trimmed
	if strings.HasPrefix(digits, "+") {
		digits = digits[1:]
	}
	if len(digits) < 8 {
		return "", "Mobile number must contain at least 8 digits"
	}
	return trimmed, ""
}

func isSixDigitOtp(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

func (h *Handler) requestPhoneChangeOtp(w http.ResponseWriter, r *http.Request) {
	if h.phoneOTP == nil {
		response.Error(w, http.StatusServiceUnavailable, "Mobile number change is currently unavailable", "PHONE_CHANGE_UNAVAILABLE")
		return
	}
	var req requestPhoneChangeOtpReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	phone, errMsg := validateNewPhone(req.PhoneNumber)
	if errMsg != "" {
		response.Error(w, http.StatusBadRequest, errMsg, "VALIDATION_ERROR")
		return
	}

	store := h.userPhoneStore()
	if store == nil {
		response.Error(w, http.StatusServiceUnavailable, "Mobile number change is currently unavailable", "PHONE_CHANGE_UNAVAILABLE")
		return
	}

	userID, _ := middleware.UserID(r.Context())
	current, err := store.Get(r.Context(), userID)
	if errors.Is(err, repository.ErrNotFound) {
		response.Error(w, http.StatusNotFound, "Profile not found", "PROFILE_NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if current.PhoneNumber != nil && strings.TrimSpace(*current.PhoneNumber) == phone {
		response.Error(w, http.StatusBadRequest, "New mobile number must be different from your current number", "SAME_PHONE_NUMBER")
		return
	}

	taken, err := store.PhoneExistsForOtherUser(r.Context(), phone, userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if taken {
		response.Error(w, http.StatusConflict, "This mobile number is already registered with another account", "PHONE_EXISTS")
		return
	}

	expiresIn, cooldown, err := h.phoneOTP.RequestPhoneChange(r.Context(), userID, phone, httpx.ClientIP(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	response.OK(w, "Verification code sent to your new mobile number", requestPhoneChangeOtpData{
		PhoneNumber:      phone,
		ExpiresInSeconds: expiresIn,
		CooldownSeconds:  cooldown,
	})
}

func (h *Handler) verifyPhoneChangeOtp(w http.ResponseWriter, r *http.Request) {
	if h.phoneOTP == nil {
		response.Error(w, http.StatusServiceUnavailable, "Mobile number change is currently unavailable", "PHONE_CHANGE_UNAVAILABLE")
		return
	}
	var req verifyPhoneChangeOtpReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	phone, errMsg := validateNewPhone(req.PhoneNumber)
	if errMsg != "" {
		response.Error(w, http.StatusBadRequest, errMsg, "VALIDATION_ERROR")
		return
	}
	otpCode := strings.TrimSpace(req.OtpCode)
	if !isSixDigitOtp(otpCode) {
		response.Error(w, http.StatusBadRequest, "Please enter a valid 6-digit OTP", "VALIDATION_ERROR")
		return
	}

	store := h.userPhoneStore()
	if store == nil {
		response.Error(w, http.StatusServiceUnavailable, "Mobile number change is currently unavailable", "PHONE_CHANGE_UNAVAILABLE")
		return
	}

	userID, _ := middleware.UserID(r.Context())
	current, err := store.Get(r.Context(), userID)
	if errors.Is(err, repository.ErrNotFound) {
		response.Error(w, http.StatusNotFound, "Profile not found", "PROFILE_NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if current.PhoneNumber != nil && strings.TrimSpace(*current.PhoneNumber) == phone {
		response.Error(w, http.StatusBadRequest, "New mobile number must be different from your current number", "SAME_PHONE_NUMBER")
		return
	}

	// Fast uniqueness check before consuming the OTP attempt.
	taken, err := store.PhoneExistsForOtherUser(r.Context(), phone, userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if taken {
		response.Error(w, http.StatusConflict, "This mobile number is already registered with another account", "PHONE_EXISTS")
		return
	}

	if err := h.phoneOTP.VerifyPhoneChange(r.Context(), userID, phone, otpCode); err != nil {
		httpx.Fail(w, err)
		return
	}

	if err := store.UpdatePhoneNumber(r.Context(), userID, phone); err != nil {
		if errors.Is(err, repository.ErrPhoneExists) {
			response.Error(w, http.StatusConflict, "This mobile number is already registered with another account", "PHONE_EXISTS")
			return
		}
		if errors.Is(err, repository.ErrNotFound) {
			response.Error(w, http.StatusNotFound, "Profile not found", "PROFILE_NOT_FOUND")
			return
		}
		httpx.Fail(w, err)
		return
	}

	updated, err := store.Get(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	if h.OnPhoneChanged != nil {
		oldPhone := ""
		if current.PhoneNumber != nil {
			oldPhone = *current.PhoneNumber
		}
		h.OnPhoneChanged(r.Context(), userID, oldPhone, phone)
	}

	response.OK(w, "Mobile number updated successfully", updated)
}
