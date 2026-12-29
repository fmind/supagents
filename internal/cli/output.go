package cli

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/term"

	supagents "github.com/fmind/supagents/v6"
	"github.com/fmind/supagents/v6/internal/fsutil"
)

type colorConfig struct {
	mode    string
	noColor bool
}

type ttyChecker interface {
	IsTTY() bool
}

type errorEnvelope struct {
	ErrorCode string `json:"error_code"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
}

var ansiCodes = map[string]string{
	"bold":   "1",
	"dim":    "2",
	"header": "1;34",
	"red":    "1;31",
	"green":  "1;32",
	"yellow": "1;33",
	"cyan":   "36",
}

func isFileTTY(v any) bool {
	if tc, ok := v.(ttyChecker); ok {
		return tc.IsTTY()
	}
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func useColor(w io.Writer, cc colorConfig) bool {
	if cc.noColor || cc.mode == "never" {
		return false
	}
	if cc.mode == "always" {
		return true
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if fc := os.Getenv("FORCE_COLOR"); fc != "" && fc != "0" {
		return true
	}
	if cf := os.Getenv("CLICOLOR_FORCE"); cf != "" && cf != "0" {
		return true
	}
	if os.Getenv("CLICOLOR") == "0" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return isFileTTY(w)
}

func style(text, tone string, w io.Writer, cc colorConfig) string {
	if tone == "" || text == "" || !useColor(w, cc) {
		return text
	}
	code, ok := ansiCodes[tone]
	if !ok {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func writeErr(w io.Writer, line string) {
	_, _ = io.WriteString(w, line+"\n")
}

func writeOut(w io.Writer, s string) error {
	_, err := io.WriteString(w, s)
	if errors.Is(err, syscall.EPIPE) {
		return nil
	}
	return err
}

func escapeJSONControls(raw []byte) []byte {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRune(raw[i:])
		if r != '\n' && fsutil.IsControlRune(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
			i += size
			continue
		}
		b.Write(raw[i : i+size])
		i += size
	}
	return []byte(b.String())
}

func emitJSON(w io.Writer, payload any) error {
	var (
		raw []byte
		err error
	)
	if isFileTTY(w) && os.Getenv("TERM") != "dumb" {
		raw, err = json.Marshal(payload, jsontext.WithIndent("  "), jsontext.EscapeForHTML(false))
	} else {
		raw, err = json.Marshal(payload, jsontext.EscapeForHTML(false))
	}
	if err != nil {
		return err
	}
	if _, err := w.Write(escapeJSONControls(raw)); err != nil {
		if errors.Is(err, syscall.EPIPE) {
			return nil
		}
		return err
	}
	return writeOut(w, "\n")
}

func writeJSONError(w io.Writer, code, message, hint string) error {
	return emitJSON(w, errorEnvelope{
		ErrorCode: code,
		Message:   message,
		Hint:      hint,
	})
}

func writeTable(w io.Writer, headers []string, rows [][]string, toneFn func(row, col int, cell string) string, cc colorConfig) error {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = utf8.RuneCountInString(ttyText(w, h, cc))
	}
	for _, row := range rows {
		for i, cell := range row {
			if n := utf8.RuneCountInString(ttyText(w, cell, cc)); n > widths[i] {
				widths[i] = n
			}
		}
	}
	last := len(headers) - 1
	fmtCell := func(cell string, col int, tone string) string {
		safe := ttyText(w, cell, cc)
		styled := style(safe, tone, w, cc)
		if col == last {
			return styled
		}
		return styled + strings.Repeat(" ", max(0, widths[col]-utf8.RuneCountInString(safe)))
	}

	var b strings.Builder
	for i, h := range headers {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(fmtCell(h, i, "header"))
	}
	b.WriteByte('\n')
	for rIdx, row := range rows {
		for cIdx, cell := range row {
			if cIdx > 0 {
				b.WriteString("  ")
			}
			tone := ""
			if toneFn != nil {
				tone = toneFn(rIdx, cIdx, cell)
			}
			b.WriteString(fmtCell(cell, cIdx, tone))
		}
		b.WriteByte('\n')
	}
	return writeOut(w, b.String())
}

func printPathError(stderr io.Writer, pe supagents.PathError, cc colorConfig) {
	if pe.Path == "" {
		writeErr(stderr, fmt.Sprintf("%s: %s", style("ERROR", "red", stderr, cc), ttyText(stderr, pe.Message, cc)))
		return
	}
	writeErr(stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", stderr, cc), ttyText(stderr, pe.Path, cc), ttyText(stderr, pe.Message, cc)))
}

func printSourceIssues(stderr io.Writer, sources []*supagents.Source, cc colorConfig) {
	for _, src := range sources {
		for _, msg := range src.Warnings {
			writeErr(stderr, fmt.Sprintf("%s %s: %s", style("WARN", "yellow", stderr, cc), ttyText(stderr, src.Path, cc), ttyText(stderr, msg, cc)))
		}
		for _, msg := range src.Errors {
			writeErr(stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", stderr, cc), ttyText(stderr, src.Path, cc), ttyText(stderr, msg, cc)))
		}
	}
}

type jsonIssue struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

type jsonMapping struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Output string `json:"output"`
}

type jsonBuildPayload struct {
	OK        bool              `json:"ok"`
	Command   string            `json:"command"`
	Scope     string            `json:"scope"`
	SourceDir string            `json:"source_dir"`
	DryRun    bool              `json:"dry_run"`
	Written   []string          `json:"written"`
	Unchanged []string          `json:"unchanged"`
	Warnings  []jsonIssue       `json:"warnings"`
	Errors    []jsonIssue       `json:"errors"`
	Mappings  []jsonMapping     `json:"mappings"`
	Diffs     map[string]string `json:"diffs,omitzero"`
}

type jsonCheckPayload struct {
	OK                bool              `json:"ok"`
	Command           string            `json:"command"`
	Scope             string            `json:"scope"`
	SourceDir         string            `json:"source_dir"`
	OrphanScanSkipped bool              `json:"orphan_scan_skipped"`
	Changed           []string          `json:"changed"`
	Unchanged         []string          `json:"unchanged"`
	Obsolete          []string          `json:"obsolete"`
	Warnings          []jsonIssue       `json:"warnings"`
	Errors            []jsonIssue       `json:"errors"`
	Mappings          []jsonMapping     `json:"mappings"`
	Diffs             map[string]string `json:"diffs,omitzero"`
}

type jsonListPayload struct {
	OK        bool          `json:"ok"`
	Command   string        `json:"command"`
	Scope     string        `json:"scope"`
	SourceDir string        `json:"source_dir"`
	Mappings  []jsonMapping `json:"mappings"`
	Warnings  []jsonIssue   `json:"warnings"`
	Errors    []jsonIssue   `json:"errors"`
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func collectIssuesAndMappings(sources []*supagents.Source, fatal []supagents.PathError, plans []supagents.Plan) (warnings, errs []jsonIssue, mappings []jsonMapping) {
	warnings = make([]jsonIssue, 0)
	errs = make([]jsonIssue, 0, len(fatal))
	for _, src := range sources {
		for _, msg := range src.Warnings {
			warnings = append(warnings, jsonIssue{Source: src.Path, Message: msg})
		}
		for _, msg := range src.Errors {
			errs = append(errs, jsonIssue{Source: src.Path, Message: msg})
		}
	}
	for _, pe := range fatal {
		errs = append(errs, jsonIssue{Source: pe.Path, Message: pe.Message})
	}
	mappings = make([]jsonMapping, 0, len(plans))
	for _, p := range plans {
		mappings = append(mappings, jsonMapping{
			Source: p.Source.Path,
			Target: p.TargetName,
			Output: p.OutputPath,
		})
	}
	return warnings, errs, mappings
}

func nonNilDiffs(diffs map[string]string) map[string]string {
	if diffs == nil {
		return map[string]string{}
	}
	return diffs
}

func buildJSONPayload(
	res supagents.BuildResult,
	failed bool,
	scope supagents.Scope,
	sourceDir string,
	noWrite, wantDiff bool,
	diffs map[string]string,
) jsonBuildPayload {
	warnings, errs, mappings := collectIssuesAndMappings(res.Sources, res.FatalErrors, res.Plans)
	payload := jsonBuildPayload{
		OK:        !failed,
		Command:   "build",
		Scope:     string(scope),
		SourceDir: sourceDir,
		DryRun:    noWrite,
		Written:   nonNilSlice(res.Written),
		Unchanged: nonNilSlice(res.Unchanged),
		Warnings:  warnings,
		Errors:    errs,
		Mappings:  mappings,
	}
	if wantDiff {
		payload.Diffs = nonNilDiffs(diffs)
	}
	return payload
}

func checkJSONPayload(
	res supagents.CheckResult,
	failed bool,
	scope supagents.Scope,
	sourceDir string,
	wantDiff bool,
	diffs map[string]string,
) jsonCheckPayload {
	warnings, errs, mappings := collectIssuesAndMappings(res.Sources, res.FatalErrors, res.Plans)
	payload := jsonCheckPayload{
		OK:                !failed,
		Command:           "check",
		Scope:             string(scope),
		SourceDir:         sourceDir,
		OrphanScanSkipped: res.OrphanScanSkipped,
		Changed:           nonNilSlice(res.Changed),
		Unchanged:         nonNilSlice(res.Unchanged),
		Obsolete:          nonNilSlice(res.Obsolete),
		Warnings:          warnings,
		Errors:            errs,
		Mappings:          mappings,
	}
	if wantDiff {
		payload.Diffs = nonNilDiffs(diffs)
	}
	return payload
}

func listJSONPayload(res supagents.ListResult, failed bool, scope supagents.Scope, sourceDir string) jsonListPayload {
	warnings, errs, mappings := collectIssuesAndMappings(res.Sources, res.FatalErrors, res.Plans)
	return jsonListPayload{
		OK:        !failed,
		Command:   "list",
		Scope:     string(scope),
		SourceDir: sourceDir,
		Mappings:  mappings,
		Warnings:  warnings,
		Errors:    errs,
	}
}

// SanitizeTTYText escapes C0/C1 control characters (including \r, \n, \t, and ESC),
// Unicode line separators, and bidi spoofing runes so untrusted text cannot spoof terminal output.
func SanitizeTTYText(s string) string {
	return fsutil.EscapeControlRunes(s, nil, 0)
}

func ttyText(w io.Writer, s string, cc colorConfig) string {
	if isFileTTY(w) || useColor(w, cc) {
		return SanitizeTTYText(s)
	}
	return s
}

// SanitizeDiffForTTY escapes C0/C1 control characters (other than \n and \t),
// Unicode line separators, and bidi spoofing runes so untrusted diffs cannot spoof terminal output.
func SanitizeDiffForTTY(s string) string {
	return fsutil.EscapeControlRunes(s, func(r rune) bool { return r == '\n' || r == '\t' }, 0)
}

func renderBuildSummary(stdout io.Writer, res supagents.BuildResult, diffs []string, noWrite, verbose bool, cc colorConfig) error {
	return renderSummaryTable(stdout, res.Plans, res.Written, res.Unchanged, nil, diffs, false, noWrite, verbose, res.WarningCount(), res.ErrorCount(), cc)
}

func renderCheckSummary(stdout io.Writer, res supagents.CheckResult, diffs []string, verbose bool, cc colorConfig) error {
	return renderSummaryTable(stdout, res.Plans, res.Changed, res.Unchanged, res.Obsolete, diffs, true, true, verbose, res.WarningCount(), res.ErrorCount(), cc)
}

func renderSummaryTable(
	stdout io.Writer,
	plans []supagents.Plan,
	changed, unchanged, obsolete, diffs []string,
	isCheck, noWrite, verbose bool,
	warnCount, errCount int,
	cc colorConfig,
) error {
	verb := "wrote"
	if noWrite {
		verb = "would write"
	}
	writtenSet := make(map[string]bool, len(changed))
	for _, p := range changed {
		writtenSet[p] = true
	}
	unchangedSet := make(map[string]bool, len(unchanged))
	for _, p := range unchanged {
		unchangedSet[p] = true
	}
	var rows [][]string
	for _, p := range plans {
		switch {
		case writtenSet[p.OutputPath]:
			rows = append(rows, []string{p.Source.Name, p.TargetName, verb, p.OutputPath})
		case verbose && unchangedSet[p.OutputPath]:
			rows = append(rows, []string{p.Source.Name, p.TargetName, "unchanged", p.OutputPath})
		}
	}
	for _, o := range obsolete {
		rows = append(rows, []string{"-", "-", "obsolete", o})
	}
	if len(rows) > 0 {
		if err := writeTable(stdout, []string{"SOURCE", "TARGET", "STATUS", "OUTPUT"}, rows, buildSummaryTone, cc); err != nil {
			return err
		}
	}
	escapeDiff := isFileTTY(stdout) || useColor(stdout, cc)
	for _, d := range diffs {
		if escapeDiff {
			d = SanitizeDiffForTTY(d)
		}
		if err := writeOut(stdout, d); err != nil {
			return err
		}
	}
	summaryVerb := "written"
	if noWrite {
		summaryVerb = "would change"
	}
	obsoletePart := ""
	if isCheck {
		obsoletePart = fmt.Sprintf(", %d obsolete", len(obsolete))
	}
	line := fmt.Sprintf(
		"%s: %d %s, %d unchanged%s, %d warnings, %d errors\n",
		style("Summary", "bold", stdout, cc),
		len(changed), summaryVerb,
		len(unchanged),
		obsoletePart,
		warnCount,
		errCount,
	)
	return writeOut(stdout, line)
}

func buildSummaryTone(_, col int, cell string) string {
	switch col {
	case 0:
		if cell == "-" {
			return "dim"
		}
		return "bold"
	case 1:
		if cell == "-" {
			return "dim"
		}
		return "cyan"
	case 2:
		switch cell {
		case "wrote":
			return "green"
		case "would write":
			return "cyan"
		case "obsolete":
			return "yellow"
		case "unchanged":
			return "dim"
		}
	}
	return ""
}
