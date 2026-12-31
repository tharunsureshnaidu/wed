package validate

import (
	"strings"
	"testing"
)

func strp(s string) *string { return &s }

func TestRequiredAndMessage(t *testing.T) {
	var e Errors
	e.Required("Name", "Alice")
	if len(e) != 0 {
		t.Fatalf("expected no error, got %v", e)
	}
	e.Required("Name", "   \t\n  ")
	e.Required("Email", "")
	if len(e) != 2 {
		t.Fatalf("expected 2 errors, got %v", e)
	}
	want := "Name is required; Email is required"
	if got := e.Message(); got != want {
		t.Fatalf("Message() = %q, want %q", got, want)
	}
}

func TestEmailEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		val     *string
		wantErr bool
	}{
		{"nil allowed", nil, false},
		{"empty allowed", strp(""), false},
		{"standard", strp("user@example.com"), false},
		{"plus tag", strp("user+tag@sub.example.co.in"), false},
		{"missing at", strp("userexample.com"), true},
		{"missing domain", strp("user@"), true},
		{"whitespace only", strp("   "), true},
		{"double at", strp("a@b@c.com"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e Errors
			e.Email("email", tc.val)
			if (len(e) > 0) != tc.wantErr {
				t.Fatalf("Email(%v) errors=%v, wantErr=%v", tc.val, e, tc.wantErr)
			}
		})
	}
}

func TestPhoneEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		val     *string
		wantErr bool
	}{
		{"nil allowed", nil, false},
		{"empty allowed", strp(""), false},
		{"india E164", strp("+919876543210"), false},
		{"without plus", strp("919876543210"), false},
		{"min length 2 digits", strp("12"), false},
		{"max length 15 digits", strp("+123456789012345"), false},
		{"leading zero", strp("09876543210"), true},
		{"plus zero", strp("+09876543210"), true},
		{"too long 16 digits", strp("+1234567890123456"), true},
		{"single digit", strp("9"), true},
		{"contains letters", strp("+91abc543210"), true},
		{"contains spaces", strp("+91 9876543210"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e Errors
			e.Phone("phone", tc.val)
			if (len(e) > 0) != tc.wantErr {
				t.Fatalf("Phone(%v) errors=%v, wantErr=%v", tc.val, e, tc.wantErr)
			}
		})
	}
}

func TestURLEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		val     *string
		wantErr bool
	}{
		{"nil allowed", nil, false},
		{"empty allowed", strp(""), false},
		{"https valid", strp("https://example.com/a.png"), false},
		{"http uppercase valid", strp("HTTP://EXAMPLE.COM"), false},
		{"javascript scheme rejected", strp("javascript:alert(1)"), true},
		{"data scheme rejected", strp("data:text/html,<script>"), true},
		{"ftp scheme rejected", strp("ftp://example.com/file"), true},
		{"missing host", strp("https://"), true},
		{"plain text", strp("not-a-url"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e Errors
			e.URL("url", tc.val)
			if (len(e) > 0) != tc.wantErr {
				t.Fatalf("URL(%v) errors=%v, wantErr=%v", tc.val, e, tc.wantErr)
			}
		})
	}
}

func TestUpiIDEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		val     *string
		wantErr bool
	}{
		{"nil allowed", nil, false},
		{"empty allowed", strp(""), false},
		{"valid okicici", strp("royalpalace@okicici"), false},
		{"valid dotted", strp("john.doe-1@ybl"), false},
		{"local too short", strp("a@upi"), true},
		{"bank code too short", strp("user@a"), true},
		{"digits in bank handle", strp("user@upi123"), true},
		{"missing at", strp("userupi"), true},
		{"space inside", strp("user name@upi"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e Errors
			e.UpiID("upi", tc.val)
			if (len(e) > 0) != tc.wantErr {
				t.Fatalf("UpiID(%v) errors=%v, wantErr=%v", tc.val, e, tc.wantErr)
			}
		})
	}
}

func TestMaxLengthCountsRunesAndLengthChecksBounds(t *testing.T) {
	var e Errors
	e.MaxLength("name", nil, 5)
	if len(e) != 0 {
		t.Fatalf("nil should pass MaxLength")
	}
	// 5 Devanagari runes = 15 bytes, must pass max=5 runes.
	hindi5 := "अआइईउ"
	e.MaxLength("name", &hindi5, 5)
	if len(e) != 0 {
		t.Fatalf("5 runes (%d bytes) should pass MaxLength(5), got %v", len(hindi5), e)
	}
	hindi6 := "अआइईउऊ"
	e.MaxLength("name", &hindi6, 5)
	if len(e) != 1 || !strings.Contains(e.Message(), "at most 5 characters") {
		t.Fatalf("6 runes should fail MaxLength(5), got %v", e)
	}

	var le Errors
	le.Length("code", "ab", 3, 5)
	le.Length("code", "abcdef", 3, 5)
	le.Length("code", "abc", 3, 5)
	le.Length("code", "abcde", 3, 5)
	if len(le) != 2 {
		t.Fatalf("expected 2 Length errors, got %v", le)
	}
}

func TestPasswordEdgeCases(t *testing.T) {
	cases := []struct {
		name     string
		pw       string
		wantPart string
	}{
		{"too short 7", "1234567", "at least 8"},
		{"exact min 8", "12345678", ""},
		{"exact bcrypt max 72 bytes", strings.Repeat("a", 72), ""},
		{"73 ascii bytes rejected", strings.Repeat("a", 73), "at most 72 bytes"},
		{"101 chars rejected", strings.Repeat("a", 101), "at least 8"},
		{"multibyte utf8 over 72 bytes", strings.Repeat("é", 37), "at most 72 bytes"}, // 37 chars = 74 bytes
		{"multibyte utf8 exact 72 bytes", strings.Repeat("é", 36), ""},                // 36 chars = 72 bytes
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e Errors
			e.Password("Password", tc.pw)
			if tc.wantPart == "" {
				if len(e) != 0 {
					t.Fatalf("expected valid password, got %v", e)
				}
				return
			}
			if len(e) == 0 || !strings.Contains(e.Message(), tc.wantPart) {
				t.Fatalf("expected error containing %q, got %v", tc.wantPart, e)
			}
		})
	}
}
