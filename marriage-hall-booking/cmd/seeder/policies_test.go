package main

import (
	"strings"
	"testing"
)

func TestBuildFacilityPolicies(t *testing.T) {
	expectedTypes := []string{
		"Cancellation policy",
		"Age restriction",
		"ID proof",
		"Are local IDs allowed?",
		"Are unmarried couples allowed?",
		"Is smoking allowed?",
		"Is drinking allowed?",
	}

	for _, venueType := range []string{"MARRIAGE_HALL", "HOTEL"} {
		for variant := 1; variant <= 5; variant++ {
			got := buildFacilityPolicies(venueType, variant)
			if len(got) != len(expectedTypes) {
				t.Fatalf("%s variant %d: got %d policies, want %d", venueType, variant, len(got), len(expectedTypes))
			}
			for i, wantType := range expectedTypes {
				if got[i].PolicyType != wantType {
					t.Errorf("%s variant %d[%d]: policyType = %q, want %q", venueType, variant, i, got[i].PolicyType, wantType)
				}
				if len(got[i].PolicyType) > 30 {
					t.Errorf("%s variant %d[%d]: policyType %q exceeds VARCHAR(30) (%d chars)", venueType, variant, i, got[i].PolicyType, len(got[i].PolicyType))
				}
				if strings.TrimSpace(got[i].Description) == "" {
					t.Errorf("%s variant %d[%d]: description is empty", venueType, variant, i)
				}
			}
		}
	}
}
