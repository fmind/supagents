package checkhosts

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatProbeErrorRuneSafe(t *testing.T) {
	t.Parallel()
	// 119 ASCII bytes + multi-byte rune straddling byte 120.
	msg := strings.Repeat("a", 119) + "ééé"
	got := formatProbeError(false, errors.New(msg))
	if !utf8.ValidString(got) {
		t.Fatalf("formatProbeError produced invalid UTF-8: %q", got)
	}
	if utf8.RuneCountInString(got) > 120 {
		t.Fatalf("formatProbeError rune count = %d, want <= 120", utf8.RuneCountInString(got))
	}
}

func TestWithHomeEnvReplacesDuplicatesAndSetsUserProfile(t *testing.T) {
	t.Parallel()
	base := []string{"PATH=/usr/bin", "HOME=/old/home", "USERPROFILE=/old/win"}
	got := withHomeEnv(base, "/new/home")
	homeCount := 0
	userProfileCount := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "HOME=") {
			homeCount++
			if kv != "HOME=/new/home" {
				t.Errorf("HOME = %q, want HOME=/new/home", kv)
			}
		}
		if strings.HasPrefix(kv, "USERPROFILE=") {
			userProfileCount++
			if kv != "USERPROFILE=/new/home" {
				t.Errorf("USERPROFILE = %q, want USERPROFILE=/new/home", kv)
			}
		}
	}
	if homeCount != 1 || userProfileCount != 1 {
		t.Fatalf("expected exactly 1 HOME and 1 USERPROFILE, got %v", got)
	}
}
