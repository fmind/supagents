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

	supagents "github.com/fmind/supagents/v3"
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
	probeAgentName = "supagents-compatibility-reviewer"
	probeTimeout   = 30 * time.Second
)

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
			if ok := probeHost(ctx, spec, cmdPath, project, probeHome, &rec); !ok {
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
	if utf8.RuneCountInString(msg) > 120 {
		msg = string([]rune(msg)[:120])
	}
	return msg
}

func withHomeEnv(base []string, home string) []string {
	env := make([]string, 0, len(base)+2)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (strings.EqualFold(k, "HOME") || strings.EqualFold(k, "USERPROFILE")) {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+home, "USERPROFILE="+home)
}

func probeHost(ctx context.Context, spec hostSpec, cmdPath, project, probeHome string, rec *Record) bool {
	verOut, verErr, timedOut, err := runBounded(ctx, cmdPath, []string{"--version"}, project, nil)
	if err != nil {
		if !timedOut && isUnconfiguredMiseShim(cmdPath, verErr) {
			return true
		}
		rec.ProbeError = formatProbeError(timedOut, err)
		return false
	}
	lines := strings.Split(strings.TrimSpace(verOut), "\n")
	if len(lines) > 0 && lines[0] != "" {
		rec.Version = lines[0]
	}
	if len(spec.Discovery) == 0 {
		return true
	}
	var env []string
	if spec.Target == "AGY" {
		env = withHomeEnv(os.Environ(), probeHome)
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
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	return stdout.String(), stderr.String(), errors.Is(ctx.Err(), context.DeadlineExceeded), err
}
