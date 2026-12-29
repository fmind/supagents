// Command covcheck runs the offline Go test suite with merged unit and
// black-box GOCOVERDIR coverage, verifies go-claims drift in one pass, and
// enforces repository coverage floors.
package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	minTotalCoverage   = 80.0
	minPackageCoverage = 70.0
)

var (
	covPctLineRe = regexp.MustCompile(`^(\S+)\s+coverage:\s+([0-9]+(?:\.[0-9]+)?)% of statements$`)
	covTotalRe   = regexp.MustCompile(`^total\s+\(statements\)\s+([0-9]+(?:\.[0-9]+)?)%$`)
)

type packageCoverage struct {
	pkg     string
	percent float64
}

type testEvent struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	ImportPath string  `json:"ImportPath"`
	Test       string  `json:"Test"`
	Elapsed    float64 `json:"Elapsed"`
	Output     string  `json:"Output"`
}

func shortPkg(module, pkg string) string {
	if pkg == module {
		return "."
	}
	return strings.TrimPrefix(pkg, strings.TrimSuffix(module, "/")+"/")
}

func runGoOutput(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // invokes the local Go toolchain with fixed binary name and discovered packages
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if errBuf.Len() > 0 {
			return "", fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(errBuf.String()))
		}
		return "", fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return out.String(), nil
}

func parseModuleAndPackages(raw string) (string, []string, error) {
	var module string
	var pkgs []string
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		modPart, pkgPart, hasTab := strings.Cut(trimmed, "\t")
		if !hasTab {
			pkgPart = trimmed
		} else if module == "" && strings.TrimSpace(modPart) != "" {
			module = strings.TrimSpace(modPart)
		}
		pkg := strings.TrimSpace(pkgPart)
		if pkg == "" || strings.HasSuffix(pkg, "/internal/covcheck") {
			continue
		}
		pkgs = append(pkgs, pkg)
	}
	if len(pkgs) == 0 {
		return "", nil, errors.New("no production packages discovered from go list")
	}
	return module, pkgs, nil
}

func listProductionPackages(ctx context.Context) (string, []string, error) {
	raw, err := runGoOutput(ctx, "list", "-f", "{{if .Module}}{{.Module.Path}}{{end}}\t{{.ImportPath}}", "./...")
	if err != nil {
		return "", nil, err
	}
	return parseModuleAndPackages(raw)
}

func collectCovDirs(root string) ([]string, error) {
	seen := make(map[string]bool)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		seen[filepath.Dir(p)] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	return dirs, nil
}

func parseCovdataPercent(raw string) ([]packageCoverage, error) {
	var out []packageCoverage
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		m := covPctLineRe.FindStringSubmatch(trimmed)
		if m == nil {
			return nil, fmt.Errorf("unexpected covdata percent line: %q", trimmed)
		}
		pct, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			return nil, fmt.Errorf("invalid coverage percentage %q: %w", m[2], err)
		}
		out = append(out, packageCoverage{pkg: m[1], percent: pct})
	}
	if len(out) == 0 {
		return nil, errors.New("covdata percent returned no package coverage data")
	}
	return out, nil
}

func parseCovdataTotal(raw string) (float64, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for _, line := range slices.Backward(lines) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		m := covTotalRe.FindStringSubmatch(trimmed)
		if m == nil {
			return 0, fmt.Errorf("unexpected covdata func total line: %q", trimmed)
		}
		return strconv.ParseFloat(m[1], 64)
	}
	return 0, errors.New("covdata func returned no total coverage line")
}

func summarizeTestJSON(module string, raw []byte, failed bool, stdout, stderr io.Writer) {
	var passedPkgs, passedTests int
	var failBuf strings.Builder
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var ev testEvent
		if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
			if failed {
				failBuf.WriteString(line + "\n")
			}
			continue
		}
		switch {
		case ev.Action == "pass" && ev.Test == "":
			passedPkgs++
			_, _ = fmt.Fprintf(stdout, "ok  \t%s (%.2fs)\n", shortPkg(module, ev.Package), ev.Elapsed)
		case ev.Action == "pass":
			passedTests++
		case (ev.Action == "fail" || ev.Action == "build-fail") && ev.Test == "":
			pkg := ev.Package
			if pkg == "" {
				pkg = ev.ImportPath
			}
			_, _ = fmt.Fprintf(stderr, "FAIL\t%s (%.2fs)\n", shortPkg(module, pkg), ev.Elapsed)
		case (ev.Action == "output" || ev.Action == "build-output") && failed:
			failBuf.WriteString(ev.Output)
		}
	}
	if failed {
		_, _ = io.WriteString(stderr, failBuf.String())
		return
	}
	_, _ = fmt.Fprintf(stdout, "Tests: %d passed across %d packages\n", passedTests, passedPkgs)
}

