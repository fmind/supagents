package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCollectCovDirs(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dirs, err := collectCovDirs(root)
	if err != nil || len(dirs) != 0 {
		t.Fatalf("collectCovDirs(empty) = (%v, %v), want empty", dirs, err)
	}

	subA := filepath.Join(root, "run-a")
	subB := filepath.Join(root, "nested", "main-b")
	for _, dir := range []string{subA, subB} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "covmeta.1"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "empty-dir"), 0o750); err != nil {
		t.Fatal(err)
	}

	got, err := collectCovDirs(root)
	want := []string{subB, subA}
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("collectCovDirs() = (%v, %v), want (%v, nil)", got, err, want)
	}
	if _, err := collectCovDirs(filepath.Join(root, "missing")); err == nil {
		t.Fatal("collectCovDirs(missing) expected error")
	}
}

func TestParseModuleAndPackages(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"github.com/fmind/supagents/v6\tgithub.com/fmind/supagents/v6",
		"github.com/fmind/supagents/v6\tgithub.com/fmind/supagents/v6/cmd/supagents",
		"github.com/fmind/supagents/v6\tgithub.com/fmind/supagents/v6/internal/covcheck",
		"github.com/fmind/supagents/v6\tgithub.com/fmind/supagents/v6/internal/render",
	}, "\n")
	mod, pkgs, err := parseModuleAndPackages(raw)
	want := []string{
		"github.com/fmind/supagents/v6",
		"github.com/fmind/supagents/v6/cmd/supagents",
		"github.com/fmind/supagents/v6/internal/render",
	}
	if err != nil || mod != "github.com/fmind/supagents/v6" || !slices.Equal(pkgs, want) {
		t.Fatalf("parseModuleAndPackages() = (%q, %v, %v), want (%q, %v, nil)", mod, pkgs, err, "github.com/fmind/supagents/v6", want)
	}
	if _, _, err := parseModuleAndPackages("   \n"); err == nil {
		t.Fatal("parseModuleAndPackages(empty) expected error")
	}
}

func TestParseCovdataOutputs(t *testing.T) {
	t.Parallel()

	pctRaw := "github.com/fmind/supagents/v6\tcoverage: 86.0% of statements\n\ngithub.com/fmind/supagents/v6/cmd/supagents\tcoverage: 80.5% of statements\n"
	pkgs, err := parseCovdataPercent(pctRaw)
	if err != nil || len(pkgs) != 2 || pkgs[0].percent != 86.0 || pkgs[1].percent != 80.5 {
		t.Fatalf("parseCovdataPercent() = (%+v, %v)", pkgs, err)
	}
	for _, bad := range []string{"", "   \n", "not a valid line\n"} {
		if _, err := parseCovdataPercent(bad); err == nil {
			t.Errorf("parseCovdataPercent(%q) expected error", bad)
		}
	}

	funcRaw := "pkg/a.go:1:\tfoo\t100.0%\ntotal\t(statements)\t85.8%\n"
	total, err := parseCovdataTotal(funcRaw)
	if err != nil || total != 85.8 {
		t.Fatalf("parseCovdataTotal() = (%v, %v), want (85.8, nil)", total, err)
	}
	for _, bad := range []string{"", "   \n", "invalid total\n"} {
		if _, err := parseCovdataTotal(bad); err == nil {
			t.Errorf("parseCovdataTotal(%q) expected error", bad)
		}
	}
}

func TestSummarizeTestJSON(t *testing.T) {
	t.Parallel()

	const mod = "github.com/fmind/supagents/v6"
	passRaw := `{"Action":"pass","Package":"github.com/fmind/supagents/v6","Test":"TestFoo","Elapsed":0.1}` + "\n" +
		`{"Action":"pass","Package":"github.com/fmind/supagents/v6","Elapsed":0.5}`
	var out, errBuf bytes.Buffer
	summarizeTestJSON(mod, []byte(passRaw), false, &out, &errBuf)
	if !strings.Contains(out.String(), "ok  \t.") || !strings.Contains(out.String(), "1 passed across 1 packages") || errBuf.Len() != 0 {
		t.Fatalf("summarize pass got out=%q err=%q", out.String(), errBuf.String())
	}

	failRaw := `{"Action":"build-output","ImportPath":"github.com/fmind/supagents/v6/internal/cli","Output":"./cli.go:1:1: syntax error\n"}` + "\n" +
		`{"Action":"build-fail","ImportPath":"github.com/fmind/supagents/v6/internal/cli"}` + "\n" +
		`{"Action":"output","Package":"github.com/fmind/supagents/v6","Test":"TestBad","Output":"boom\n"}` + "\n" +
		`{"Action":"fail","Package":"github.com/fmind/supagents/v6","Elapsed":0.2}`
	out.Reset()
	errBuf.Reset()
	summarizeTestJSON(mod, []byte(failRaw), true, &out, &errBuf)
	if !strings.Contains(errBuf.String(), "FAIL\tinternal/cli") || !strings.Contains(errBuf.String(), "FAIL\t.") || !strings.Contains(errBuf.String(), "boom") || !strings.Contains(errBuf.String(), "syntax error") {
		t.Fatalf("summarize fail got out=%q err=%q", out.String(), errBuf.String())
	}
}

func TestCheckFloors(t *testing.T) {
	t.Parallel()

	const mod = "github.com/fmind/supagents/v6"
	prod := []string{
		mod,
		mod + "/cmd/supagents",
	}

	t.Run("passes when all floors met", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		pkgs := []packageCoverage{
			{pkg: prod[0], percent: 86.0},
			{pkg: prod[1], percent: 80.5},
		}
		if err := checkFloors(mod, prod, pkgs, 85.8, &out, &errBuf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out.String(), "Coverage: 85.8% total") || !strings.Contains(out.String(), "lowest: cmd/supagents 80.5%") || errBuf.Len() != 0 {
			t.Fatalf("out=%q err=%q", out.String(), errBuf.String())
		}
	})

	t.Run("fails on missing package", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		pkgs := []packageCoverage{{pkg: prod[0], percent: 86.0}}
		if err := checkFloors(mod, prod, pkgs, 86.0, &out, &errBuf); err == nil {
			t.Fatal("expected coverage gate failure")
		}
		if !strings.Contains(errBuf.String(), "missing for package: cmd/supagents") {
			t.Fatalf("stderr = %q, want missing cmd/supagents", errBuf.String())
		}
	})

	t.Run("fails below package and total floors", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		pkgs := []packageCoverage{
			{pkg: prod[0], percent: 65.0},
			{pkg: prod[1], percent: 75.0},
		}
		if err := checkFloors(mod, prod, pkgs, 70.0, &out, &errBuf); err == nil {
			t.Fatal("expected coverage gate failure")
		}
		for _, want := range []string{"below floor: . is 65.0%", "below floor: total is 70.0%"} {
			if !strings.Contains(errBuf.String(), want) {
				t.Errorf("stderr missing %q: %s", want, errBuf.String())
			}
		}
	})

	t.Run("fails on empty package list", func(t *testing.T) {
		t.Parallel()
		var out, errBuf bytes.Buffer
		if err := checkFloors(mod, prod, nil, 0, &out, &errBuf); err == nil {
			t.Fatal("expected error for empty package list")
		}
	})
}
