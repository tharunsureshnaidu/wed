package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
)

type Handler struct {
	svc    *service.AuthService
	signer *jwt.Signer
}

func New(svc *service.AuthService, signer *jwt.Signer) *Handler {
	return &Handler{svc: svc, signer: signer}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/register", h.register)
	mux.HandleFunc("POST /api/v1/auth/register/vendor", h.registerVendor)
	mux.HandleFunc("POST /api/v1/auth/register/verify-phone", h.verifyOtp)
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.HandleFunc("POST /api/v1/auth/google", h.googleLogin)
	mux.HandleFunc("POST /api/v1/auth/portal/login", h.portalLogin)
	mux.HandleFunc("POST /api/v1/auth/otp/resend", h.resendOtp)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
	mux.HandleFunc("POST /api/v1/auth/forgot-password", h.forgotPassword)
	mux.HandleFunc("POST /api/v1/auth/reset-password", h.resetPassword)

	authed := middleware.RequireAuth(h.signer)
	mux.Handle("POST /api/v1/auth/logout/all-devices", authed(http.HandlerFunc(h.logoutAll)))
	mux.Handle("GET /api/v1/auth/me/access", authed(http.HandlerFunc(h.meAccess)))
}

// --- request bodies, field names identical to the Java DTOs ---

type registerReq struct {
	FullName    string  `json:"fullName"`
	Email       *string `json:"email"`
	PhoneNumber *string `json:"phoneNumber"`
	Password    string  `json:"password"`
	AcceptTerms *bool   `json:"acceptTerms"`
	// address is either one line ("Bangalore, Karnataka") or an object of
	// optional parts; UnmarshalJSON sorts it into one of these.
	Address      string           `json:"-"`
	AddressParts *service.Address `json:"-"`
}

func (r *registerReq) UnmarshalJSON(data []byte) error {
	type Alias registerReq
	aux := &struct {
		Name    *string         `json:"name"`
		Phone   *string         `json:"phone"`
		Address json.RawMessage `json:"address"`
		*Alias
	}{
		Alias: (*Alias)(r),
	}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	if r.FullName == "" && aux.Name != nil {
		r.FullName = *aux.Name
	}
	if r.PhoneNumber == nil && aux.Phone != nil {
		r.PhoneNumber = aux.Phone
	}
	if raw := bytes.TrimSpace(aux.Address); len(raw) > 0 && raw[0] == '{' {
		return json.Unmarshal(raw, &r.AddressParts)
	} else if len(raw) > 0 && string(raw) != "null" {
		return json.Unmarshal(raw, &r.Address)
	}
	return nil
}

type loginReq struct {
	Identifier  string `json:"identifier"`
	Password    string `json:"password"`
	AcceptTerms *bool  `json:"acceptTerms"`
}

type googleLoginReq struct {
	IDToken     string `json:"idToken"`
	AcceptTerms *bool  `json:"acceptTerms"`
}

type portalLoginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type verifyOtpReq struct {
	Target  string `json:"target"`
	OtpCode string `json:"otpCode"`
}

type resendOtpReq struct {
	Target  string `json:"target"`
	OtpType string `json:"otpType"`
}

type refreshReq struct {
	RefreshToken string `json:"refreshToken"`
}

type forgotReq struct {
	Identifier string `json:"identifier"`
}

type resetReq struct {
	Identifier  string `json:"identifier"`
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	h.doRegister(w, r, false)
}

func (h *Handler) registerVendor(w http.ResponseWriter, r *http.Request) {
	h.doRegister(w, r, true)
}

