// Command supagents compiles shared Markdown subagent sources and _*.md partials
// into native configurations across supported coding harnesses.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/fmind/supagents/v3/internal/cli"
)

const fallbackVersion = "3.0.0"

// version is overridden at release build time via -X main.version={{.Version}}.
var version string

func effectiveVersion() string {
	if version != "" {
		return strings.TrimPrefix(version, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return fallbackVersion
}

func signalContext() (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(context.Background())
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-sigCh:
			// Restore default handling so a second signal terminates immediately.
			signal.Stop(sigCh)
			if sig == syscall.SIGTERM {
				cancel(cli.ErrSIGTERM)
			} else {
				cancel(cli.ErrSIGINT)
			}
		case <-done:
		}
	}()
	return ctx, func() {
		signal.Stop(sigCh)
		close(done)
		cancel(nil)
	}
}

func main() {
	// Convert broken stdout pipes to EPIPE errors so exits stay quiet.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signalContext()
	code := cli.Run(ctx, os.Args, os.Stdin, os.Stdout, os.Stderr, effectiveVersion())
	stop()
	os.Exit(code)
}
