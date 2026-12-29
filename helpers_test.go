package supagents_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		if runtime.GOOS == "windows" {
			target += ".exe"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		args := []string{"build"}
		if strings.TrimSpace(os.Getenv("SUPAGENTS_TEST_GOCOVERDIR")) != "" {
			args = append(args, "-cover", "-covermode=atomic", "-coverpkg=.,./cmd/supagents,./internal/...")
		}
		args = append(args, "-o", target, "./cmd/supagents")
		cmd := exec.CommandContext(ctx, "go", args...)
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
	xdg, err := os.MkdirTemp("", "supagents-test-xdg-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_CONFIG_HOME", xdg)
	_ = os.Unsetenv("SUPAGENTS_CONFIG")
	_ = os.Unsetenv("SUPAGENTS_SCOPE")
	_ = os.Unsetenv("SUPAGENTS_SOURCE_DIR")
	defer func() {
		_ = os.RemoveAll(xdg)
		if binPath != "" {
			_ = os.RemoveAll(filepath.Dir(binPath))
		}
	}()
	m.Run()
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
	if covDir := strings.TrimSpace(os.Getenv("SUPAGENTS_TEST_GOCOVERDIR")); covDir != "" {
		runDir, mkErr := makeCovRunDir(covDir, "run-*")
		if mkErr != nil {
			c.Fatalf("create GOCOVERDIR subdir: %v", mkErr)
		}
		cmd.Env = setEnvVar(cmd.Env, "GOCOVERDIR", "GOCOVERDIR="+runDir)
	}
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
	if runtime.GOOS == "windows" {
		env = append(env,
			"USERPROFILE="+fallbackHome,
			"APPDATA="+filepath.Join(fallbackHome, "AppData", "Roaming"),
		)
		for _, k := range []string{"SYSTEMROOT", "TEMP", "TMP"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
	}
	hasExplicitUserProfile := false
	var homeOverride string
	for _, kv := range overrides {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "HOME" {
			homeOverride = v
		}
		if strings.EqualFold(k, "USERPROFILE") {
			hasExplicitUserProfile = true
		}
		env = setEnvVar(env, k, kv)
	}
	if runtime.GOOS == "windows" && homeOverride != "" && !hasExplicitUserProfile {
		env = setEnvVar(env, "USERPROFILE", "USERPROFILE="+homeOverride)
	}
	return env
}

func makeCovRunDir(covDir, prefix string) (string, error) {
	return os.MkdirTemp(covDir, prefix)
}

func setEnvVar(env []string, key, kv string) []string {
	for i, cur := range env {
		curKey, _, ok := strings.Cut(cur, "=")
		if ok && (curKey == key || (runtime.GOOS == "windows" && strings.EqualFold(curKey, key))) {
			env[i] = kv
			return env
		}
	}
	return append(env, kv)
}

func symlinkOrSkip(tb testing.TB, oldname, newname string) {
	tb.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		if runtime.GOOS == "windows" {
			tb.Skipf("symlinks unavailable on Windows without elevated privileges: %v", err)
		}
		tb.Fatal(err)
	}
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
