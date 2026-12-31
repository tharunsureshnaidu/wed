package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

func TestAuthEndpointEdgeCases(t *testing.T) {
	signer, err := jwt.NewSigner(testSecret, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, signer)
	mux := http.NewServeMux()
	h.Register(mux)

	cases := []struct {
		name     string
		method   string
		path     string
		body     string
		wantCode int
		wantErr  string
	}{
		// register/vendor
		{"vendor register malformed json", http.MethodPost, "/api/v1/auth/register/vendor", `{`, http.StatusBadRequest, "MALFORMED_JSON"},
		{"vendor register missing fullName", http.MethodPost, "/api/v1/auth/register/vendor", `{"phoneNumber":"+919876543210","password":"Password@123"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register missing phone", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","email":"v@example.com","password":"Password@123"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register invalid phone", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","phoneNumber":"00012","password":"Password@123"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register invalid email", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","email":"bad","phoneNumber":"+919876543210","password":"Password@123"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register short password", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","phoneNumber":"+919876543210","password":"short"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register over 72 byte password", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","phoneNumber":"+919876543210","password":"` + strings.Repeat("a", 73) + `"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register terms false", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","phoneNumber":"+919876543210","password":"Password@123","acceptTerms":false}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"vendor register address too long", http.MethodPost, "/api/v1/auth/register/vendor", `{"fullName":"V","phoneNumber":"+919876543210","password":"Password@123","address":"` + strings.Repeat("x", 501) + `"}`, http.StatusBadRequest, "VALIDATION_ERROR"},

		// verify-phone
		{"verify-phone malformed json", http.MethodPost, "/api/v1/auth/register/verify-phone", `{`, http.StatusBadRequest, "MALFORMED_JSON"},
		{"verify-phone missing target", http.MethodPost, "/api/v1/auth/register/verify-phone", `{"otpCode":"123456"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"verify-phone missing otp", http.MethodPost, "/api/v1/auth/register/verify-phone", `{"target":"+919876543210"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"verify-phone rejects email target", http.MethodPost, "/api/v1/auth/register/verify-phone", `{"target":"v@example.com","otpCode":"123456"}`, http.StatusBadRequest, "VALIDATION_ERROR"},

		// otp/resend
		{"resend missing fields", http.MethodPost, "/api/v1/auth/otp/resend", `{}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"resend rejects PASSWORD_RESET", http.MethodPost, "/api/v1/auth/otp/resend", `{"target":"+919876543210","otpType":"PASSWORD_RESET"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"resend rejects unknown type", http.MethodPost, "/api/v1/auth/otp/resend", `{"target":"+919876543210","otpType":"UNKNOWN"}`, http.StatusBadRequest, "VALIDATION_ERROR"},

		// refresh / logout / logout all
		{"refresh empty token", http.MethodPost, "/api/v1/auth/refresh", `{"refreshToken":""}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"refresh malformed json", http.MethodPost, "/api/v1/auth/refresh", `{`, http.StatusBadRequest, "MALFORMED_JSON"},
		{"logout empty token", http.MethodPost, "/api/v1/auth/logout", `{}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"logout all requires auth", http.MethodPost, "/api/v1/auth/logout/all-devices", ``, http.StatusUnauthorized, "UNAUTHORIZED"},

		// forgot / reset password
		{"forgot missing identifier", http.MethodPost, "/api/v1/auth/forgot-password", `{}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"reset missing fields", http.MethodPost, "/api/v1/auth/reset-password", `{}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"reset weak password", http.MethodPost, "/api/v1/auth/reset-password", `{"identifier":"v@example.com","token":"t","newPassword":"123"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"reset over 72 byte password", http.MethodPost, "/api/v1/auth/reset-password", `{"identifier":"v@example.com","token":"t","newPassword":"` + strings.Repeat("a", 73) + `"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantErr != "" && !strings.Contains(rec.Body.String(), tc.wantErr) {
				t.Fatalf("expected errorCode %q in body %s", tc.wantErr, rec.Body.String())
			}
		})
	}
}
