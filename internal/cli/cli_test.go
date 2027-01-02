package cli_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fmind/supagents/v7/internal/cli"
)

const testVersion = "7.0.0"

func TestMain(m *testing.M) {
	xdg, err := os.MkdirTemp("", "supagents-cli-test-xdg-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_CONFIG_HOME", xdg)
	_ = os.Unsetenv("SUPAGENTS_CONFIG")
	_ = os.Unsetenv("SUPAGENTS_SCOPE")
	_ = os.Unsetenv("SUPAGENTS_SOURCE_DIR")
	defer func() { _ = os.RemoveAll(xdg) }()
	m.Run()
}

type ttyReader struct{ io.Reader }

func (ttyReader) IsTTY() bool { return true }

type ttyBuffer struct{ bytes.Buffer }

func (*ttyBuffer) IsTTY() bool { return true }

type cancelOnPromptWriter struct {
	buf      bytes.Buffer
	prompted bool
	cancel   func(error)
}

func (w *cancelOnPromptWriter) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if !w.prompted && bytes.Contains(w.buf.Bytes(), []byte("[y/N]:")) {
		w.prompted = true
		w.cancel(cli.ErrSIGINT)
	}
	return n, err
}

func runInDir(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(dir)
	var out, errBuf bytes.Buffer
	code = cli.Run(t.Context(), append([]string{"supagents"}, args...), strings.NewReader(""), &out, &errBuf, testVersion)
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
	if code != 0 || strings.TrimSpace(out) != "supagents version "+testVersion || errOut != "" {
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
	for _, bad := range [][]string{
		{"build", "--project"},
		{"build", "--global"},
		{"build", "--scope", "bogus"},
		{"build", "--scope="},
		{"build", "--source-dir", dir},
		{"build", "--check"},
		{"init", "BAD_NAME", "--scope", "project"},
		{"init", "ok", "--scope", "project", "-t", "TYPO"},
	} {
		if c, _, _ := runInDir(t, dir, bad...); c != 2 {
			t.Fatalf("%v got code=%d, want 2", bad, c)
		}
	}
	code, out, errOut := runInDir(t, dir, "list", "--version", "--scope", "project")
	if code != 2 || out != "" || errOut == "" {
		t.Fatalf("subcommand --version got code=%d out=%q err=%q, want code=2", code, out, errOut)
	}
}

func TestJSONWorkflowAcrossCommands(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()
	code, out, _ := runInDir(t, dir, "init", "reviewer", "--scope", "project", "-t", "claude", "-t", "codex", "--json")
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

	code, out, _ = runInDir(t, dir, "list", "--scope", "project", "--json")
	if code != 0 {
		t.Fatalf("list failed: %d", code)
	}
	var listEnv map[string]any
	if err := json.Unmarshal([]byte(out), &listEnv); err != nil || listEnv["command"] != "list" {
		t.Fatalf("unexpected list JSON: %v %s", err, out)
	}
	if _, hasItems := listEnv["items"]; hasItems {
		t.Fatalf("list --json must use mappings instead of items: %+v", listEnv)
	}
	if mappings, ok := listEnv["mappings"].([]any); !ok || len(mappings) != 2 {
		t.Fatalf("list --json mappings = %#v, want 2", listEnv["mappings"])
	}
	if errs, ok := listEnv["errors"].([]any); !ok || len(errs) != 0 {
		t.Fatalf("list --json errors = %#v, want empty array", listEnv["errors"])
	}

	code, out, _ = runInDir(t, dir, "build", "--scope", "project", "--strict", "--json")
	if code != 0 {
		t.Fatalf("build failed: %d", code)
	}
	var buildEnv map[string]any
	if err := json.Unmarshal([]byte(out), &buildEnv); err != nil || buildEnv["command"] != "build" {
		t.Fatalf("unexpected build JSON: %v %s", err, out)
	}
	if _, exists := buildEnv["obsolete"]; exists {
		t.Fatalf("build --json must omit obsolete: %+v", buildEnv)
	}
	if _, exists := buildEnv["orphan_scan_skipped"]; exists {
		t.Fatalf("build --json must omit orphan_scan_skipped: %+v", buildEnv)
	}

	code, out, _ = runInDir(t, dir, "check", "--scope", "project", "--strict", "--json")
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
	if _, exists := checkEnv["dry_run"]; exists {
		t.Fatalf("check --json must omit dry_run: %+v", checkEnv)
	}
	if _, exists := checkEnv["written"]; exists {
		t.Fatalf("check --json must omit written: %+v", checkEnv)
	}
	if _, exists := checkEnv["changed"]; !exists {
		t.Fatalf("check --json must emit changed: %+v", checkEnv)
	}

	if err := os.Remove(filepath.Join(dir, ".agents", "supagents", "reviewer.md")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runInDir(t, dir, "clean", "--scope", "project", "--dry-run", "--json")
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
	if errs, ok := cleanEnv["errors"].([]any); !ok || len(errs) != 0 {
		t.Fatalf("clean --json must emit errors: [], got %#v", cleanEnv["errors"])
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
	if code := cli.Run(ctxInt, []string{"supagents", "list", "--scope", "project"}, strings.NewReader(""), &out, &errBuf, testVersion); code != 130 {
		t.Fatalf("SIGINT exit code = %d, want 130", code)
	}

	ctxTerm, cancelTerm := context.WithCancelCause(t.Context())
	cancelTerm(cli.ErrSIGTERM)
	if code := cli.Run(ctxTerm, []string{"supagents", "list", "--scope", "project"}, strings.NewReader(""), &out, &errBuf, testVersion); code != 143 {
		t.Fatalf("SIGTERM exit code = %d, want 143", code)
	}

	if code, _, errOut := runInDir(t, dir, "init", "reviewer", "--scope", "project", "-t", "claude"); code != 0 {
		t.Fatalf("init failed: %d %s", code, errOut)
	}
	if code, _, errOut := runInDir(t, dir, "build", "--scope", "project", "--strict"); code != 0 {
		t.Fatalf("build failed: %d %s", code, errOut)
	}
	code, jsonOut, errOut := runInDir(t, dir, "check", "--scope", "project", "--diff", "--json")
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
		{"build", "extra", "--scope", "project"},
		{"check", "extra", "--scope", "project"},
		{"clean", "dry-run", "--scope", "project"},
		{"list", "extra", "--scope", "project"},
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
	dirtyBody := "Body \u009b2J \u202espoof \x7f<tag>&end."
	src := "---\nname: agent\nCLAUDE: {}\n---\n" + dirtyBody + "\n"
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDir(t, dir, "build", "--scope", "project", "--diff", "--json")
	if code != 0 {
		t.Fatalf("build --diff --json exited %d: %s", code, errOut)
	}
	for _, raw := range []string{"\u009b", "\u202e", "\x7f"} {
		if strings.Contains(out, raw) {
			t.Fatalf("raw control %q leaked into JSON output: %q", raw, out)
		}
	}
	if !strings.Contains(out, "<tag>&end.") {
		t.Fatalf("expected HTML characters unescaped in JSON output, got: %q", out)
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
	code, tableOut, errOut := runInDir(t, dir, "list", "--scope", "project", "--config", cfgPath, "--no-color")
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
		{"NO_COLOR disables", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, []string{"list", "--scope", "project"}, false},
		{"FORCE_COLOR enables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1", "CLICOLOR": ""}, []string{"list", "--scope", "project"}, true},
		{"CLICOLOR_FORCE enables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": "1", "CLICOLOR": ""}, []string{"list", "--scope", "project"}, true},
		{"CLICOLOR=0 disables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": "", "CLICOLOR": "0"}, []string{"list", "--scope", "project"}, false},
		{"TERM=dumb disables", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": "", "TERM": "dumb"}, []string{"list", "--scope", "project"}, false},
		{"--no-color overrides FORCE_COLOR", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"list", "--scope", "project", "--no-color"}, false},
		{"--no-color before subcommand overrides FORCE_COLOR", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"--no-color", "list", "--scope", "project"}, false},
		{"--color=always overrides NO_COLOR", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "", "CLICOLOR_FORCE": ""}, []string{"list", "--scope", "project", "--color=always"}, true},
		{"--color always before subcommand overrides NO_COLOR", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "", "CLICOLOR_FORCE": ""}, []string{"--color", "always", "list", "--scope", "project"}, true},
		{"--color=never overrides FORCE_COLOR", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "1"}, []string{"list", "--scope", "project", "--color=never"}, false},
		{"--no-color beats --color=always", map[string]string{"NO_COLOR": "", "FORCE_COLOR": ""}, []string{"list", "--scope", "project", "--color=always", "--no-color"}, false},
		{"subcommand --color=always overrides root --no-color", map[string]string{"NO_COLOR": "", "FORCE_COLOR": ""}, []string{"--no-color", "list", "--scope", "project", "--color=always"}, true},
		{"subcommand --no-color overrides root --color=always", map[string]string{"NO_COLOR": "", "FORCE_COLOR": ""}, []string{"--color=always", "list", "--scope", "project", "--no-color"}, false},
		{"--color=auto honors non-TTY", map[string]string{"NO_COLOR": "", "FORCE_COLOR": "", "CLICOLOR_FORCE": ""}, []string{"list", "--scope", "project", "--color=auto"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			var out, errBuf bytes.Buffer
			code := cli.Run(t.Context(), append([]string{"supagents"}, tc.args...), strings.NewReader(""), &out, &errBuf, testVersion)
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
		{"--version", "build", "--scope", "project"},
		{"--version", "init", "other", "--scope", "project"},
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
	_, optionsSection, hasOptions := strings.Cut(helpOut, "OPTIONS:")
	if !hasOptions || !strings.Contains(optionsSection, "--color") || !strings.Contains(optionsSection, "--no-color") {
		t.Fatalf("expected --color and --no-color under OPTIONS in build --help:\n%s", helpOut)
	}
	code, rootHelp, errOut := runInDir(t, dir, "--help")
	if code != 0 || errOut != "" || !strings.Contains(rootHelp, "--color") || !strings.Contains(rootHelp, "--no-color") {
		t.Fatalf("root --help missing --color/--no-color: (%d, %q, %q)", code, rootHelp, errOut)
	}

	code, _, errBogus := runInDir(t, dir, "list", "--scope", "project", "--color=bogus")
	if code != 2 || !strings.Contains(errBogus, "invalid --color value") {
		t.Fatalf("bogus --color got (code=%d, err=%q), want code 2", code, errBogus)
	}
	for _, emptyArgs := range [][]string{
		{"list", "--scope", "project", "--color="},
		{"--color=never", "list", "--scope", "project", "--color="},
		{"--color=", "list", "--scope", "project"},
	} {
		ec, _, eErr := runInDir(t, dir, emptyArgs...)
		if ec != 2 || !strings.Contains(eErr, "invalid --color value") {
			t.Fatalf("%v got (code=%d, err=%q), want code 2", emptyArgs, ec, eErr)
		}
	}

	missingCfg := filepath.Join(dir, "missing.yaml")
	code, _, errNoColor := runInDir(t, dir, "list", "--scope", "project", "--no-color", "--config", missingCfg)
	if code != 1 || strings.Contains(errNoColor, "\x1b[") {
		t.Fatalf("operational error with --no-color got (code=%d, err=%q), want code 1 without ANSI", code, errNoColor)
	}

	code, _, errAsValue := runInDir(t, dir, "list", "--scope", "project", "--source-dir", "--no-color", "--config", missingCfg)
	if code != 1 || !strings.Contains(errAsValue, "\x1b[") {
		t.Fatalf("operational error with --no-color as flag value got (code=%d, err=%q), want code 1 with ANSI under FORCE_COLOR=1", code, errAsValue)
	}

	t.Setenv("NO_COLOR", "1")
	t.Setenv("FORCE_COLOR", "")
	code, _, errForceFlag := runInDir(t, dir, "list", "--scope", "project", "--color=always", "--config", missingCfg)
	if code != 1 || !strings.Contains(errForceFlag, "\x1b[") {
		t.Fatalf("operational error with --color=always got (code=%d, err=%q), want code 1 with ANSI despite NO_COLOR=1", code, errForceFlag)
	}

	code, _, errSubOverride := runInDir(t, dir, "--no-color", "list", "--scope", "project", "--color=always", "--config", missingCfg)
	if code != 1 || !strings.Contains(errSubOverride, "\x1b[") {
		t.Fatalf("operational error with subcommand --color=always overriding root --no-color got (code=%d, err=%q), want code 1 with ANSI", code, errSubOverride)
	}
}

func TestJSONErrorEnvelopesAndForcedColorSanitization(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	missingCfg := filepath.Join(dir, "missing.yaml")

	for _, tc := range []struct { //nolint:paralleltest // shares t.Chdir directory
		name     string
		args     []string
		wantExit int
		wantCode string
		wantHint bool
	}{
		{"usage_unknown_flag", []string{"build", "--json", "--unknown-flag"}, 2, "usage_error", true},
		{"usage_removed_build_check", []string{"build", "--json", "--check"}, 2, "usage_error", true},
		{"usage_removed_project_flag", []string{"build", "--json", "--project"}, 2, "usage_error", true},
		{"usage_source_dir_no_scope", []string{"build", "--json", "--source-dir", dir}, 2, "usage_error", true},
		{"usage_bogus_color", []string{"list", "--json", "--color=bogus"}, 2, "usage_error", true},
		{"missing_config", []string{"list", "--scope", "project", "--json", "--config", missingCfg}, 1, "not_found", false},
		{"init_invalid_name", []string{"init", "BAD_NAME", "--scope", "project", "--json"}, 2, "usage_error", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cli.Run(t.Context(), append([]string{"supagents"}, tc.args...), strings.NewReader(""), &out, &errBuf, testVersion)
			if code != tc.wantExit || out.Len() != 0 {
				t.Fatalf("%v got (code=%d, out=%q, err=%q), want exit %d and empty stdout", tc.args, code, out.String(), errBuf.String(), tc.wantExit)
			}
			var env struct {
				ErrorCode string `json:"error_code"`
				Message   string `json:"message"`
				Hint      string `json:"hint"`
			}
			if err := json.Unmarshal(errBuf.Bytes(), &env); err != nil || env.ErrorCode != tc.wantCode || env.Message == "" {
				t.Fatalf("%v unexpected error envelope: %v %+v (%q)", tc.args, err, env, errBuf.String())
			}
			if tc.wantHint && env.Hint == "" {
				t.Fatalf("%v expected hint in envelope: %+v", tc.args, env)
			}
		})
	}

	// Flag value "--json" must NOT activate JSON error envelope.
	var pOut, pErr bytes.Buffer
	pCode := cli.Run(t.Context(), []string{"supagents", "build", "--source-dir", "--json", "extra"}, strings.NewReader(""), &pOut, &pErr, testVersion)
	if pCode != 2 || pOut.Len() != 0 || !strings.HasPrefix(pErr.String(), "supagents: ") {
		t.Fatalf("--source-dir --json got (%d, %q, %q), want plain exit 2", pCode, pOut.String(), pErr.String())
	}

	// Forced ANSI color on non-TTY must still escape untrusted control/bidi runes in diffs.
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\nCLAUDE: {}\n---\nBody \x1b[31m\u202espoof\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var dOut, dErr bytes.Buffer
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("NO_COLOR", "")
	dCode := cli.Run(t.Context(), []string{"supagents", "build", "--scope", "project", "--diff", "--color=always"}, strings.NewReader(""), &dOut, &dErr, testVersion)
	if dCode != 0 {
		t.Fatalf("diff failed: %d %s", dCode, dErr.String())
	}
	if strings.Contains(dOut.String(), "\x1b[31m") || strings.Contains(dOut.String(), "\u202e") {
		t.Fatalf("raw escape/bidi leaked into forced-color diff: %q", dOut.String())
	}
	if !strings.Contains(dOut.String(), `\x1b[31m`) || !strings.Contains(dOut.String(), `\u202E`) {
		t.Fatalf("expected escaped sequences in forced-color diff: %q", dOut.String())
	}

	// Clean with warning-bearing source returns JSON conflict envelope and blocks deletion.
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, cOut, cErr := runInDir(t, dir, "clean", "--scope", "project", "--json")
	if code != 1 || cOut != "" || !strings.Contains(cErr, `"error_code":"conflict"`) {
		t.Fatalf("clean warning JSON got (%d, %q, %q), want conflict envelope", code, cOut, cErr)
	}

	// /dev/null must not be treated as a TTY for interactive consent.
	if devNull, err := os.Open(os.DevNull); err == nil {
		defer func() { _ = devNull.Close() }()
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		gSrcDir := filepath.Join(home, ".agents", "supagents")
		_ = os.MkdirAll(gSrcDir, 0o700)
		gSrc := filepath.Join(gSrcDir, "a.md")
		_ = os.WriteFile(gSrc, []byte("---\nname: a\nCLAUDE: {}\n---\nBody.\n"), 0o600)
		emptyWork := t.TempDir()
		t.Chdir(emptyWork)
		var gOut, gErr bytes.Buffer
		if gc := cli.Run(t.Context(), []string{"supagents", "build"}, devNull, &gOut, &gErr, testVersion); gc != 0 {
			t.Fatalf("global build failed: %d %s", gc, gErr.String())
		}
		_ = os.Remove(gSrc)
		gOut.Reset()
		gErr.Reset()
		if gc := cli.Run(t.Context(), []string{"supagents", "clean", "--json"}, devNull, &gOut, &gErr, testVersion); gc != 1 || gOut.Len() != 0 || !strings.Contains(gErr.String(), `"error_code":"conflict"`) {
			t.Fatalf("clean with /dev/null stdin got (%d, %q, %q), want conflict refusal", gc, gOut.String(), gErr.String())
		}
	}
}

func TestPartialMutationEmitsJSONOnMidRunError(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not enforce POSIX 0o500 directory permissions")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory mode 0o500 permissions")
	}

	// Build: AGY writes first (alphabetical), CLAUDE fails mid-run on read-only dir.
	dir := t.TempDir()
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\ndescription: d\nAGY: {}\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	claudeDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(claudeDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(claudeDir, 0o700) })

	code, out, errOut := runInDir(t, dir, "build", "--scope", "project", "--json")
	if code != 1 {
		t.Fatalf("build partial failure exit = %d, want 1 (out=%q, err=%q)", code, out, errOut)
	}
	var buildPayload struct {
		OK      bool     `json:"ok"`
		Command string   `json:"command"`
		Written []string `json:"written"`
		Errors  []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &buildPayload); err != nil {
		t.Fatalf("expected valid partial JSON on stdout after partial write, got err=%v out=%q", err, out)
	}
	if buildPayload.OK || buildPayload.Command != "build" || len(buildPayload.Written) != 1 || len(buildPayload.Errors) == 0 {
		t.Fatalf("unexpected partial build JSON payload: %+v", buildPayload)
	}

	// Clean: build both targets, delete source, lock .claude/agents so AGY unlinks and CLAUDE fails.
	dir2 := t.TempDir()
	srcDir2 := filepath.Join(dir2, ".agents", "supagents")
	if err := os.MkdirAll(srcDir2, 0o700); err != nil {
		t.Fatal(err)
	}
	srcFile2 := filepath.Join(srcDir2, "agent.md")
	if err := os.WriteFile(srcFile2, []byte("---\nname: agent\ndescription: d\nAGY: {}\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, _, e := runInDir(t, dir2, "build", "--scope", "project"); c != 0 {
		t.Fatalf("setup build failed: %d %s", c, e)
	}
	if err := os.Remove(srcFile2); err != nil {
		t.Fatal(err)
	}
	claudeDir2 := filepath.Join(dir2, ".claude", "agents")
	if err := os.Chmod(claudeDir2, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(claudeDir2, 0o700) })

	code, out, errOut = runInDir(t, dir2, "clean", "--scope", "project", "--json")
	if code != 1 {
		t.Fatalf("clean partial failure exit = %d, want 1 (out=%q, err=%q)", code, out, errOut)
	}
	var cleanPayload struct {
		OK      bool     `json:"ok"`
		Command string   `json:"command"`
		Removed []string `json:"removed"`
		Errors  []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &cleanPayload); err != nil {
		t.Fatalf("expected valid partial JSON on stdout after partial clean, got err=%v out=%q", err, out)
	}
	if cleanPayload.OK || cleanPayload.Command != "clean" || len(cleanPayload.Removed) != 1 || len(cleanPayload.Errors) == 0 {
		t.Fatalf("unexpected partial clean JSON payload: %+v", cleanPayload)
	}
}

