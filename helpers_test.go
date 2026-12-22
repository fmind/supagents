package supagents_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fmind/go-claims"
)

var (
	binOnce  sync.Once
	binPath  string
	errBuild error
)

func buildBinary() (string, error) {
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "supagents-test-bin-*")
		if err != nil {
			errBuild = err
			return
		}
		target := filepath.Join(dir, "supagents")
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", target, "./cmd/supagents")
		if out, err := cmd.CombinedOutput(); err != nil {
			errBuild = &buildError{msg: string(out), err: err}
			return
		}
		binPath = target
	})
	return binPath, errBuild
}

type buildError struct {
	msg string
	err error
}

func (e *buildError) Error() string { return e.err.Error() + ": " + e.msg }

func TestMain(m *testing.M) {
	code := m.Run()
	if binPath != "" {
		_ = os.RemoveAll(filepath.Dir(binPath))
	}
	os.Exit(code)
}

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func runCLI(c *claims.C, dir string, env []string, args ...string) cliResult {
	c.Helper()
	bin, err := buildBinary()
	if err != nil {
		c.Fatalf("build supagents binary: %v", err)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = cleanEnv(c.TempDir(), env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			code = exitErr.ExitCode()
		} else {
			c.Fatalf("exec supagents %v: %v", args, err)
		}
	}
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func cleanEnv(fallbackHome string, overrides []string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + fallbackHome,
		"XDG_CONFIG_HOME=" + filepath.Join(fallbackHome, ".config"),
		"NO_COLOR=1",
	}
	for _, kv := range overrides {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		replaced := false
		for i, cur := range env {
			if strings.HasPrefix(cur, k+"=") {
				env[i] = kv
				replaced = true
				break
			}
		}
		if !replaced {
			env = append(env, kv)
		}
	}
	return env
}

func writeClaimFile(c *claims.C, path, content string) {
	c.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		c.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		c.Fatalf("write %s: %v", path, err)
	}
}
