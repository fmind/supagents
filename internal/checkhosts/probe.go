// Package checkhosts probes installed coding-harness CLIs against a synthetic
// compiled reviewer profile without executing any model calls.
package checkhosts

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	supagents "github.com/fmind/supagents/v4"
	"github.com/fmind/supagents/v4/internal/fsutil"
)

type hostSpec struct {
	Target     string
	Executable string
	Discovery  []string
}

var hosts = []hostSpec{
	{Target: "AGY", Executable: "agy", Discovery: []string{"agent"}},
	{Target: "CLAUDE", Executable: "claude"},
	{Target: "CODEX", Executable: "codex"},
	{Target: "COPILOT", Executable: "copilot"},
	{Target: "CURSOR", Executable: "cursor-agent"},
	{Target: "FACTORY", Executable: "droid"},
	{Target: "GEMINI", Executable: "gemini"},
	{Target: "GROK", Executable: "grok", Discovery: []string{"inspect", "--json"}},
	{Target: "KILO", Executable: "kilo"},
	{Target: "KIRO", Executable: "kiro-cli"},
	{Target: "OPENCODE", Executable: "opencode", Discovery: []string{"debug", "agents", "--standalone"}},
	{Target: "PI", Executable: "pi"},
	{Target: "VIBE", Executable: "vibe"},
}

var allowedEnvKeys = map[string]bool{
	"PATH":       true,
	"LANG":       true,
	"LC_ALL":     true,
	"LC_CTYPE":   true,
	"TERM":       true,
	"TMPDIR":     true,
	"TEMP":       true,
	"TMP":        true,
	"SYSTEMROOT": true,
	"COMSPEC":    true,
	"PATHEXT":    true,
	"WINDIR":     true,
}

// Record captures the structured probe result emitted for one harness.
type Record struct {
	Target             string `json:"target"`
	Compiled           bool   `json:"compiled"`
	Version            string `json:"version"`
	Discovery          string `json:"discovery"`
	RuntimePermissions string `json:"runtime_permissions"`
	Scope              string `json:"scope"`
	ProbeError         string `json:"probe_error,omitempty"`
}

const (
	probeAgentName      = "supagents-compatibility-reviewer"
	probeTimeout        = 30 * time.Second
	maxProbeOutputBytes = 1 << 20
	maxVersionRunes     = 120
)

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		return origLen, nil
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	_, err := b.buf.Write(p)
	if err != nil {
		return 0, err
	}
	return origLen, nil
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}

func isUnconfiguredMiseShim(command, stderr string) bool {
	if !strings.Contains(filepath.ToSlash(command), "mise/shims") {
		return false
	}
	return strings.Contains(stderr, "No version is set for shim:")
}

