package service

import "testing"

// The ack token is the only credential on a public endpoint, so it must be
// unique and long enough not to be guessable.
func TestAckTokensAreUniqueAndUrlSafe(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		tok, err := newAckToken()
		if err != nil {
			t.Fatal(err)
		}
		if len(tok) < 32 {
			t.Fatalf("token too short (%d chars): %q", len(tok), tok)
		}
		if seen[tok] {
			t.Fatalf("duplicate token generated: %q", tok)
		}
		seen[tok] = true
		for _, c := range tok {
			ok := c == '-' || c == '_' ||
				(c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			if !ok {
				// A token that needs escaping breaks the link in a plain-text SMS.
				t.Fatalf("token has non-URL-safe char %q in %q", c, tok)
			}
		}
	}
}

// Only OWNER and ADMIN are chased; the customer's copy is informational.
func TestChasedRoles(t *testing.T) {
	for role, want := range map[string]bool{"OWNER": true, "ADMIN": true, "CUSTOMER": false} {
		if got := chased(role); got != want {
			t.Errorf("chased(%q) = %v, want %v", role, got, want)
		}
	}
}

func TestChasedNotificationStopsAtMaxAttempts(t *testing.T) {
	if !shouldFinishAfterSend("CUSTOMER", 0, 10) {
		t.Fatal("customer notification should finish after first send")
	}
	if shouldFinishAfterSend("OWNER", 0, 10) {
		t.Fatal("owner chase attempt 1/10 should continue retrying")
	}
	if shouldFinishAfterSend("ADMIN", 8, 10) {
		t.Fatal("admin chase attempt 9/10 should continue retrying")
	}
	if !shouldFinishAfterSend("OWNER", 9, 10) {
		t.Fatal("owner chase attempt 10/10 must terminate rather than looping forever")
	}
	if !shouldFinishAfterSend("ADMIN", 9, 10) {
		t.Fatal("admin chase attempt 10/10 must terminate rather than looping forever")
	}
}