func (h *Handler) doRegister(w http.ResponseWriter, r *http.Request, vendor bool) {
	var req registerReq
	if !decode(w, r, &req) {
		return
	}

	var e validate.Errors
	e.Required("Full name", req.FullName)
	e.Email("email", req.Email)
	e.Phone("phoneNumber", req.PhoneNumber)
	e.Required("Password", req.Password)
	if req.Password != "" {
		e.Password("Password", req.Password)
	}
	if empty(req.Email) && empty(req.PhoneNumber) {
		e = append(e, "Either email or phone number is required")
	} else if vendor && empty(req.PhoneNumber) {
		e = append(e, "Phone number is required for vendor registration")
	}
	if req.AcceptTerms != nil && !*req.AcceptTerms {
		e = append(e, "You must accept the Terms & Conditions and Privacy Policy")
	}
	addr := strings.TrimSpace(req.Address)
	if addr != "" {
		e.MaxLength("Address", &addr, 500)
	}
	req.AddressParts = cleanAddress(req.AddressParts)
	if a := req.AddressParts; a != nil {
		// The addresses table's column widths.
		e.MaxLength("Street", a.Street, 255)
		e.MaxLength("City", a.City, 100)
		e.MaxLength("State", a.State, 100)
		e.MaxLength("Zip code", a.ZipCode, 20)
		e.MaxLength("Country", a.Country, 100)
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	var addrPtr *string
	if addr != "" {
		addrPtr = &addr
	}

	in := service.RegisterInput{
		FullName:     req.FullName,
		Email:        req.Email,
		PhoneNumber:  req.PhoneNumber,
		Address:      addrPtr,
		AddressParts: req.AddressParts,
		Password:     req.Password,
		AcceptTerms:  req.AcceptTerms,
	}
	var (
		userView *service.UserView
		err      error
	)
	if vendor {
		userView, err = h.svc.RegisterVendorUser(r.Context(), in, ip(r))
	} else {
		userView, err = h.svc.RegisterUser(r.Context(), in, ip(r))
	}
	if err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Registration successful. Please verify OTP.", userView)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("Email or Phone number", req.Identifier)
	e.Required("Password", req.Password)
	if req.AcceptTerms != nil && !*req.AcceptTerms {
		e = append(e, "You must accept the Terms & Conditions and Privacy Policy")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	res, err := h.svc.Login(r.Context(), req.Identifier, req.Password, ip(r), r.UserAgent())
	if err != nil {
		fail(w, err)
		return
	}
	if req.AcceptTerms != nil && *req.AcceptTerms {
		h.svc.RecordTermsAcceptance(r.Context(), res.User.ID)
	}
	response.OK(w, "Login successful", res)
}

func (h *Handler) googleLogin(w http.ResponseWriter, r *http.Request) {
	var req googleLoginReq
	if !decode(w, r, &req) {
		return
	}
	idToken := strings.TrimSpace(req.IDToken)
	var e validate.Errors
	e.Required("Google ID token", idToken)
	if req.AcceptTerms != nil && !*req.AcceptTerms {
		e = append(e, "You must accept the Terms & Conditions and Privacy Policy")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	res, err := h.svc.LoginWithGoogle(r.Context(), idToken, ip(r), r.UserAgent())
	if err != nil {
		fail(w, err)
		return
	}
	if req.AcceptTerms != nil && *req.AcceptTerms {
		h.svc.RecordTermsAcceptance(r.Context(), res.User.ID)
	}
	response.OK(w, "Login successful", res)
}

func (h *Handler) portalLogin(w http.ResponseWriter, r *http.Request) {
	var req portalLoginReq
	if !decode(w, r, &req) {
		return
	}
	email := strings.TrimSpace(req.Email)
	var e validate.Errors
	e.Required("Email", email)
	if email != "" {
		e.MaxLength("Email", &email, 255)
		if !isStrictEmail(email) {
			e = append(e, "Invalid email format")
		}
	}
	e.Required("Password", req.Password)
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	res, err := h.svc.PortalLogin(r.Context(), email, req.Password, ip(r), r.UserAgent())
	if err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Login successful", res)
}

func (h *Handler) meAccess(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}
	res, err := h.svc.PortalAccess(r.Context(), userID)
	if err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Access retrieved successfully", res)
}

func isStrictEmail(email string) bool {
	if strings.ContainsAny(email, "<> \t\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && strings.EqualFold(addr.Address, email)
}

func (h *Handler) verifyOtp(w http.ResponseWriter, r *http.Request) {
	var req verifyOtpReq
	if !decode(w, r, &req) {
		return
	}
	req.Target = strings.TrimSpace(req.Target)
	var e validate.Errors
	e.Required("Phone number", req.Target)
	if req.Target != "" && strings.Contains(req.Target, "@") {
		e = append(e, "Phone number is required (email verification endpoint is disabled)")
	}
	e.Required("OTP", req.OtpCode)
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	res, err := h.svc.VerifyOtp(r.Context(), req.Target, req.OtpCode, ip(r), r.UserAgent())
	if err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Phone number verified successfully", res)
}

func (h *Handler) resendOtp(w http.ResponseWriter, r *http.Request) {
	var req resendOtpReq
	if !decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("Target (Email or Phone)", req.Target)
	e.Required("OTP type", req.OtpType)
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	otpType := domain.OtpType(req.OtpType)
	if !otpType.Valid() || otpType == domain.OtpPasswordReset {
		response.Error(w, http.StatusBadRequest, "Invalid OTP type", "VALIDATION_ERROR")
		return
	}

	if err := h.svc.ResendOtp(r.Context(), req.Target, otpType, ip(r)); err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "OTP sent if account exists", nil)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if !decode(w, r, &req) {
		return
	}
	if req.RefreshToken == "" {
		response.Error(w, http.StatusBadRequest, "Refresh token is required", "VALIDATION_ERROR")
		return
	}
	res, err := h.svc.Refresh(r.Context(), req.RefreshToken, ip(r), r.UserAgent())
	if err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Token refreshed successfully", res)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if !decode(w, r, &req) {
		return
	}
	if req.RefreshToken == "" {
		response.Error(w, http.StatusBadRequest, "Refresh token is required", "VALIDATION_ERROR")
		return
	}
	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Logged out successfully", nil)
}

func (h *Handler) logoutAll(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserID(r.Context())
	if err := h.svc.LogoutAllDevices(r.Context(), userID); err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Logged out from all devices", nil)
}

func (h *Handler) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotReq
	if !decode(w, r, &req) {
		return
	}
	if req.Identifier == "" {
		response.Error(w, http.StatusBadRequest, "Email or phone number is required", "VALIDATION_ERROR")
		return
	}
	if err := h.svc.ForgotPassword(r.Context(), req.Identifier, ip(r)); err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Password reset link sent if account exists", nil)
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetReq
	if !decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("Email or phone number", req.Identifier)
	e.Required("Reset token", req.Token)
	e.Required("New password", req.NewPassword)
	if req.NewPassword != "" {
		e.Password("Password", req.NewPassword)
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	if err := h.svc.ResetPassword(r.Context(), req.Identifier, req.Token, req.NewPassword); err != nil {
		fail(w, err)
		return
	}
	response.OK(w, "Password reset successfully", nil)
}

// --- helpers ---

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(dst); err != nil {
		response.Error(w, http.StatusBadRequest, "Malformed request body", "MALFORMED_JSON")
		return false
	}
	return true
}

