package repository

import (
	"slices"
	"testing"
)

func TestNormalizeKeys(t *testing.T) {
	got := normalizeKeys([]string{" settings ", "", "home", "about_us", "home", "  ", "about_us"})
	want := []string{"about_us", "home", "settings"}
	if !slices.Equal(got, want) {
		t.Fatalf("normalizeKeys = %v, want %v", got, want)
	}
}