func checkFloors(module string, prodPkgs []string, pkgs []packageCoverage, total float64, stdout, stderr io.Writer) error {
	if len(pkgs) == 0 {
		return errors.New("no package coverage entries to check")
	}
	seen := make(map[string]bool, len(pkgs))
	for _, pc := range pkgs {
		seen[pc.pkg] = true
	}
	var missing []string
	for _, pkg := range prodPkgs {
		if !seen[pkg] {
			missing = append(missing, shortPkg(module, pkg))
		}
	}
	slices.Sort(missing)
	for _, name := range missing {
		_, _ = fmt.Fprintf(stderr, "coverage missing for package: %s\n", name)
	}
	lowest := pkgs[0]
	var below []packageCoverage
	for _, pc := range pkgs {
		if pc.percent < lowest.percent {
			lowest = pc
		}
		if pc.percent < minPackageCoverage {
			below = append(below, pc)
		}
	}
	if _, err := fmt.Fprintf(stdout, "Coverage: %.1f%% total (floor: %.1f%%, min package: %.1f%%, lowest: %s %.1f%%)\n",
		total, minTotalCoverage, minPackageCoverage, shortPkg(module, lowest.pkg), lowest.percent); err != nil {
		return err
	}
	if len(missing) == 0 && total >= minTotalCoverage && len(below) == 0 {
		return nil
	}
	for _, pc := range below {
		_, _ = fmt.Fprintf(stderr, "coverage below floor: %s is %.1f%% (< %.1f%%)\n", shortPkg(module, pc.pkg), pc.percent, minPackageCoverage)
	}
	if total < minTotalCoverage {
		_, _ = fmt.Fprintf(stderr, "coverage below floor: total is %.1f%% (< %.1f%%)\n", total, minTotalCoverage)
	}
	return errors.New("coverage gate failed")
}

func run(ctx context.Context, stdout, stderr io.Writer) error {
	module, prodPkgs, err := listProductionPackages(ctx)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "supagents-cover-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	unitDir := filepath.Join(tmp, "unit")
	blackboxDir := filepath.Join(tmp, "blackbox")
	if err := os.MkdirAll(unitDir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(blackboxDir, 0o700); err != nil {
		return err
	}
	pkgCSV := strings.Join(prodPkgs, ",")

	testArgs := []string{
		"test", "-json", "-race", "-count=1", "-shuffle=on",
		"-cover", "-covermode=atomic", "-coverpkg=" + pkgCSV,
		"./...", "-args", "-test.gocoverdir=" + unitDir,
	}
	testCmd := exec.CommandContext(ctx, "go", testArgs...) //nolint:gosec // invokes the local Go toolchain with fixed binary name and discovered packages
	var testJSON bytes.Buffer
	testCmd.Stdout = &testJSON
	testCmd.Stderr = stderr
	testCmd.Env = append(os.Environ(), "TZ=UTC", "SUPAGENTS_TEST_GOCOVERDIR="+blackboxDir)
	testErr := testCmd.Run()
	summarizeTestJSON(module, testJSON.Bytes(), testErr != nil, stdout, stderr)
	if testErr != nil {
		return fmt.Errorf("coverage test run failed: %w", testErr)
	}

	claimsCmd := exec.CommandContext(ctx, "go", "tool", "go-claims", "check", "-stdin")
	claimsCmd.Stdin = bytes.NewReader(testJSON.Bytes())
	claimsCmd.Stdout = stdout
	claimsCmd.Stderr = stderr
	claimsCmd.Env = append(os.Environ(), "TZ=UTC")
	if err := claimsCmd.Run(); err != nil {
		return fmt.Errorf("claims drift check failed: %w", err)
	}

	unitDirs, err := collectCovDirs(unitDir)
	if err != nil {
		return err
	}
	if len(unitDirs) == 0 {
		return errors.New("unit coverage directory is empty; expected covdata files")
	}
	blackboxDirs, err := collectCovDirs(blackboxDir)
	if err != nil {
		return err
	}
	if len(blackboxDirs) == 0 {
		return errors.New("black-box coverage directory is empty; expected covdata files")
	}
	allDirs := make([]string, 0, len(unitDirs)+len(blackboxDirs))
	allDirs = append(allDirs, unitDirs...)
	allDirs = append(allDirs, blackboxDirs...)

	pkgArg := "-pkg=" + pkgCSV
	inArg := "-i=" + strings.Join(allDirs, ",")
	pctRaw, err := runGoOutput(ctx, "tool", "covdata", "percent", pkgArg, inArg)
	if err != nil {
		return err
	}
	funcRaw, err := runGoOutput(ctx, "tool", "covdata", "func", pkgArg, inArg)
	if err != nil {
		return err
	}
	pkgs, err := parseCovdataPercent(pctRaw)
	if err != nil {
		return err
	}
	total, err := parseCovdataTotal(funcRaw)
	if err != nil {
		return err
	}
	return checkFloors(module, prodPkgs, pkgs, total, stdout, stderr)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "covcheck: %v\n", err)
		os.Exit(1)
	}
}
