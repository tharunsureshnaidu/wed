package migrations

import (
	"io/fs"
	"sort"
	"strings"
	"testing"
)

func TestMigrationFilenamesUniquePrefix(t *testing.T) {
	entries, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("expected embedded SQL migrations")
	}
	sort.Strings(entries)

	// Historical duplicate 050_ files already shipped in production schema_migrations
	// and cannot be renamed without re-running 050_review_approval_status.sql.
	grandfathered050 := map[string]bool{
		"050_platform_coupons.sql":       true,
		"050_review_approval_status.sql": true,
	}

	seen := map[string]string{}
	for _, name := range entries {
		prefix, _, ok := strings.Cut(name, "_")
		if !ok || len(prefix) != 3 {
			t.Fatalf("migration %q must start with a 3-digit numeric prefix", name)
		}
		if prev, exists := seen[prefix]; exists {
			if prefix == "050" && grandfathered050[name] && grandfathered050[prev] {
				continue
			}
			t.Fatalf("duplicate migration prefix %s: %q and %q", prefix, prev, name)
		}
		seen[prefix] = name
	}
}