// fail maps an apperr to its intended status; anything else is an unexpected
// bug and must not leak its message to the caller.
func fail(w http.ResponseWriter, err error) {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		response.Error(w, ae.Status, ae.Message, ae.Code)
		return
	}
	logger.Error("unhandled error", logger.Err(err))
	response.Error(w, http.StatusInternalServerError, "Something went wrong", "INTERNAL_ERROR")
}

// ip is the caller's address for login_attempts, OTP and refresh-token rows.
// It used to trust the last X-Forwarded-For hop unconditionally, so with no
// proxy in front a client wrote whatever address it liked into the audit trail.
func ip(r *http.Request) string { return httpx.ClientIP(r) }

func empty(s *string) bool { return s == nil || strings.TrimSpace(*s) == "" }

// cleanAddress trims each part and drops the blank ones. An address with no
// part left is nil, so `"address": {}` saves no empty row.
func cleanAddress(a *service.Address) *service.Address {
	if a == nil {
		return nil
	}
	kept := false
	for _, p := range []**string{&a.Street, &a.City, &a.State, &a.ZipCode, &a.Country} {
		if empty(*p) {
			*p = nil
			continue
		}
		t := strings.TrimSpace(**p)
		*p, kept = &t, true
	}
	if !kept {
		return nil
	}
	return a
}
