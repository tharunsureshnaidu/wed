package apperr

import (
	"errors"
	"net/http"
	"testing"
)

func TestAppErrConstructorsAndErrorString(t *testing.T) {
	cases := []struct {
		name       string
		err        *Error
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"New", New(http.StatusTeapot, "TEAPOT", "short and stout"), http.StatusTeapot, "TEAPOT", "short and stout"},
		{"BadRequest", BadRequest("BAD", "bad input"), http.StatusBadRequest, "BAD", "bad input"},
		{"Unauthorized", Unauthorized("UNAUTH", "login required"), http.StatusUnauthorized, "UNAUTH", "login required"},
		{"Forbidden", Forbidden("FORB", "denied"), http.StatusForbidden, "FORB", "denied"},
		{"NotFound", NotFound("NF", "missing"), http.StatusNotFound, "NF", "missing"},
		{"Conflict", Conflict("CONF", "exists"), http.StatusConflict, "CONF", "exists"},
		{"TooMany", TooMany("LIMIT", "slow down"), http.StatusTooManyRequests, "LIMIT", "slow down"},
		{"BadGateway", BadGateway("BGW", "upstream failed"), http.StatusBadGateway, "BGW", "upstream failed"},
		{"Internal", Internal("INT", "boom"), http.StatusInternalServerError, "INT", "boom"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.Status != tc.wantStatus || tc.err.Code != tc.wantCode || tc.err.Error() != tc.wantMsg {
				t.Fatalf("got (%d, %q, %q), want (%d, %q, %q)",
					tc.err.Status, tc.err.Code, tc.err.Error(),
					tc.wantStatus, tc.wantCode, tc.wantMsg)
			}
			var target *Error
			if !errors.As(tc.err, &target) || target != tc.err {
				t.Fatalf("errors.As failed for %s", tc.name)
			}
		})
	}
}