func TestCleanJSONWithTTYAndInteractivePrompts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	work := t.TempDir()
	t.Chdir(work)

	gSrcDir := filepath.Join(home, ".agents", "supagents")
	if err := os.MkdirAll(gSrcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	gSrc := filepath.Join(gSrcDir, "agent.md")
	if err := os.WriteFile(gSrc, []byte("---\nname: agent\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := cli.Run(t.Context(), []string{"supagents", "build"}, strings.NewReader(""), &out, &errBuf, testVersion); code != 0 {
		t.Fatalf("global build failed: %d %s", code, errBuf.String())
	}
	if err := os.Remove(gSrc); err != nil {
		t.Fatal(err)
	}

	// --json with TTY stdin must refuse immediately with pure JSON on stderr (no plain prompt).
	out.Reset()
	errBuf.Reset()
	code := cli.Run(t.Context(), []string{"supagents", "clean", "--json"}, ttyReader{strings.NewReader("")}, &out, &errBuf, testVersion)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("clean --json TTY got (code=%d, out=%q, err=%q)", code, out.String(), errBuf.String())
	}
	var errEnv struct {
		ErrorCode string `json:"error_code"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(errBuf.Bytes(), &errEnv); err != nil || errEnv.ErrorCode != "conflict" {
		t.Fatalf("expected single JSON conflict envelope on stderr, got err=%v raw=%q", err, errBuf.String())
	}

	// Non-JSON interactive TTY: "n" aborts cleanly.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"supagents", "clean"}, ttyReader{strings.NewReader("n\n")}, &out, &errBuf, testVersion)
	if code != 1 || !strings.Contains(errBuf.String(), "Aborted.") {
		t.Fatalf("interactive decline got (code=%d, err=%q)", code, errBuf.String())
	}

	// Non-JSON interactive TTY: cancel only after the prompt is written so confirmAutoGlobalClean is exercised.
	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pw.Close()
		_ = pr.Close()
	})
	ctxInt, cancelInt := context.WithCancelCause(t.Context())
	promptWriter := &cancelOnPromptWriter{cancel: cancelInt}
	out.Reset()
	code = cli.Run(ctxInt, []string{"supagents", "clean"}, ttyReader{pr}, &out, promptWriter, testVersion)
	if !promptWriter.prompted || code != 130 {
		t.Fatalf("interactive canceled clean got (prompted=%v, code=%d, err=%q), want prompted=true code=130", promptWriter.prompted, code, promptWriter.buf.String())
	}

	// Non-JSON interactive TTY: "y" removes the orphan.
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"supagents", "clean"}, ttyReader{strings.NewReader("y\n")}, &out, &errBuf, testVersion)
	if code != 0 || !strings.Contains(out.String(), "removed") {
		t.Fatalf("interactive confirm got (code=%d, out=%q, err=%q)", code, out.String(), errBuf.String())
	}
}

func TestTTYJSONFormattingAndErrorClassification(t *testing.T) {
	// TTY stdout emits indented multi-line JSON; TERM=dumb keeps JSON compact.
	projDir := t.TempDir()
	t.Chdir(projDir)
	var ttyOut ttyBuffer
	var errBuf bytes.Buffer
	t.Setenv("TERM", "xterm-256color")
	if code := cli.Run(t.Context(), []string{"supagents", "init", "reviewer", "--scope", "project", "-t", "claude", "--dry-run", "--json"}, strings.NewReader(""), &ttyOut, &errBuf, testVersion); code != 0 {
		t.Fatalf("init TTY JSON failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(ttyOut.String(), "\n  \"ok\": true") {
		t.Fatalf("expected pretty indented JSON on TTY stdout, got %q", ttyOut.String())
	}
	ttyOut.Reset()
	errBuf.Reset()
	t.Setenv("TERM", "dumb")
	if code := cli.Run(t.Context(), []string{"supagents", "init", "reviewer", "--scope", "project", "-t", "claude", "--dry-run", "--json"}, strings.NewReader(""), &ttyOut, &errBuf, testVersion); code != 0 {
		t.Fatalf("init TERM=dumb JSON failed: %d %s", code, errBuf.String())
	}
	if strings.Contains(ttyOut.String(), "\n  \"ok\"") {
		t.Fatalf("expected compact JSON when TERM=dumb, got %q", ttyOut.String())
	}

	// Path keywords like "overwrite" or "not found" must not misclassify error_code.
	overwriteDir := filepath.Join(t.TempDir(), "overwrite")
	if err := os.MkdirAll(overwriteDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(overwriteDir)
	var out bytes.Buffer
	errBuf.Reset()
	code := cli.Run(t.Context(), []string{"supagents", "clean", "--scope", "project", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion)
	var env struct {
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "not_found" {
		t.Fatalf("clean missing source in 'overwrite' dir got (code=%d, err=%v, raw=%q), want not_found", code, err, errBuf.String())
	}

	missingCfg := filepath.Join(overwriteDir, "missing.yaml")
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"supagents", "list", "--scope", "project", "--json", "--config", missingCfg}, strings.NewReader(""), &out, &errBuf, testVersion)
	if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "not_found" {
		t.Fatalf("missing config in 'overwrite' dir got (code=%d, err=%v, raw=%q), want not_found", code, err, errBuf.String())
	}

	notFoundDir := filepath.Join(t.TempDir(), "not found")
	if err := os.MkdirAll(notFoundDir, 0o700); err != nil {
		t.Fatal(err)
	}
	badCfg := filepath.Join(notFoundDir, "bad.yaml")
	if err := os.WriteFile(badCfg, []byte("- not a map\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"supagents", "list", "--scope", "project", "--json", "--config", badCfg}, strings.NewReader(""), &out, &errBuf, testVersion)
	if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "runtime_error" {
		t.Fatalf("invalid config in 'not found' dir got (code=%d, err=%v, raw=%q), want runtime_error", code, err, errBuf.String())
	}

	// Existing file and symlink in "not found" dir must classify as conflict, not not_found.
	t.Chdir(notFoundDir)
	out.Reset()
	errBuf.Reset()
	if code := cli.Run(t.Context(), []string{"supagents", "init", "reviewer", "--scope", "project", "-t", "claude", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion); code != 0 {
		t.Fatalf("setup init failed: %d %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	code = cli.Run(t.Context(), []string{"supagents", "init", "reviewer", "--scope", "project", "-t", "claude", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion)
	if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "conflict" {
		t.Fatalf("init existing in 'not found' dir got (code=%d, err=%v, raw=%q), want conflict", code, err, errBuf.String())
	}
	if runtime.GOOS != "windows" {
		linkTarget := filepath.Join(notFoundDir, ".agents", "supagents", "reviewer.md")
		linkPath := filepath.Join(notFoundDir, ".agents", "supagents", "linked.md")
		if err := os.Symlink(linkTarget, linkPath); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errBuf.Reset()
		code = cli.Run(t.Context(), []string{"supagents", "init", "linked", "--scope", "project", "-t", "claude", "--force", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion)
		if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "conflict" {
			t.Fatalf("init symlink in 'not found' dir got (code=%d, err=%v, raw=%q), want conflict", code, err, errBuf.String())
		}
		if err := os.Remove(linkPath); err != nil {
			t.Fatal(err)
		}
	}

	// EACCES on output file emits report JSON on build and io_error on clean.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		out.Reset()
		errBuf.Reset()
		if code := cli.Run(t.Context(), []string{"supagents", "build", "--scope", "project", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion); code != 0 {
			t.Fatalf("setup build failed: %d %s", code, errBuf.String())
		}
		claudeOut := filepath.Join(notFoundDir, ".claude", "agents", "reviewer.md")
		if err := os.Chmod(claudeOut, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(claudeOut, 0o600) })
		out.Reset()
		errBuf.Reset()
		code = cli.Run(t.Context(), []string{"supagents", "build", "--scope", "project", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion)
		var bRep struct {
			OK     bool `json:"ok"`
			Errors []struct {
				Source  string `json:"source"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(out.Bytes(), &bRep); code != 1 || err != nil || bRep.OK || len(bRep.Errors) != 1 {
			t.Fatalf("build EACCES got (code=%d, err=%v, out=%q, stderr=%q), want JSON report with 1 error", code, err, out.String(), errBuf.String())
		}
		_ = os.Chmod(claudeOut, 0o600)

		if err := os.Remove(filepath.Join(notFoundDir, ".agents", "supagents", "reviewer.md")); err != nil {
			t.Fatal(err)
		}
		claudeDir := filepath.Join(notFoundDir, ".claude", "agents")
		if err := os.Chmod(claudeDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(claudeDir, 0o700) })
		out.Reset()
		errBuf.Reset()
		code = cli.Run(t.Context(), []string{"supagents", "clean", "--scope", "project", "--json"}, strings.NewReader(""), &out, &errBuf, testVersion)
		if err := json.Unmarshal(errBuf.Bytes(), &env); code != 1 || err != nil || env.ErrorCode != "io_error" {
			t.Fatalf("clean EACCES in 'not found' dir got (code=%d, err=%v, raw=%q), want io_error", code, err, errBuf.String())
		}
	}
}

