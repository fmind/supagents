package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIBinary(t *testing.T) {
	t.Parallel()

	bin := filepath.Join(t.TempDir(), "supagents")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	verCmd := exec.CommandContext(t.Context(), bin, "--version")
	var verErr bytes.Buffer
	verCmd.Stderr = &verErr
	ver, err := verCmd.Output()
	if err != nil || verErr.Len() != 0 || strings.TrimSpace(string(ver)) != "supagents dev" {
		t.Fatalf("--version = (%q, %q, %v), want supagents dev", ver, verErr.String(), err)
	}

	helpCmd := exec.CommandContext(t.Context(), bin, "--help")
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
		{"list", "--version", "--project"},
		{"--version", "build", "--project"},
	} {
		bad := exec.CommandContext(t.Context(), bin, tc...)
		var stdout, stderr bytes.Buffer
		bad.Stdout = &stdout
		bad.Stderr = &stderr
		err = bad.Run()
		badExit, ok := errors.AsType[*exec.ExitError](err)
		if !ok || badExit.ExitCode() != 2 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "supagents: ") {
			t.Fatalf("%v got (err=%v, stdout=%q, stderr=%q), want exit 2 with supagents: stderr", tc, err, stdout.String(), stderr.String())
		}
	}

	if runtime.GOOS != "windows" {
		pipeCmd := exec.CommandContext(t.Context(), bin, "--help")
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
