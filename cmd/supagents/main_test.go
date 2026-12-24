package main_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestBinary(t *testing.T) (bin, coverDir string) {
	t.Helper()
	bin = filepath.Join(t.TempDir(), "supagents")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	coverDir = strings.TrimSpace(os.Getenv("SUPAGENTS_TEST_GOCOVERDIR"))
	args := []string{"build", "-buildvcs=false"}
	if coverDir != "" {
		args = append(args, "-cover", "-covermode=atomic", "-coverpkg=./...")
	}
	args = append(args, "-o", bin, ".")
	build := exec.CommandContext(t.Context(), "go", args...)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin, coverDir
}

func cleanColorEnv(coverDir string, extra ...string) []string {
	skip := map[string]bool{
		"NO_COLOR":       true,
		"FORCE_COLOR":    true,
		"CLICOLOR_FORCE": true,
		"CLICOLOR":       true,
		"GOCOVERDIR":     true,
	}
	env := make([]string, 0, len(os.Environ())+len(extra)+1)
	for _, entry := range os.Environ() {
		k, _, _ := strings.Cut(entry, "=")
		if !skip[k] {
			env = append(env, entry)
		}
	}
	if coverDir != "" {
		env = append(env, "GOCOVERDIR="+coverDir)
	}
	return append(env, extra...)
}

func TestCLIBinary(t *testing.T) {
	t.Parallel()

	bin, coverDir := buildTestBinary(t)
	env := cleanColorEnv(coverDir)

	verCmd := exec.CommandContext(t.Context(), bin, "--version")
	verCmd.Env = env
	var verErr bytes.Buffer
	verCmd.Stderr = &verErr
	ver, err := verCmd.Output()
	if err != nil || verErr.Len() != 0 || strings.TrimSpace(string(ver)) != "supagents version dev" {
		t.Fatalf("--version = (%q, %q, %v), want supagents version dev", ver, verErr.String(), err)
	}

	helpCmd := exec.CommandContext(t.Context(), bin, "--help")
	helpCmd.Env = env
	var helpErr bytes.Buffer
	helpCmd.Stderr = &helpErr
	helpOut, err := helpCmd.Output()
	if err != nil || helpErr.Len() != 0 {
		t.Fatalf("--help = (%q, %q, %v)", helpOut, helpErr.String(), err)
	}
	for _, want := range []string{"build", "check", "clean", "init", "list"} {
		if !strings.Contains(string(helpOut), want) {
			t.Fatalf("--help missing %q:\n%s", want, helpOut)
		}
	}

	bareCmd := exec.CommandContext(t.Context(), bin)
	bareCmd.Env = env
	var bareOut, bareErr bytes.Buffer
	bareCmd.Stdout = &bareOut
	bareCmd.Stderr = &bareErr
	err = bareCmd.Run()
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != 2 || bareOut.Len() != 0 {
		t.Fatalf("bare got (err=%v, stdout=%q, stderr=%q), want exit 2 with empty stdout", err, bareOut.String(), bareErr.String())
	}
	for _, want := range []string{"build", "check", "clean", "init", "list"} {
		if !strings.Contains(bareErr.String(), want) {
			t.Fatalf("bare stderr help missing %q:\n%s", want, bareErr.String())
		}
	}

	for _, tc := range [][]string{
		{"--unknown-flag"},
		{"unknown-subcommand"},
		{"build", "--unknown-flag"},
		{"build", "--check"},
		{"list", "--color=bogus"},
		{"list", "--version", "--project"},
		{"--version", "build", "--project"},
	} {
		bad := exec.CommandContext(t.Context(), bin, tc...)
		bad.Env = env
		var stdout, stderr bytes.Buffer
		bad.Stdout = &stdout
		bad.Stderr = &stderr
		err = bad.Run()
		badExit, ok := errors.AsType[*exec.ExitError](err)
		if !ok || badExit.ExitCode() != 2 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "supagents: ") {
			t.Fatalf("%v got (err=%v, stdout=%q, stderr=%q), want exit 2 with supagents: stderr", tc, err, stdout.String(), stderr.String())
		}
	}

	for _, tc := range [][]string{
		{"build", "--json", "--unknown-flag"},
		{"build", "--json", "--check"},
		{"list", "--json", "--color=bogus"},
	} {
		bad := exec.CommandContext(t.Context(), bin, tc...)
		bad.Env = env
		var stdout, stderr bytes.Buffer
		bad.Stdout = &stdout
		bad.Stderr = &stderr
		err = bad.Run()
		badExit, ok := errors.AsType[*exec.ExitError](err)
		if !ok || badExit.ExitCode() != 2 || stdout.Len() != 0 {
			t.Fatalf("%v got (err=%v, stdout=%q, stderr=%q), want exit 2 with empty stdout", tc, err, stdout.String(), stderr.String())
		}
		var envelope struct {
			ErrorCode string `json:"error_code"`
			Message   string `json:"message"`
			Hint      string `json:"hint"`
		}
		if uerr := json.Unmarshal(stderr.Bytes(), &envelope); uerr != nil || envelope.ErrorCode != "usage_error" || envelope.Message == "" || envelope.Hint == "" {
			t.Fatalf("%v unexpected JSON error envelope: %v %+v (%q)", tc, uerr, envelope, stderr.String())
		}
	}

	for _, shell := range []string{"bash", "zsh", "fish", "pwsh"} {
		compCmd := exec.CommandContext(t.Context(), bin, "completion", shell)
		compCmd.Env = env
		var compErr bytes.Buffer
		compCmd.Stderr = &compErr
		compOut, err := compCmd.Output()
		if err != nil || compErr.Len() != 0 || len(bytes.TrimSpace(compOut)) == 0 {
			t.Fatalf("completion %s = (len=%d, stderr=%q, err=%v)", shell, len(compOut), compErr.String(), err)
		}
	}

	colorDir := t.TempDir()
	alwaysCmd := exec.CommandContext(t.Context(), bin, "list", "--project", "--color=always")
	alwaysCmd.Dir = colorDir
	alwaysCmd.Env = cleanColorEnv(coverDir, "NO_COLOR=1")
	alwaysOut, err := alwaysCmd.Output()
	if err != nil || !strings.Contains(string(alwaysOut), "\x1b[") {
		t.Fatalf("--color=always under NO_COLOR=1 = (%q, %v), want ANSI", alwaysOut, err)
	}
	clicolorOff := exec.CommandContext(t.Context(), bin, "list", "--project")
	clicolorOff.Dir = colorDir
	clicolorOff.Env = cleanColorEnv(coverDir, "CLICOLOR=0")
	offOut, err := clicolorOff.Output()
	if err != nil || strings.Contains(string(offOut), "\x1b[") {
		t.Fatalf("CLICOLOR=0 = (%q, %v), want plain output", offOut, err)
	}

	if runtime.GOOS != "windows" {
		pipeCmd := exec.CommandContext(t.Context(), bin, "--help")
		pipeCmd.Env = env
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = pr.Close()
		pipeCmd.Stdout = pw
		var pipeErr bytes.Buffer
		pipeCmd.Stderr = &pipeErr
		runErr := pipeCmd.Run()
		_ = pw.Close()
		if runErr != nil || pipeErr.Len() != 0 {
			t.Fatalf("EPIPE exit = %v (stderr=%q), want nil/empty", runErr, pipeErr.String())
		}
	}
}