func TestJSONEmptyColorPrescanListWarningsAndSummary(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	dir := t.TempDir()

	// --json with empty --color= must keep JSON usage_error envelope on stderr.
	for _, args := range [][]string{
		{"list", "--scope", "project", "--json", "--color="},
		{"--color=never", "list", "--scope", "project", "--json", "--color="},
	} {
		code, out, errOut := runInDir(t, dir, args...)
		var env struct {
			ErrorCode string `json:"error_code"`
		}
		if err := json.Unmarshal([]byte(errOut), &env); code != 2 || out != "" || err != nil || env.ErrorCode != "usage_error" {
			t.Fatalf("%v got (code=%d, out=%q, err=%v, raw=%q), want exit 2 JSON usage_error", args, code, out, err, errOut)
		}
	}

	// Unknown positional before a valid subcommand must not activate JSON mode.
	code, out, errOut := runInDir(t, dir, "--unknown", "bogus", "build", "--json")
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "supagents: ") {
		t.Fatalf("--unknown bogus build --json got (code=%d, out=%q, err=%q), want plain exit 2", code, out, errOut)
	}

	// list --json includes mappings, warnings, and errors arrays.
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(srcDir, "agent.md")
	if err := os.WriteFile(srcPath, []byte("---\nname: agent\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runInDir(t, dir, "list", "--scope", "project", "--json")
	if code != 0 {
		t.Fatalf("list --json failed: %d %s", code, errOut)
	}
	var cleanList struct {
		OK       bool `json:"ok"`
		Mappings []struct {
			Source string `json:"source"`
			Target string `json:"target"`
			Output string `json:"output"`
		} `json:"mappings"`
		Warnings []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"warnings"`
		Errors []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &cleanList); err != nil || !cleanList.OK || cleanList.Warnings == nil || len(cleanList.Warnings) != 0 || cleanList.Errors == nil || len(cleanList.Errors) != 0 {
		t.Fatalf("clean list --json = %+v (err=%v, raw=%q)", cleanList, err, out)
	}
	if len(cleanList.Mappings) != 1 || cleanList.Mappings[0].Source != srcPath {
		t.Fatalf("list --json mappings[].source = %#v, want full path %q", cleanList.Mappings, srcPath)
	}

	// build text summary omits obsolete; check text summary retains obsolete.
	code, buildOut, errOut := runInDir(t, dir, "build", "--scope", "project", "--strict")
	if code != 0 || strings.Contains(buildOut, "obsolete") {
		t.Fatalf("build summary should omit obsolete: code=%d out=%q err=%q", code, buildOut, errOut)
	}
	code, checkOut, errOut := runInDir(t, dir, "check", "--scope", "project", "--strict")
	if code != 0 || !strings.Contains(checkOut, "0 obsolete") {
		t.Fatalf("check summary should include obsolete: code=%d out=%q err=%q", code, checkOut, errOut)
	}

	if err := os.WriteFile(srcPath, []byte("---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runInDir(t, dir, "list", "--scope", "project", "--json")
	if code != 0 {
		t.Fatalf("list --json with warning failed: %d %s", code, errOut)
	}
	var warnList struct {
		Warnings []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(out), &warnList); err != nil || len(warnList.Warnings) != 1 || warnList.Warnings[0].Source != srcPath {
		t.Fatalf("list --json warnings = %#v (err=%v, raw=%q), want 1 warning for %s", warnList.Warnings, err, out, srcPath)
	}
}

func TestErrorClassificationInNotFoundDirectories(t *testing.T) { //nolint:paralleltest // runInDir calls t.Chdir
	notFoundDir := filepath.Join(t.TempDir(), "not found")
	if err := os.MkdirAll(notFoundDir, 0o700); err != nil {
		t.Fatal(err)
	}
	assertCode := func(want string, args ...string) {
		t.Helper()
		code, out, errOut := runInDir(t, notFoundDir, args...)
		var env struct {
			ErrorCode string `json:"error_code"`
		}
		if err := json.Unmarshal([]byte(errOut), &env); code != 1 || out != "" || err != nil || env.ErrorCode != want {
			t.Fatalf("%v got (code=%d, out=%q, err=%v, raw=%q), want %q", args, code, out, err, errOut, want)
		}
	}

	// Regular file passed as --source-dir or --source-dir <file>/sub classifies as conflict.
	plainFile := filepath.Join(notFoundDir, "file.md")
	if err := os.WriteFile(plainFile, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCode("conflict", "build", "--scope", "project", "--source-dir", plainFile, "--json")
	assertCode("conflict", "build", "--scope", "project", "--source-dir", filepath.Join(plainFile, "sub"), "--json")

	// Non-directory .agents on init/list/build classifies as conflict.
	if err := os.WriteFile(filepath.Join(notFoundDir, ".agents"), []byte("not a dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCode("conflict", "init", "reviewer", "--scope", "project", "-t", "claude", "--json")
	assertCode("conflict", "list", "--scope", "project", "--json")
	assertCode("conflict", "build", "--scope", "project", "--json")
	if err := os.Remove(filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}

	// Non-directory .agents/supagents on list/build classifies as conflict.
	if err := os.MkdirAll(filepath.Join(notFoundDir, ".agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notFoundDir, ".agents", "supagents"), []byte("not a dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCode("conflict", "list", "--scope", "project", "--json")
	assertCode("conflict", "build", "--scope", "project", "--json")
	if err := os.RemoveAll(filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	// Symlink .agents pointing to <plainFile>/sub on init classifies as conflict.
	if err := os.Symlink(filepath.Join(plainFile, "sub"), filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}
	assertCode("conflict", "init", "reviewer", "--scope", "project", "-t", "claude", "--json")
	if err := os.Remove(filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}

	// Broken symlink .agents on init classifies as conflict.
	if err := os.Symlink(filepath.Join(notFoundDir, "missing-target"), filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}
	assertCode("conflict", "init", "reviewer", "--scope", "project", "-t", "claude", "--json")
	if err := os.Remove(filepath.Join(notFoundDir, ".agents")); err != nil {
		t.Fatal(err)
	}

	// Symlinked output directory on list --json emits unified JSON report with ok:false and errors.
	srcDir := filepath.Join(notFoundDir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(notFoundDir, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	realOut := filepath.Join(notFoundDir, "real-out")
	if err := os.MkdirAll(realOut, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realOut, filepath.Join(notFoundDir, ".claude", "agents")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lCode, lOut, lErr := runInDir(t, notFoundDir, "list", "--scope", "project", "--json")
	var listErrRep struct {
		OK     bool `json:"ok"`
		Errors []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(lOut), &listErrRep); lCode != 1 || lErr != "" || err != nil || listErrRep.OK || len(listErrRep.Errors) != 1 {
		t.Fatalf("list symlinked output dir got (code=%d, out=%q, err=%q, uerr=%v), want JSON report with 1 error", lCode, lOut, lErr, err)
	}
	if err := os.Remove(filepath.Join(notFoundDir, ".claude", "agents")); err != nil {
		t.Fatal(err)
	}

	if os.Geteuid() == 0 {
		return
	}
	// Unreadable partial blocks clean with io_error and reports in build JSON errors.
	partial := filepath.Join(srcDir, "_secret.md")
	if err := os.WriteFile(partial, []byte("---\nCLAUDE: {}\n---\nBody.\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(partial, 0o600) })
	assertCode("io_error", "clean", "--scope", "project", "--json")

	// Unreadable explicit --source-dir parent classifies as io_error.
	locked := filepath.Join(notFoundDir, "locked")
	nested := filepath.Join(locked, "src")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	assertCode("io_error", "build", "--scope", "project", "--source-dir", nested, "--json")
}

func TestEmptyArgsPrescanTimeoutAndNonDirOutputJSON(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not found")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	// Nil and empty argv must not panic and must exit 2.
	for _, argv := range [][]string{nil, {}} {
		var out, errBuf bytes.Buffer
		if code := cli.Run(t.Context(), argv, strings.NewReader(""), &out, &errBuf, testVersion); code != 2 || out.Len() != 0 {
			t.Fatalf("Run(%v) = (code=%d, out=%q, err=%q), want exit 2", argv, code, out.String(), errBuf.String())
		}
	}

	// Root-level --json and --version=true must not activate JSON error envelopes.
	for _, args := range [][]string{
		{"--json", "build", "--unknown-flag"},
		{"--version=true", "build", "--json"},
		{"--version=1", "build", "--json"},
	} {
		code, out, errOut := runInDir(t, dir, args...)
		if code != 2 || out != "" || !strings.HasPrefix(errOut, "supagents: ") {
			t.Fatalf("%v got (code=%d, out=%q, err=%q), want plain exit 2", args, code, out, errOut)
		}
	}

	// Expired deadline context maps to JSON error_code "timeout".
	ctxTimeout, cancel := context.WithDeadline(t.Context(), time.Time{})
	defer cancel()
	var tOut, tErr bytes.Buffer
	tCode := cli.Run(ctxTimeout, []string{"supagents", "list", "--scope", "project", "--json"}, strings.NewReader(""), &tOut, &tErr, testVersion)
	var tEnv struct {
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(tErr.Bytes(), &tEnv); tCode != 1 || tOut.Len() != 0 || err != nil || tEnv.ErrorCode != "timeout" {
		t.Fatalf("DeadlineExceeded got (code=%d, out=%q, err=%v, raw=%q), want timeout", tCode, tOut.String(), err, tErr.String())
	}

	// Scope-escape error in a "not found" directory emits unified list JSON report with errors.
	srcDir := filepath.Join(dir, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(srcDir, "agent.md")
	if err := os.WriteFile(srcPath, []byte("---\nname: agent\nCLAUDE:\n  OUTPUT: ../../../outside.md\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDir(t, dir, "list", "--scope", "project", "--json")
	var listRep struct {
		OK     bool `json:"ok"`
		Errors []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &listRep); code != 1 || errOut != "" || err != nil || listRep.OK || len(listRep.Errors) != 1 {
		t.Fatalf("list scope-escape got (code=%d, out=%q, err=%q, uerr=%v), want JSON report with 1 error", code, out, errOut, err)
	}

	// Regular file at .claude/agents emits report error on check --json and conflict envelope on clean --json.
	if err := os.WriteFile(srcPath, []byte("---\nname: agent\nAGY: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "agents"), []byte("not a dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chkCode, chkOut, chkErr := runInDir(t, dir, "check", "--scope", "project", "--json")
	var chkRep struct {
		OK                bool `json:"ok"`
		OrphanScanSkipped bool `json:"orphan_scan_skipped"`
		Errors            []struct {
			Source  string `json:"source"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(chkOut), &chkRep); chkCode != 1 || chkErr != "" || err != nil || chkRep.OK || !chkRep.OrphanScanSkipped || len(chkRep.Errors) == 0 {
		t.Fatalf("check regular-file .claude/agents got (code=%d, out=%q, err=%q, uerr=%v)", chkCode, chkOut, chkErr, err)
	}
	clnCode, clnOut, clnErr := runInDir(t, dir, "clean", "--scope", "project", "--json")
	var clnEnv struct {
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal([]byte(clnErr), &clnEnv); clnCode != 1 || clnOut != "" || err != nil || clnEnv.ErrorCode != "conflict" {
		t.Fatalf("clean regular-file .claude/agents got (code=%d, out=%q, err=%q, uerr=%v), want conflict", clnCode, clnOut, clnErr, err)
	}

	// Plain text check/clean on target-dir fatal error with 0 source issues must not blame source errors/warnings.
	chkTextCode, _, chkTextErr := runInDir(t, dir, "check", "--scope", "project")
	if chkTextCode != 1 || strings.Contains(chkTextErr, "resolve source errors or warnings") {
		t.Fatalf("check target-dir error blamed sources: code=%d stderr=%q", chkTextCode, chkTextErr)
	}
	clnTextCode, _, clnTextErr := runInDir(t, dir, "clean", "--scope", "project")
	if clnTextCode != 1 || strings.Contains(clnTextErr, "while sources have errors or warnings") {
		t.Fatalf("clean target-dir error blamed sources: code=%d stderr=%q", clnTextCode, clnTextErr)
	}

	// build --diff --strict with a source warning exits 1 while still emitting the diff preview.
	warnDir := t.TempDir()
	warnSrcDir := filepath.Join(warnDir, ".agents", "supagents")
	if err := os.MkdirAll(warnSrcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(warnSrcDir, "agent.md"), []byte("---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diffCode, diffOut, diffErr := runInDir(t, warnDir, "build", "--scope", "project", "--diff", "--strict")
	if diffCode != 1 || !strings.Contains(diffOut, "+Body.") || !strings.Contains(diffOut, "1 would change") {
		t.Fatalf("build --diff --strict with warning got (code=%d, out=%q, err=%q), want exit 1 with diff preview", diffCode, diffOut, diffErr)
	}
}
