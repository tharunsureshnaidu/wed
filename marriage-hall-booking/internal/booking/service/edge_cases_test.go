package service

import (
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestValidateGuestAndKeyEdgeCases(t *testing.T) {
	if err := validateGuestAndKey(strPtr("Alice"), strPtr("alice@example.com"), strPtr("+919876543210"), "key-1"); err != nil {
		t.Fatalf("expected valid input, got %v", err)
	}
	cases := []struct {
		name               string
		gName, gMail, gPh  *string
		key                string
	}{
		{"name too long", strPtr(strings.Repeat("a", 101)), nil, nil, ""},
		{"email too long", nil, strPtr(strings.Repeat("a", 95) + "@x.com"), nil, ""},
		{"invalid email", nil, strPtr("not-an-email"), nil, ""},
		{"invalid phone", nil, nil, strPtr("0987654321"), ""},
		{"phone too long", nil, nil, strPtr("+91" + strings.Repeat("9", 18)), ""},
		{"idempotentKey too long", nil, nil, nil, strings.Repeat("k", 101)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateGuestAndKey(tc.gName, tc.gMail, tc.gPh, tc.key); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestValidateUniqueUUIDsEdgeCases(t *testing.T) {
	const u1 = "a0000000-0000-0000-0000-000000000001"
	const u2 = "a0000000-0000-0000-0000-000000000002"

	if err := validateUniqueUUIDs("packageIds", nil); err != nil {
		t.Fatalf("nil list should pass: %v", err)
	}
	if err := validateUniqueUUIDs("packageIds", []string{u1, u2}); err != nil {
		t.Fatalf("unique valid list should pass: %v", err)
	}
	if err := validateUniqueUUIDs("packageIds", []string{u1, strings.ToUpper(u1)}); err == nil {
		t.Fatal("duplicate case-insensitive UUID must fail")
	}
	if err := validateUniqueUUIDs("packageIds", []string{"bad-uuid"}); err == nil {
		t.Fatal("invalid UUID must fail")
	}
}