// Probe compiles examplePath in a disposable project and checks installed host CLIs.
func Probe(ctx context.Context, examplePath string, out io.Writer) (bool, error) {
	raw, err := os.ReadFile(examplePath) //nolint:gosec // G304: caller supplies repository example path
	if err != nil {
		return false, err
	}
	exampleText := string(raw)
	if !strings.Contains(exampleText, "name: reviewer\n") {
		return false, errors.New("examples/reviewer.md must contain 'name: reviewer'")
	}

	project, err := os.MkdirTemp("", "supagents-hosts-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(project) }()

	srcDir := filepath.Join(project, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		return false, err
	}
	synthetic := strings.Replace(exampleText, "name: reviewer\n", "name: "+probeAgentName+"\n", 1)
	if err := os.WriteFile(filepath.Join(srcDir, probeAgentName+".md"), []byte(synthetic), 0o600); err != nil { //nolint:gosec // G703: path is inside freshly created temp directory
		return false, err
	}

	built := supagents.Build(supagents.Options{
		Scope:  supagents.ScopeProject,
		Config: supagents.DefaultConfig(),
		CWD:    project,
		Strict: true,
	})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || built.WarningCount() > 0 {
		return false, errors.New("synthetic compatibility source did not compile cleanly")
	}

	// Standalone `agy agent` lists global profiles; compile into a disposable HOME.
	probeHome := filepath.Join(project, "home")
	targets := supagents.DefaultTargets()
	agy := targets["AGY"]
	agy.GlobalPath = filepath.Join(probeHome, ".gemini", "config", "agents")
	targets["AGY"] = agy
	agyCfg, err := supagents.NewConfig(targets, nil)
	if err != nil {
		return false, err
	}
	globalBuild := supagents.Build(supagents.Options{
		Scope:     supagents.ScopeGlobal,
		Config:    agyCfg,
		CWD:       project,
		SourceDir: srcDir,
		Targets:   map[string]bool{"AGY": true},
		Strict:    true,
	})
	if len(globalBuild.FatalErrors) > 0 || globalBuild.ErrorCount() > 0 || globalBuild.WarningCount() > 0 {
		return false, errors.New("synthetic global AGY profile did not compile cleanly")
	}

	env := probeEnv(os.Environ(), probeHome)
	passed := true
	for _, spec := range hosts {
		scope := "project"
		if spec.Target == "AGY" {
			scope = "global"
		}
		rec := Record{
			Target:             spec.Target,
			Compiled:           true,
			Version:            "unavailable",
			Discovery:          "not tested",
			RuntimePermissions: "not tested",
			Scope:              scope,
		}
		if cmdPath, lookErr := exec.LookPath(spec.Executable); lookErr == nil {
			if ok := probeHost(ctx, spec, cmdPath, project, env, &rec); !ok {
				passed = false
			}
		}
		if err := json.MarshalWrite(out, rec); err != nil {
			return false, err
		}
		if _, err := io.WriteString(out, "\n"); err != nil {
			return false, err
		}
	}
	return passed, nil
}

func formatProbeError(timedOut bool, err error) string {
	if timedOut {
		return "timeout"
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Sprintf("exit status %d", exitErr.ExitCode())
	}
	msg := strings.TrimSpace(err.Error())
	if utf8.RuneCountInString(msg) > maxVersionRunes {
		msg = string([]rune(msg)[:maxVersionRunes])
	}
	return msg
}

func sanitizeVersion(raw string) string {
	var b strings.Builder
	count := 0
	for _, r := range raw {
		if count >= maxVersionRunes {
			break
		}
		switch {
		case r == 0x1b:
			b.WriteString(`\x1b`)
		case fsutil.IsControlRune(r):
			_, _ = fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
		count++
	}
	return b.String()
}

func envLookup(base []string, name string) string {
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func probeEnv(base []string, probeHome string) []string {
	out := make([]string, 0, len(allowedEnvKeys)+12)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok && allowedEnvKeys[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	realHome := envLookup(base, "HOME")
	if realHome == "" {
		realHome = envLookup(base, "USERPROFILE")
	}
	if realHome == "" {
		realHome, _ = os.UserHomeDir()
	}
	miseDefaults := [][2]string{
		{"MISE_DATA_DIR", filepath.Join(".local", "share", "mise")},
		{"MISE_STATE_DIR", filepath.Join(".local", "state", "mise")},
		{"MISE_CONFIG_DIR", filepath.Join(".config", "mise")},
		{"MISE_CACHE_DIR", filepath.Join(".cache", "mise")},
	}
	for _, pair := range miseDefaults {
		val := envLookup(base, pair[0])
		if val == "" && realHome != "" {
			val = filepath.Join(realHome, pair[1])
		}
		if val != "" {
			out = append(out, pair[0]+"="+val)
		}
	}
	return append(out,
		"MISE_AUTO_INSTALL=false",
		"MISE_NOT_FOUND_AUTO_INSTALL=false",
		"HOME="+probeHome,
		"USERPROFILE="+probeHome,
		"XDG_CONFIG_HOME="+filepath.Join(probeHome, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(probeHome, ".cache"),
		"XDG_STATE_HOME="+filepath.Join(probeHome, ".local", "state"),
	)
}

func probeHost(ctx context.Context, spec hostSpec, cmdPath, project string, env []string, rec *Record) bool {
	verOut, verErr, timedOut, err := runBounded(ctx, cmdPath, []string{"--version"}, project, env)
	if err != nil {
		if !timedOut && isUnconfiguredMiseShim(cmdPath, verErr) {
			return true
		}
		rec.ProbeError = formatProbeError(timedOut, err)
		return false
	}
	lines := strings.Split(strings.TrimSpace(verOut), "\n")
	if len(lines) > 0 && lines[0] != "" {
		rec.Version = sanitizeVersion(lines[0])
	}
	if len(spec.Discovery) == 0 {
		return true
	}
	discOut, discErr, timedOut, err := runBounded(ctx, cmdPath, spec.Discovery, project, env)
	if err != nil {
		if !timedOut && isUnconfiguredMiseShim(cmdPath, discErr) {
			return true
		}
		rec.ProbeError = formatProbeError(timedOut, err)
		return false
	}
	if strings.Contains(discOut, probeAgentName) {
		rec.Discovery = "passed"
		return true
	}
	rec.Discovery = "failed"
	return false
}

func runBounded(parent context.Context, bin string, args []string, dir string, env []string) (stdoutStr, stderrStr string, timedOut bool, err error) {
	ctx, cancel := context.WithTimeout(parent, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // G204: fixed host binary list
	cmd.Dir = dir
	cmd.Env = env
	stdout := &limitedBuffer{limit: maxProbeOutputBytes}
	stderr := &limitedBuffer{limit: maxProbeOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	return stdout.String(), stderr.String(), errors.Is(ctx.Err(), context.DeadlineExceeded), err
}
