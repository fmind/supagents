//go:build hosts

package checkhosts_test

import (
	"os"
	"testing"

	"github.com/fmind/supagents/v5/internal/checkhosts"
)

func TestHosts(t *testing.T) {
	ok, err := checkhosts.Probe(t.Context(), "../../examples/reviewer.md", os.Stdout)
	if err != nil {
		t.Fatalf("hosts probe failed: %v", err)
	}
	if !ok {
		t.Fatal("one or more installed hosts failed discovery or version probe")
	}
}
