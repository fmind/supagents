//go:build hosts

package hosts_test

import (
	"os"
	"testing"

	"github.com/fmind/supagents/v7/internal/hosts"
)

func TestHosts(t *testing.T) {
	t.Parallel()
	ok, err := hosts.Probe(t.Context(), "../../examples/reviewer.md", os.Stdout)
	if err != nil {
		t.Fatalf("hosts probe failed: %v", err)
	}
	if !ok {
		t.Fatal("one or more installed hosts failed discovery or version probe")
	}
}
