package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/user/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

type fakePhoneStore struct {
	profile      *repository.Profile
	getErr       error
	exists       bool
	existsErr    error
	updateErr    error
	updatedPhone string
	updateCalls  int
}

func (f *fakePhoneStore) Get(_ context.Context, _ int64) (*repository.Profile, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	cp := *f.profile
	return &cp, nil
}

func (f *fakePhoneStore) PhoneExistsForOtherUser(_ context.Context, _ string, _ int64) (bool, error) {
	if f.existsErr != nil {
		return false, f.existsErr
	}
	return f.exists, nil
}

func (f *fakePhoneStore) UpdatePhoneNumber(_ context.Context, _ int64, phone string) error {
	f.updateCalls++
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updatedPhone = phone
	p := phone
	f.profile.PhoneNumber = &p
	f.profile.PhoneVerified = true
	return nil
}

type fakePhoneOTP struct {
	reqErr       error
	verifyErr    error
	reqCalls     int
	verifyCalls  int
	lastPhone    string
	lastUserID   int64
	lastCode     string
	expiresInSec int
	cooldownSec  int
}

func (f *fakePhoneOTP) RequestPhoneChange(_ context.Context, userID int64, phone, _ string) (int, int, error) {
	f.reqCalls++
	f.lastUserID = userID
	f.lastPhone = phone
	if f.reqErr != nil {
		return 0, 0, f.reqErr
	}
	return f.expiresInSec, f.cooldownSec, nil
}

func (f *fakePhoneOTP) VerifyPhoneChange(_ context.Context, userID int64, phone, code string) error {
	f.verifyCalls++
	f.lastUserID = userID
	f.lastPhone = phone
	f.lastCode = code
	return f.verifyErr
}

func newTestPhoneHandler(t *testing.T, store phoneUserStore, otp PhoneChangeOTP) (*Handler, *http.ServeMux, string) {
	t.Helper()
	signer, err := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := signer.Generate("user@example.com", "42", domain.RoleCustomer)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		signer:     signer,
		phoneStore: store,
		phoneOTP:   otp,
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return h, mux, tok
}

func strPtr(s string) *string { return &s }

func TestPhoneChangeRequiresAuthAndService(t *testing.T) {
	_, muxNoOTP, tok := newTestPhoneHandler(t, &fakePhoneStore{profile: &repository.Profile{ID: 42}}, nil)

	for _, path := range []string{"/api/v1/users/me/phone/request-otp", "/api/v1/users/me/phone/verify-otp"} {
		recUnauth := httptest.NewRecorder()
		muxNoOTP.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{}`)))
		if recUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("%s without auth = %d, want 401", path, recUnauth.Code)
		}

		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{"phoneNumber":"+919876543210","otpCode":"123456"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		recNoSvc := httptest.NewRecorder()
		muxNoOTP.ServeHTTP(recNoSvc, req)
		if recNoSvc.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without OTP service = %d, want 503", path, recNoSvc.Code)
		}
	}
}

func TestRequestPhoneChangeOtpEdgeCases(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		store      *fakePhoneStore
		otp        *fakePhoneOTP
		wantStatus int
		wantCode   string
	}{
		{
			name:       "empty phone",
			body:       `{"phoneNumber":"   "}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "too short phone",
			body:       `{"phoneNumber":"+91123"}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42}},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "invalid format phone",
			body:       `{"phoneNumber":"abc-12345"}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42}},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "same as current phone",
			body:       `{"phoneNumber":"+919876543210"}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusBadRequest,
			wantCode:   "SAME_PHONE_NUMBER",
		},
		{
			name:       "already used by another account",
			body:       `{"phoneNumber":"+919999888877"}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}, exists: true},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusConflict,
			wantCode:   "PHONE_EXISTS",
		},
		{
			name:       "profile not found",
			body:       `{"phoneNumber":"+919999888877"}`,
			store:      &fakePhoneStore{getErr: repository.ErrNotFound},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusNotFound,
			wantCode:   "PROFILE_NOT_FOUND",
		},
		{
			name:       "cooldown active 429",
			body:       `{"phoneNumber":"+919999888877"}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}},
			otp:        &fakePhoneOTP{reqErr: apperr.TooMany("OTP_COOLDOWN_ACTIVE", "Please wait before requesting a new OTP.")},
			wantStatus: http.StatusTooManyRequests,
			wantCode:   "OTP_COOLDOWN_ACTIVE",
		},
		{
			name:       "success returns cooldown and expiry",
			body:       `{"phoneNumber":" +919999888877 "}`,
			store:      &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}},
			otp:        &fakePhoneOTP{expiresInSec: 600, cooldownSec: 60},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, mux, tok := newTestPhoneHandler(t, tc.store, tc.otp)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/phone/request-otp", bytes.NewBufferString(tc.body))
			req.Header.Set("Authorization", "Bearer "+tok)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var resp struct {
				Success   bool   `json:"success"`
				ErrorCode string `json:"errorCode"`
				Data      struct {
					PhoneNumber      string `json:"phoneNumber"`
					ExpiresInSeconds int    `json:"expiresInSeconds"`
					CooldownSeconds  int    `json:"cooldownSeconds"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if tc.wantCode != "" && resp.ErrorCode != tc.wantCode {
				t.Fatalf("errorCode = %q, want %q", resp.ErrorCode, tc.wantCode)
			}
			if tc.wantStatus == http.StatusOK {
				if resp.Data.PhoneNumber != "+919999888877" {
					t.Fatalf("phoneNumber = %q, want trimmed +919999888877", resp.Data.PhoneNumber)
				}
				if resp.Data.ExpiresInSeconds != 600 || resp.Data.CooldownSeconds != 60 {
					t.Fatalf("unexpected timing metadata: %+v", resp.Data)
				}
				if tc.otp.reqCalls != 1 || tc.otp.lastUserID != 42 {
					t.Fatalf("expected RequestPhoneChange called once for user 42, got calls=%d userID=%d", tc.otp.reqCalls, tc.otp.lastUserID)
				}
			}
		})
	}
}

