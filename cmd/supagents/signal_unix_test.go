//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/fmind/supagents/v4/internal/cli"
)

func TestEffectiveVersionAndSignalContext(t *testing.T) { //nolint:paralleltest // sends process signals to current pid
	if got := effectiveVersion(); got == "" {
		t.Fatal("effectiveVersion returned empty string")
	}

	for _, tc := range []struct { //nolint:paralleltest // sends process signals to current pid
		name string
		sig  syscall.Signal
		want error
	}{
		{"SIGINT", syscall.SIGINT, cli.ErrSIGINT},
		{"SIGTERM", syscall.SIGTERM, cli.ErrSIGTERM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := signalContext()
			defer stop()
			if err := syscall.Kill(os.Getpid(), tc.sig); err != nil {
				t.Fatalf("kill(%s): %v", tc.name, err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatalf("signalContext did not cancel on %s", tc.name)
			}
			if !errors.Is(context.Cause(ctx), tc.want) {
				t.Fatalf("cause = %v, want %v", context.Cause(ctx), tc.want)
			}
		})
	}
}
