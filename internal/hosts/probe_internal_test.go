package hosts

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	supagents "github.com/fmind/supagents/v7"
	"github.com/fmind/supagents/v7/internal/targets"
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

func TestProbeEnvScrubsSecretsAndIsolatesHome(t *testing.T) {
	t.Parallel()
	base := []string{
		"PATH=/usr/bin",
		"HOME=/old/home",
		"USERPROFILE=/old/win",
		"ANTHROPIC_API_KEY=sk-secret",
		"GH_TOKEN=ghp-secret",
		"AWS_SECRET_ACCESS_KEY=aws-secret",
	}
	got := probeEnv(base, "/new/home")
	var hasAutoInstallFalse bool
	homeCount, userProfileCount := 0, 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") || strings.HasPrefix(kv, "GH_TOKEN=") || strings.HasPrefix(kv, "AWS_SECRET_ACCESS_KEY=") {
			t.Fatalf("secret leaked into probeEnv: %s", kv)
		}
		if kv == "MISE_AUTO_INSTALL=false" {
			hasAutoInstallFalse = true
		}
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
	if homeCount != 1 || userProfileCount != 1 || !hasAutoInstallFalse {
		t.Fatalf("unexpected probeEnv: %v", got)
	}
}

func TestSanitizeVersionAndLimitedBuffer(t *testing.T) {
	t.Parallel()
	got := sanitizeVersion("v1.0 \x1b[31m\u202e" + strings.Repeat("x", 200))
	if strings.Contains(got, "\x1b") || strings.Contains(got, "\u202e") {
		t.Fatalf("control/bidi leaked into version: %q", got)
	}
	if !strings.HasPrefix(got, `v1.0 \x1b[31m\u202E`) {
		t.Fatalf("unexpected escaped prefix: %q", got)
	}
	lb := &limitedBuffer{limit: 8}
	n, err := lb.Write([]byte("0123456789abcdef"))
	if err != nil || n != 16 || lb.String() != "01234567" {
		t.Fatalf("limitedBuffer = (%d, %v, %q)", n, err, lb.String())
	}
}

func TestIsUnconfiguredMiseShimAndFormatProbeError(t *testing.T) {
	t.Parallel()
	if !isUnconfiguredMiseShim("/home/user/.local/share/mise/shims/vibe", "mise ERROR No version is set for shim: vibe") {
		t.Fatal("expected unconfigured mise shim match")
	}
	if isUnconfiguredMiseShim("/usr/bin/vibe", "No version is set for shim: vibe") {
		t.Fatal("non-mise path must not match shim detector")
	}
	if isUnconfiguredMiseShim("/home/user/.local/share/mise/shims/vibe", "other error") {
		t.Fatal("unrelated stderr must not match shim detector")
	}
	if got := formatProbeError(true, errors.New("ignored")); got != "timeout" {
		t.Fatalf("formatProbeError(timeout) = %q, want timeout", got)
	}
}

func TestHostsParityWithDefaultTargets(t *testing.T) {
	t.Parallel()
	got := make([]string, 0, len(targets.Bundled))
	for _, spec := range targets.Bundled {
		if spec.Executable == "" {
			t.Errorf("bundled target %q missing executable", spec.Name)
		}
		got = append(got, spec.Name)
	}
	slices.Sort(got)
	want := supagents.DefaultConfig().TargetNames()
	if !slices.Equal(want, got) {
		t.Fatalf("targets.Bundled names = %v, want %v", got, want)
	}
}