func TestVerifyPhoneChangeOtpFlows(t *testing.T) {
	t.Run("rejects invalid otp format without calling verifier", func(t *testing.T) {
		store := &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}}
		otp := &fakePhoneOTP{}
		_, mux, tok := newTestPhoneHandler(t, store, otp)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/phone/verify-otp", bytes.NewBufferString(`{"phoneNumber":"+919999888877","otpCode":"12ab"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if otp.verifyCalls != 0 || store.updateCalls != 0 {
			t.Fatalf("expected no verify/update calls, got verify=%d update=%d", otp.verifyCalls, store.updateCalls)
		}
	})

	t.Run("wrong otp does not update phone number", func(t *testing.T) {
		store := &fakePhoneStore{profile: &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")}}
		otp := &fakePhoneOTP{verifyErr: apperr.BadRequest("INVALID_OTP", "Invalid OTP")}
		_, mux, tok := newTestPhoneHandler(t, store, otp)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/phone/verify-otp", bytes.NewBufferString(`{"phoneNumber":"+919999888877","otpCode":"000000"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if store.updateCalls != 0 {
			t.Fatalf("expected DB update not to be called on invalid OTP")
		}
	})

	t.Run("maps concurrent unique violation to 409 PHONE_EXISTS", func(t *testing.T) {
		store := &fakePhoneStore{
			profile:   &repository.Profile{ID: 42, PhoneNumber: strPtr("+919876543210")},
			updateErr: repository.ErrPhoneExists,
		}
		otp := &fakePhoneOTP{}
		_, mux, tok := newTestPhoneHandler(t, store, otp)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/phone/verify-otp", bytes.NewBufferString(`{"phoneNumber":"+919999888877","otpCode":"123456"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})

	t.Run("success updates phone, sets phoneVerified, and fires OnPhoneChanged hook", func(t *testing.T) {
		store := &fakePhoneStore{
			profile: &repository.Profile{
				ID:            42,
				FirstName:     "Demo",
				Email:         strPtr("demo@gmail.com"),
				PhoneNumber:   strPtr("+919876543210"),
				PhoneVerified: false,
			},
		}
		otp := &fakePhoneOTP{}
		h, mux, tok := newTestPhoneHandler(t, store, otp)

		var hookCalled bool
		var gotOld, gotNew string
		h.OnPhoneChanged = func(_ context.Context, userID int64, oldPhone, newPhone string) {
			hookCalled = true
			if userID != 42 {
				t.Errorf("hook userID = %d, want 42", userID)
			}
			gotOld = oldPhone
			gotNew = newPhone
		}

		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/me/phone/verify-otp", bytes.NewBufferString(`{"phoneNumber":"+919999888877","otpCode":" 123456 "}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if store.updatedPhone != "+919999888877" || !store.profile.PhoneVerified {
			t.Fatalf("expected updated verified phone, got %+v", store.profile)
		}
		if otp.lastCode != "123456" {
			t.Fatalf("expected trimmed otp code 123456, got %q", otp.lastCode)
		}
		if !hookCalled || gotOld != "+919876543210" || gotNew != "+919999888877" {
			t.Fatalf("hook mismatch: called=%v old=%q new=%q", hookCalled, gotOld, gotNew)
		}

		var resp struct {
			Success bool               `json:"success"`
			Data    repository.Profile `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if !resp.Success || resp.Data.PhoneNumber == nil || *resp.Data.PhoneNumber != "+919999888877" || !resp.Data.PhoneVerified {
			t.Fatalf("unexpected response profile: %+v", resp)
		}
	})
}

func TestPhoneChangeOtpTypeRejectedByPublicResend(t *testing.T) {
	if domain.OtpPhoneChange.Valid() {
		t.Fatal("PHONE_CHANGE must not be valid for public /api/v1/auth/otp/resend")
	}
}
