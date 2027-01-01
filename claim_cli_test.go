package supagents_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/go-claims"
)

var modCLI = claims.Module{
	Title:       "CLI Contract",
	Description: "Help, version, exit codes, JSON envelopes, environment overrides, and color controls.",
}

func TestClaimCLIExitCodesAndHelp(t *testing.T) {
	t.Parallel()
	modCLI.Test(t, claims.Spec{
		ID:          "CLI-EXIT",
		Title:       "CLI honors side-effect-free help, version, and POSIX exit codes",
		Description: "Bare invocations, invalid flags, and `--source-dir` without `--scope` exit 2; `--help` and `--version` exit 0 without touching disk.",
		Tags:        []string{"cli", "exit-codes"},
		Requires:    []string{"ARCH-BOUNDARIES"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		if res := runCLI(c, dir, nil); res.code != 2 || res.stdout != "" {
			c.Fatalf("bare got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "--version"); res.code != 0 || !strings.HasPrefix(strings.TrimSpace(res.stdout), "supagents version ") {
			c.Fatalf("version got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "--help"); res.code != 0 || !strings.Contains(res.stdout, "build") {
			c.Fatalf("help got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "build", "--scope", "invalid"); res.code != 2 {
			c.Fatalf("invalid scope exit %d, want 2", res.code)
		}
		if res := runCLI(c, dir, nil, "build", "--source-dir", dir); res.code != 2 {
			c.Fatalf("--source-dir without --scope exit %d, want 2", res.code)
		}
		if res := runCLI(c, dir, nil, "build", "--no-such-flag"); res.code != 2 {
			c.Fatalf("unknown flag exit %d, want 2", res.code)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			c.Fatalf("side-effect-free commands mutated dir: %v (err=%v)", entries, err)
		}
	})
}

func TestClaimCLIJSONAndEnvOverrides(t *testing.T) {
	t.Parallel()
	modCLI.Test(t, claims.Spec{
		ID:          "CLI-JSON",
		Title:       "Commands emit stable JSON envelopes and honor env overrides",
		Description: "Supports unified `--json` output across commands and picks up `SUPAGENTS_SCOPE`, `SUPAGENTS_CONFIG`, and `SUPAGENTS_SOURCE_DIR`.",
		Tags:        []string{"cli", "json", "env"},
		Requires:    []string{"CLI-EXIT", "COMP-ALL"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		cfg := filepath.Join(dir, "custom.yaml")
		srcDir := filepath.Join(dir, "sources")
		writeClaimFile(c, cfg, "targets:\n  CLAUDE:\n    project_path: custom_claude\n")
		srcFile := filepath.Join(srcDir, "agent.md")
		writeClaimFile(c, srcFile, "---\nname: agent\nCLAUDE: {}\n---\nBody.\n")

		env := []string{
			"SUPAGENTS_SCOPE=project",
			"SUPAGENTS_CONFIG=" + cfg,
			"SUPAGENTS_SOURCE_DIR=" + srcDir,
		}
		initRes := runCLI(c, dir, env, "init", "draft", "-t", "claude", "--dry-run", "--json")
		if initRes.code != 0 {
			c.Fatalf("init exit %d: %s", initRes.code, initRes.stderr)
		}
		var initPayload map[string]any
		if err := json.Unmarshal([]byte(initRes.stdout), &initPayload); err != nil {
			c.Fatalf("invalid init JSON: %v\n%s", err, initRes.stdout)
		}
		dryRun, _ := initPayload["dry_run"].(bool)
		if ok, _ := initPayload["ok"].(bool); !ok || initPayload["command"] != "init" || !dryRun {
			c.Fatalf("unexpected init envelope: %+v", initPayload)
		}

		badRes := runCLI(c, dir, env, "build", "--json", "--unknown-flag")
		if badRes.code != 2 || badRes.stdout != "" {
			c.Fatalf("bad --json got code=%d stdout=%q stderr=%q", badRes.code, badRes.stdout, badRes.stderr)
		}
		var errEnv map[string]any
		if err := json.Unmarshal([]byte(badRes.stderr), &errEnv); err != nil {
			c.Fatalf("invalid stderr JSON error envelope: %v\n%s", err, badRes.stderr)
		}
		if errEnv["error_code"] != "usage_error" || errEnv["message"] == "" {
			c.Fatalf("unexpected error envelope: %+v", errEnv)
		}

		emptyColorRes := runCLI(c, dir, env, "list", "--json", "--color=")
		if emptyColorRes.code != 2 || emptyColorRes.stdout != "" {
			c.Fatalf("empty --color= with --json got code=%d stdout=%q stderr=%q", emptyColorRes.code, emptyColorRes.stdout, emptyColorRes.stderr)
		}
		var colorErrEnv map[string]any
		if err := json.Unmarshal([]byte(emptyColorRes.stderr), &colorErrEnv); err != nil {
			c.Fatalf("invalid stderr JSON for empty --color=: %v\n%s", err, emptyColorRes.stderr)
		}
		if colorErrEnv["error_code"] != "usage_error" {
			c.Fatalf("unexpected empty --color= error envelope: %+v", colorErrEnv)
		}

		res := runCLI(c, dir, env, "build", "--strict", "--json")
		if res.code != 0 {
			c.Fatalf("build exit %d: %s", res.code, res.stderr)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &payload); err != nil {
			c.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
		}
		if ok, _ := payload["ok"].(bool); !ok || payload["command"] != "build" || payload["scope"] != "project" {
			c.Fatalf("unexpected envelope: %+v", payload)
		}
		written, _ := payload["written"].([]any)
		if len(written) != 1 {
			c.Fatalf("env override ignored: %+v", written)
		}
		first, _ := written[0].(string)
		if !strings.Contains(first, "custom_claude") {
			c.Fatalf("env override ignored: %+v", written)
		}
		if _, exists := payload["obsolete"]; exists {
			c.Fatalf("build --json must omit obsolete: %+v", payload)
		}
		if _, exists := payload["orphan_scan_skipped"]; exists {
			c.Fatalf("build --json must omit orphan_scan_skipped: %+v", payload)
		}

		listRes := runCLI(c, dir, env, "list", "--json")
		if listRes.code != 0 {
			c.Fatalf("list exit %d: %s", listRes.code, listRes.stderr)
		}
		var listEnv map[string]any
		if err := json.Unmarshal([]byte(listRes.stdout), &listEnv); err != nil {
			c.Fatalf("list invalid JSON: %v\n%s", err, listRes.stdout)
		}
		if ok, _ := listEnv["ok"].(bool); !ok || listEnv["command"] != "list" || listEnv["scope"] != "project" {
			c.Fatalf("list unexpected JSON envelope: %+v", listEnv)
		}
		mappings, _ := listEnv["mappings"].([]any)
		if len(mappings) != 1 {
			c.Fatalf("list mappings = %+v, want 1", mappings)
		}
		mapping, _ := mappings[0].(map[string]any)
		if mapping["source"] != srcFile {
			c.Fatalf("list mappings[0].source = %v, want %q", mapping["source"], srcFile)
		}
		if warns, ok := listEnv["warnings"].([]any); !ok || len(warns) != 0 {
			c.Fatalf("list warnings = %#v, want empty array", listEnv["warnings"])
		}
		if errs, ok := listEnv["errors"].([]any); !ok || len(errs) != 0 {
			c.Fatalf("list errors = %#v, want empty array", listEnv["errors"])
		}

		checkRes := runCLI(c, dir, env, "check", "--strict", "--json")
		if checkRes.code != 0 {
			c.Fatalf("check exit %d: %s", checkRes.code, checkRes.stderr)
		}
		var checkEnv map[string]any
		if err := json.Unmarshal([]byte(checkRes.stdout), &checkEnv); err != nil {
			c.Fatalf("check invalid JSON: %v\n%s", err, checkRes.stdout)
		}
		if ok, _ := checkEnv["ok"].(bool); !ok || checkEnv["command"] != "check" || checkEnv["scope"] != "project" {
			c.Fatalf("check unexpected JSON envelope: %+v", checkEnv)
		}
		if _, exists := checkEnv["dry_run"]; exists {
			c.Fatalf("check --json must omit dry_run: %+v", checkEnv)
		}
		if _, exists := checkEnv["written"]; exists {
			c.Fatalf("check --json must omit written: %+v", checkEnv)
		}
		for _, field := range []string{"changed", "unchanged", "obsolete", "orphan_scan_skipped"} {
			if _, exists := checkEnv[field]; !exists {
				c.Fatalf("check --json missing %q: %+v", field, checkEnv)
			}
		}

		cleanRes := runCLI(c, dir, env, "clean", "--dry-run", "--json")
		if cleanRes.code != 0 {
			c.Fatalf("clean exit %d: %s", cleanRes.code, cleanRes.stderr)
		}
		var cleanEnv map[string]any
		if err := json.Unmarshal([]byte(cleanRes.stdout), &cleanEnv); err != nil {
			c.Fatalf("clean invalid JSON: %v\n%s", err, cleanRes.stdout)
		}
		if ok, _ := cleanEnv["ok"].(bool); !ok || cleanEnv["command"] != "clean" || cleanEnv["scope"] != "project" {
			c.Fatalf("clean unexpected JSON envelope: %+v", cleanEnv)
		}
		if errs, ok := cleanEnv["errors"].([]any); !ok || len(errs) != 0 {
			c.Fatalf("clean errors = %#v, want empty array", cleanEnv["errors"])
		}

		writeClaimFile(c, srcFile, "---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n")
		warnListRes := runCLI(c, dir, env, "list", "--json")
		if warnListRes.code != 0 {
			c.Fatalf("list with warning exit %d: %s", warnListRes.code, warnListRes.stderr)
		}
		var warnListEnv map[string]any
		if err := json.Unmarshal([]byte(warnListRes.stdout), &warnListEnv); err != nil {
			c.Fatalf("warn list invalid JSON: %v\n%s", err, warnListRes.stdout)
		}
		if warns, ok := warnListEnv["warnings"].([]any); !ok || len(warns) != 1 {
			c.Fatalf("warn list warnings = %#v, want 1 warning", warnListEnv["warnings"])
		}
	})
}
