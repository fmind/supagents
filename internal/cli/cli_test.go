package cli_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fmind/supagents/v3/internal/cli"
)

func runInDir(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(dir)
	var out, errBuf bytes.Buffer
	code = cli.Run(t.Context(), append([]string{"supagents"}, args...), strings.NewReader(""), &out, &errBuf, "3.0.0")
	return code, out.String(), errBuf.String()
}

func TestBareVersionAndHelp(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	code, out, errOut := runInDir(t, dir)
	if code != 2 || errOut == "" || out != "" {
		t.Fatalf("bare got code=%d out=%q err=%q", code, out, errOut)
	}
	for _, want := range []string{"build", "check", "clean", "init", "list"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("bare stderr help missing %q:\n%s", want, errOut)
		}
	}
	code, out, errOut = runInDir(t, dir, "--version")
	if code != 0 || strings.TrimSpace(out) != "supagents 3.0.0" || errOut != "" {
		t.Fatalf("version got code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runInDir(t, dir, "--help")
	if code != 0 || !strings.Contains(out, "build") || !strings.Contains(out, "check") || errOut != "" {
		t.Fatalf("help got code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestUnknownCommandAndFlagConflicts(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	code, _, errOut := runInDir(t, dir, "bogus")
	if code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown cmd got code=%d err=%q", code, errOut)
	}
	code, _, _ = runInDir(t, dir, "build", "--global", "--project")
	if code != 2 {
		t.Fatalf("global+project got code=%d, want 2", code)
	}
	code, _, _ = runInDir(t, dir, "build", "--dry-run", "--check")
	if code != 2 {
		t.Fatalf("dry-run+check got code=%d, want 2", code)
	}
	code, _, _ = runInDir(t, dir, "init", "BAD_NAME", "--project")
	if code != 2 {
		t.Fatalf("invalid init name got code=%d, want 2", code)
	}
	code, _, _ = runInDir(t, dir, "init", "ok", "--project", "-t", "TYPO")
	if code != 2 {
		t.Fatalf("unknown target got code=%d, want 2", code)
	}
	code, out, errOut := runInDir(t, dir, "list", "--version", "--project")
	if code != 2 || out != "" || errOut == "" {
		t.Fatalf("subcommand --version got code=%d out=%q err=%q, want code=2", code, out, errOut)
	}
}

func TestJSONWorkflowAcrossCommands(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	code, out, _ := runInDir(t, dir, "init", "reviewer", "--project", "-t", "claude", "-t", "codex", "--json")
	if code != 0 {
		t.Fatalf("init failed: %d %s", code, out)
	}
	var initEnv map[string]any
	if err := json.Unmarshal([]byte(out), &initEnv); err != nil {
		t.Fatalf("invalid init JSON: %v\n%s", err, out)
	}
	if ok, _ := initEnv["ok"].(bool); !ok || initEnv["command"] != "init" {
		t.Fatalf("unexpected init JSON: %+v", initEnv)
	}

	code, out, _ = runInDir(t, dir, "list", "--project", "--json")
	if code != 0 {
		t.Fatalf("list failed: %d", code)
	}
	var listEnv map[string]any
	if err := json.Unmarshal([]byte(out), &listEnv); err != nil || listEnv["command"] != "list" {
		t.Fatalf("unexpected list JSON: %v %s", err, out)
	}

	code, out, _ = runInDir(t, dir, "build", "--project", "--strict", "--json")
	if code != 0 {
		t.Fatalf("build failed: %d", code)
	}
	var buildEnv map[string]any
	if err := json.Unmarshal([]byte(out), &buildEnv); err != nil || buildEnv["command"] != "build" {
		t.Fatalf("unexpected build JSON: %v %s", err, out)
	}

	code, out, _ = runInDir(t, dir, "check", "--project", "--strict", "--json")
	if code != 0 {
		t.Fatalf("check failed: %d", code)
	}
	var checkEnv map[string]any
	if err := json.Unmarshal([]byte(out), &checkEnv); err != nil {
		t.Fatalf("unexpected check JSON: %v %s", err, out)
	}
	if ok, _ := checkEnv["ok"].(bool); !ok {
		t.Fatalf("unexpected check JSON: %+v", checkEnv)
	}

	if err := os.Remove(filepath.Join(dir, ".agents", "supagents", "reviewer.md")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runInDir(t, dir, "clean", "--project", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("clean dry-run failed: %d", code)
	}
	var cleanEnv map[string]any
	if err := json.Unmarshal([]byte(out), &cleanEnv); err != nil {
		t.Fatalf("unexpected clean JSON: %v %s", err, out)
	}
	if dryRun, _ := cleanEnv["dry_run"].(bool); !dryRun {
		t.Fatalf("unexpected clean JSON: %+v", cleanEnv)
	}
}

func TestAutoGlobalCleanRequiresConsent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	work := t.TempDir()

	srcDir := filepath.Join(home, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(srcDir, "agent.md")
	if err := os.WriteFile(src, []byte("---\nname: agent\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runInDir(t, work, "build"); code != 0 {
		t.Fatalf("global build failed: %d %s", code, errOut)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runInDir(t, work, "clean", "--no-input")
	if code != 1 || !strings.Contains(errOut, "refusing to remove") {
		t.Fatalf("expected consent refusal, got code=%d err=%q", code, errOut)
	}
	code, out, _ := runInDir(t, work, "clean", "--yes")
	if code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("expected global clean --yes success, got code=%d out=%q", code, out)
	}
}

func TestSignalExitCodesAndEmptyDiffJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	ctxInt, cancelInt := context.WithCancelCause(t.Context())
	cancelInt(cli.ErrSIGINT)
	var out, errBuf bytes.Buffer
	if code := cli.Run(ctxInt, []string{"supagents", "list", "--project"}, strings.NewReader(""), &out, &errBuf, "3.0.0"); code != 130 {
		t.Fatalf("SIGINT exit code = %d, want 130", code)
	}

	ctxTerm, cancelTerm := context.WithCancelCause(t.Context())
	cancelTerm(cli.ErrSIGTERM)
	if code := cli.Run(ctxTerm, []string{"supagents", "list", "--project"}, strings.NewReader(""), &out, &errBuf, "3.0.0"); code != 143 {
		t.Fatalf("SIGTERM exit code = %d, want 143", code)
	}

	if code, _, errOut := runInDir(t, dir, "init", "reviewer", "--project", "-t", "claude"); code != 0 {
		t.Fatalf("init failed: %d %s", code, errOut)
	}
	if code, _, errOut := runInDir(t, dir, "build", "--project", "--strict"); code != 0 {
		t.Fatalf("build failed: %d %s", code, errOut)
	}
	code, jsonOut, errOut := runInDir(t, dir, "check", "--project", "--diff", "--json")
	if code != 0 {
		t.Fatalf("check --diff --json failed: %d %s", code, errOut)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &env); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, jsonOut)
	}
	diffs, ok := env["diffs"].(map[string]any)
	if !ok || len(diffs) != 0 {
		t.Fatalf("expected empty diffs object in JSON, got %#v (raw=%s)", env["diffs"], jsonOut)
	}
}

func TestSanitizeDiffForTTY(t *testing.T) {
	t.Parallel()
	in := "+ok\n+\x1b[1A\x1b[2Keval\t\x07\u2028\u202e\u2066\u2069\u061c\u200e\u200f"
	got := cli.SanitizeDiffForTTY(in)
	want := `+ok` + "\n" + `+\x1b[1A\x1b[2Keval` + "\t" + `\u0007\u2028\u202E\u2066\u2069\u061C\u200E\u200F`
	if got != want {
		t.Fatalf("SanitizeDiffForTTY = %q, want %q", got, want)
	}
}

func TestUnexpectedPositionalArgsRejected(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	cases := [][]string{
		{"build", "extra", "--project"},
		{"check", "extra", "--project"},
		{"clean", "dry-run", "--project"},
		{"list", "extra", "--project"},
	}
	for _, args := range cases {
		code, _, errOut := runInDir(t, dir, args...)
		if code != 2 || !strings.Contains(errOut, "unexpected argument") {
			t.Fatalf("%v got code=%d err=%q, want code=2 and 'unexpected argument'", args, code, errOut)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("dir mutated after rejected args: %v (err=%v)", entries, err)
	}
}

func TestSanitizeTTYText(t *testing.T) {
	t.Parallel()
	in := "café \x1b[31m\r\n\t\x07\x7f\u0085\u2028\u2029\u061c\u200e\u200f\u202a\u202e\u2066\u2069"
	got := cli.SanitizeTTYText(in)
	want := `café \x1b[31m\u000D\u000A\u0009\u0007\u007F\u0085\u2028\u2029\u061C\u200E\u200F\u202A\u202E\u2066\u2069`
	if got != want {
		t.Fatalf("SanitizeTTYText = %q, want %q", got, want)
	}
	if plain := cli.SanitizeTTYText("plain-agent_01.md"); plain != "plain-agent_01.md" {
		t.Fatalf("SanitizeTTYText altered plain text: %q", plain)
	}
}

func TestEmitJSONEscapesControlsAndTableRuneAlignment(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Raw C1, DEL, and bidi runes in the agent body flow verbatim into --diff --json.
	dirtyBody := "Body \u009b2J \u202espoof \x7fend."
	src := "---\nname: agent\nCLAUDE: {}\n---\n" + dirtyBody + "\n"
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDir(t, dir, "build", "--project", "--diff", "--json")
	if code != 0 {
		t.Fatalf("build --diff --json exited %d: %s", code, errOut)
	}
	for _, raw := range []string{"\u009b", "\u202e", "\x7f"} {
		if strings.Contains(out, raw) {
			t.Fatalf("raw control %q leaked into JSON output: %q", raw, out)
		}
	}
	var payload struct {
		Diffs map[string]string `json:"diffs"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("invalid JSON after control escaping: %v\n%s", err, out)
	}
	foundBody := false
	for _, d := range payload.Diffs {
		if strings.Contains(d, dirtyBody) {
			foundBody = true
		}
	}
	if !foundBody {
		t.Fatalf("decoded diff lost original body text: %+v", payload.Diffs)
	}

	// Non-ASCII target name must align columns by rune count, not byte length.
	cfgPath := filepath.Join(dir, "cfg.yaml")
	cfgYAML := "targets:\n  CAFÉ:\n    global_path: ~/.cafe/agents\n    project_path: .cafe/agents\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	srcUTF8 := "---\nname: agent\nCLAUDE: {}\nCAFÉ: {}\n---\nBody.\n"
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte(srcUTF8), 0o600); err != nil {
		t.Fatal(err)
	}
	code, tableOut, errOut := runInDir(t, dir, "list", "--project", "--config", cfgPath, "--no-color")
	if code != 0 {
		t.Fatalf("list exited %d: %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(tableOut), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 table lines, got %d:\n%s", len(lines), tableOut)
	}
	headerIdx := strings.Index(lines[0], "OUTPUT")
	if headerIdx < 0 {
		t.Fatalf("header missing OUTPUT column: %q", lines[0])
	}
	headerCol := utf8.RuneCountInString(lines[0][:headerIdx])
	for i := 1; i < len(lines); i++ {
		idx := strings.Index(lines[i], dir)
		if idx < 0 {
			t.Fatalf("row %d missing path %q: %q", i, dir, lines[i])
		}
		gotCol := utf8.RuneCountInString(lines[i][:idx])
		if gotCol != headerCol {
			t.Fatalf("row %d OUTPUT column at rune %d, want %d:\n%s", i, gotCol, headerCol, tableOut)
		}
	}
}

func TestColorEnvControls(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	cases := []struct {
		name      string
		env       map[string]string
		args      []string
		wantColor bool
	}{
		{"NO_COLOR disables", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, []string{"list", "--project"}, false},
		{"FORCE_COLOR enables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"list", "--project"}, true},
		{"CLICOLOR_FORCE enables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": "1"}, []string{"list", "--project"}, true},
		{"TERM=dumb disables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": "", "TERM": "dumb"}, []string{"list", "--project"}, false},
		{"--no-color overrides FORCE_COLOR", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"list", "--project", "--no-color"}, false},
		{"--no-color before subcommand overrides FORCE_COLOR", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"--no-color", "list", "--project"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			var out, errBuf bytes.Buffer
			code := cli.Run(t.Context(), append([]string{"supagents"}, tc.args...), strings.NewReader(""), &out, &errBuf, "3.0.0")
			if code != 0 {
				t.Fatalf("%s exited %d: %s", tc.name, code, errBuf.String())
			}
			hasANSI := strings.Contains(out.String(), "\x1b[")
			if hasANSI != tc.wantColor {
				t.Fatalf("%s hasANSI=%v, want %v (out=%q)", tc.name, hasANSI, tc.wantColor, out.String())
			}
		})
	}
}

func TestVersionWithSubcommandRejectsWithoutMutation(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\ndescription: d\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--version", "build", "--project"},
		{"--version", "init", "other", "--project"},
		{"--version", "extra"},
	} {
		code, out, errOut := runInDir(t, dir, args...)
		if code != 2 || out != "" || !strings.HasPrefix(errOut, "supagents: ") {
			t.Fatalf("%v got (code=%d, out=%q, err=%q), want exit 2 with empty stdout", args, code, out, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "agents", "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("--version build mutated disk: stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(srcDir, "other.md")); !os.IsNotExist(err) {
		t.Fatalf("--version init mutated disk: stat err=%v", err)
	}
}

func TestNoColorGlobalOptionAndErrorPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "1")

	code, helpOut, errOut := runInDir(t, dir, "build", "--help")
	if code != 0 || errOut != "" {
		t.Fatalf("build --help got (%d, %q, %q)", code, helpOut, errOut)
	}
	_, globalSection, hasGlobal := strings.Cut(helpOut, "GLOBAL OPTIONS:")
	if !hasGlobal || !strings.Contains(globalSection, "--no-color") {
		t.Fatalf("expected --no-color under GLOBAL OPTIONS in build --help:\n%s", helpOut)
	}

	missingCfg := filepath.Join(dir, "missing.yaml")
	code, _, errNoColor := runInDir(t, dir, "list", "--project", "--no-color", "--config", missingCfg)
	if code != 1 || strings.Contains(errNoColor, "\x1b[") {
		t.Fatalf("operational error with --no-color got (code=%d, err=%q), want code 1 without ANSI", code, errNoColor)
	}

	code, _, errAsValue := runInDir(t, dir, "list", "--project", "--source-dir", "--no-color", "--config", missingCfg)
	if code != 1 || !strings.Contains(errAsValue, "\x1b[") {
		t.Fatalf("operational error with --no-color as flag value got (code=%d, err=%q), want code 1 with ANSI under FORCE_COLOR=1", code, errAsValue)
	}
}
