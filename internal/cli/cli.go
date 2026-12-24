// Package cli implements the urfave/cli/v3 command-line interface for supagents.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"

	supagents "github.com/fmind/supagents/v4"
)

const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

var (
	// ErrSIGINT signals exit code 130 when interrupted by os.Interrupt.
	ErrSIGINT = errors.New("interrupted by SIGINT")
	// ErrSIGTERM signals exit code 143 when terminated by SIGTERM.
	ErrSIGTERM = errors.New("terminated by SIGTERM")
)

type cliError struct {
	code     string
	exitCode int
	msg      string
	hint     string
}

func (e cliError) Error() string { return e.msg }
func (e cliError) ExitCode() int { return e.exitCode }

type runFlags struct {
	asJSON bool
	color  colorConfig
}

type runContext struct {
	config             *supagents.Config
	scope              supagents.Scope
	explicitScope      bool
	targets            map[string]bool
	sourceDir          string
	effectiveSourceDir string
	cwd                string
	quiet              bool
	asJSON             bool
	color              colorConfig
	allowCustomOutput  bool
	stdin              io.Reader
	stdout             io.Writer
	stderr             io.Writer
}

func validateColorMode(v string) error {
	switch v {
	case "", "auto", "always", "never":
		return nil
	default:
		return cli.Exit(fmt.Errorf("invalid --color value %q (expected auto, always, or never)", v), exitUsage)
	}
}

func effectiveString(c *cli.Command, name string) string {
	for _, cmd := range c.Lineage() {
		if cmd.IsSet(name) {
			return cmd.String(name)
		}
	}
	return c.Root().String(name)
}

func effectiveBool(c *cli.Command, name string) bool {
	for _, cmd := range c.Lineage() {
		if cmd.IsSet(name) {
			return cmd.Bool(name)
		}
	}
	return c.Root().Bool(name)
}

func colorConfigFrom(c *cli.Command) colorConfig {
	mode := effectiveString(c, "color")
	if mode == "" {
		mode = "auto"
	}
	return colorConfig{
		mode:    mode,
		noColor: effectiveBool(c, "no-color"),
	}
}

func commandFlagSpecs(cmd *cli.Command) (valueFlags map[string]bool, hasJSON bool) {
	valueFlags = make(map[string]bool)
	for _, f := range cmd.Flags {
		takesVal := false
		if doc, ok := f.(cli.DocGenerationFlag); ok {
			takesVal = doc.TakesValue()
		}
		for _, n := range f.Names() {
			if n == "json" {
				hasJSON = true
			}
			if !takesVal {
				continue
			}
			if len(n) == 1 {
				valueFlags["-"+n] = true
			} else {
				valueFlags["--"+n] = true
			}
		}
	}
	return valueFlags, hasJSON
}

func findSubcommand(cmd *cli.Command, name string) *cli.Command {
	for _, sub := range cmd.Commands {
		if sub.Name == name || slices.Contains(sub.Aliases, name) {
			return sub
		}
	}
	return nil
}

func parseBoolToken(v string) (val, ok bool) {
	switch strings.ToLower(v) {
	case "1", "true", "t":
		return true, true
	case "0", "false", "f":
		return false, true
	default:
		return false, false
	}
}

func applyPrescanColor(a string, flags *runFlags) {
	switch {
	case a == "--no-color":
		flags.color.noColor = true
	case strings.HasPrefix(a, "--no-color="):
		if b, ok := parseBoolToken(strings.TrimPrefix(a, "--no-color=")); ok {
			flags.color.noColor = b
		}
	case strings.HasPrefix(a, "--color="):
		switch v := strings.TrimPrefix(a, "--color="); v {
		case "auto", "always", "never":
			flags.color.mode = v
		}
	}
}

func applyPrescanFlagToken(a string, seenJSON *bool, flags *runFlags) {
	if a == "--json" {
		*seenJSON = true
		return
	}
	if raw, ok := strings.CutPrefix(a, "--json="); ok {
		if b, valid := parseBoolToken(raw); valid {
			*seenJSON = b
		}
		return
	}
	applyPrescanColor(a, flags)
}

func prescanFlags(root *cli.Command, args []string) runFlags {
	cur := root
	valueFlags, hasJSON := commandFlagSpecs(cur)
	seenJSON := false
	flags := runFlags{color: colorConfig{mode: "auto"}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if valueFlags[a] {
			if a == "--color" && i+1 < len(args) {
				applyPrescanColor("--color="+args[i+1], &flags)
			}
			i++
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if cur == root && a == "--version" {
				return runFlags{asJSON: false, color: flags.color}
			}
			applyPrescanFlagToken(a, &seenJSON, &flags)
			continue
		}
		if sub := findSubcommand(cur, a); sub != nil {
			cur = sub
			subVal, subJSON := commandFlagSpecs(cur)
			maps.Copy(valueFlags, subVal)
			hasJSON = hasJSON || subJSON
		}
	}
	flags.asJSON = hasJSON && seenJSON
	return flags
}

func attachFlagCapture(cmd *cli.Command, capture func(*cli.Command)) {
	prevBefore := cmd.Before
	cmd.Before = func(ctx context.Context, c *cli.Command) (context.Context, error) {
		if c.IsSet("color") && c.String("color") == "" {
			return ctx, cli.Exit(errors.New(`invalid --color value "" (expected auto, always, or never)`), exitUsage)
		}
		capture(c)
		if prevBefore != nil {
			return prevBefore(ctx, c)
		}
		return ctx, nil
	}
	for _, sub := range cmd.Commands {
		attachFlagCapture(sub, capture)
	}
}

func signalExitCode(ctx context.Context) (int, bool) {
	if ctx.Err() == nil {
		return 0, false
	}
	cause := context.Cause(ctx)
	if errors.Is(cause, ErrSIGTERM) {
		return 143, true
	}
	if errors.Is(cause, ErrSIGINT) {
		return 130, true
	}
	return 0, false
}

func classifyErrorCode(msg string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "does not exist") || strings.Contains(lower, "not found"):
		return "not_found"
	case strings.Contains(lower, "already exists") || strings.Contains(lower, "refusing") ||
		strings.Contains(lower, "multiple outputs") || strings.Contains(lower, "overwrite") ||
		strings.Contains(lower, "cannot clean"):
		return "conflict"
	case strings.Contains(lower, "write failed") || strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "cannot access"):
		return "io_error"
	default:
		return "runtime_error"
	}
}

func emitCLIError(stderr io.Writer, flags runFlags, code string, exitCode int, msg, hint string) {
	if msg == "" {
		return
	}
	if flags.asJSON {
		_ = writeJSONError(stderr, code, msg, hint)
		return
	}
	if exitCode == exitUsage {
		writeErr(stderr, "supagents: "+ttyText(stderr, msg, flags.color))
		return
	}
	writeErr(stderr, fmt.Sprintf("%s: %s", style("ERROR", "red", stderr, flags.color), ttyText(stderr, msg, flags.color)))
}

// Run executes supagents with the supplied argv, streams, and version string,
// returning a POSIX exit code (0 ok, 1 error/drift, 2 usage, 130 SIGINT, 143 SIGTERM).
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, version string) int {
	var unknownCmd string
	var flags runFlags
	capture := func(c *cli.Command) {
		if c == nil {
			return
		}
		flags.color = colorConfigFrom(c)
		flags.asJSON = effectiveBool(c, "json")
	}

	root := newRootCommand(stdin, stdout, stderr, version, &unknownCmd)
	attachFlagCapture(root, capture)
	flags = prescanFlags(root, args[1:])
	err := root.Run(ctx, args)
	if code, ok := signalExitCode(ctx); ok {
		return code
	}
	if err == nil && unknownCmd != "" {
		err = cli.Exit(fmt.Errorf("unknown command: %s", unknownCmd), exitUsage)
	}
	if err == nil || errors.Is(err, syscall.EPIPE) {
		return exitOK
	}
	if ce, ok := errors.AsType[cliError](err); ok {
		emitCLIError(stderr, flags, ce.code, ce.exitCode, ce.msg, ce.hint)
		return ce.exitCode
	}
	if exitErr, ok := errors.AsType[cli.ExitCoder](err); ok {
		code := exitErr.ExitCode()
		errCode := "runtime_error"
		hint := ""
		if code == exitUsage {
			errCode = "usage_error"
			hint = "Run with --help for usage."
		}
		emitCLIError(stderr, flags, errCode, code, err.Error(), hint)
		return code
	}
	emitCLIError(stderr, flags, classifyErrorCode(err.Error()), exitFail, err.Error(), "")
	return exitFail
}

func sharedFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{
			Name:    "global",
			Aliases: []string{"g"},
			Usage:   "Operate on global scope (~/.agents/supagents/).",
		},
		&cli.BoolFlag{
			Name:    "project",
			Aliases: []string{"p"},
			Usage:   "Operate on project scope (./.agents/supagents/).",
		},
		&cli.StringSliceFlag{
			Name:    "target",
			Aliases: []string{"t"},
			Usage:   "Operate only on the named target(s); repeatable, case-insensitive.",
		},
		&cli.StringFlag{
			Name:    "config",
			Aliases: []string{"c"},
			Sources: cli.EnvVars("SUPAGENTS_CONFIG"),
			Usage:   "Path to a supagents config file (default: $XDG_CONFIG_HOME/supagents/config.yaml).",
		},
		&cli.StringFlag{
			Name:    "source-dir",
			Sources: cli.EnvVars("SUPAGENTS_SOURCE_DIR"),
			Usage:   "Override the source directory; scope still selects outputs.",
		},
		&cli.BoolFlag{
			Name:    "quiet",
			Aliases: []string{"q"},
			Usage:   "Suppress routine status output.",
		},
		&cli.BoolFlag{
			Name:  "json",
			Usage: "Emit one machine-readable JSON object on stdout.",
		},
		&cli.StringFlag{
			Name:      "color",
			Usage:     "Control ANSI color output (auto, always, never).",
			Validator: validateColorMode,
		},
		&cli.BoolFlag{
			Name:  "no-color",
			Usage: "Disable ANSI color output.",
		},
	}
}

func customOutputFlag() cli.Flag {
	return &cli.BoolFlag{
		Name:  "allow-custom-output",
		Usage: "Allow OUTPUT directives outside the target output directory (still confined to scope and suffix).",
	}
}

func newRootCommand(stdin io.Reader, stdout, stderr io.Writer, version string, unknownCmd *string) *cli.Command {
	onUsage := func(_ context.Context, _ *cli.Command, err error, _ bool) error {
		return cli.Exit(err, exitUsage)
	}
	return &cli.Command{
		Name:                  "supagents",
		Usage:                 "Maintain shared subagent instructions across AI coding tools.",
		HideVersion:           true,
		Writer:                stdout,
		ErrWriter:             stderr,
		EnableShellCompletion: true,
		ExitErrHandler:        func(_ context.Context, _ *cli.Command, _ error) {},
		OnUsageError:          onUsage,
		CommandNotFound: func(_ context.Context, _ *cli.Command, cmd string) {
			if unknownCmd != nil && *unknownCmd == "" {
				*unknownCmd = cmd
			}
		},
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "version",
				Local: true,
				Usage: "Show version and exit.",
			},
			&cli.StringFlag{
				Name:      "color",
				Value:     "auto",
				Usage:     "Control ANSI color output (auto, always, never).",
				Validator: validateColorMode,
			},
			&cli.BoolFlag{
				Name:  "no-color",
				Usage: "Disable ANSI color output.",
			},
		},
		Before: func(ctx context.Context, c *cli.Command) (context.Context, error) {
			if c.Bool("version") && c.Args().Len() > 0 {
				return ctx, cli.Exit(fmt.Errorf("unexpected argument with --version: %s", c.Args().First()), exitUsage)
			}
			return ctx, nil
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if c.Bool("version") {
				return writeOut(stdout, "supagents version "+version+"\n")
			}
			if c.Args().Len() > 0 {
				return cli.Exit(fmt.Errorf("unknown command: %s", c.Args().First()), exitUsage)
			}
			prevWriter := c.Writer
			c.Writer = stderr
			helpErr := cli.ShowAppHelp(c)
			c.Writer = prevWriter
			if helpErr != nil {
				return helpErr
			}
			return cli.Exit("", exitUsage)
		},
		Description: "Examples:\n  supagents init reviewer --project --target claude --target codex\n  supagents build --project --diff\n  supagents build --project --strict\n  supagents check --project --strict --json\n  supagents clean --project --dry-run\n\nExit codes:\n  0    Success\n  1    Operational error (drift, source/config/I/O error, strict warning, or refused write)\n  2    CLI usage error (invalid flags, unknown --target, or missing subcommand)\n  130  Interrupted (SIGINT)\n  143  Terminated (SIGTERM)",
		Commands: []*cli.Command{
			buildCommand(stdin, stdout, stderr, onUsage),
			checkCommand(stdin, stdout, stderr, onUsage),
			cleanCommand(stdin, stdout, stderr, onUsage),
			initCommand(stdin, stdout, stderr, onUsage),
			listCommand(stdin, stdout, stderr, onUsage),
		},
	}
}

func validatePathFlag(c *cli.Command, name string) (string, error) {
	val := c.String(name)
	if !c.IsSet(name) && val == "" {
		return "", nil
	}
	if strings.TrimSpace(val) == "" || strings.ContainsRune(val, 0) {
		return "", cli.Exit(fmt.Errorf("--%s must be non-empty and contain no NUL bytes", name), exitUsage)
	}
	return val, nil
}

func resolveScope(c *cli.Command, cwd string) (supagents.Scope, bool, error) {
	globalScope := c.Bool("global")
	projectScope := c.Bool("project")
	if globalScope && projectScope {
		return "", false, cli.Exit(errors.New("--global and --project are mutually exclusive"), exitUsage)
	}
	if globalScope {
		return supagents.ScopeGlobal, true, nil
	}
	if projectScope {
		return supagents.ScopeProject, true, nil
	}
	return supagents.DetectScope(cwd), false, nil
}

func prepare(c *cli.Command, stdin io.Reader, stdout, stderr io.Writer) (*runContext, error) {
	rawCfg, err := validatePathFlag(c, "config")
	if err != nil {
		return nil, err
	}
	rawSrc, err := validatePathFlag(c, "source-dir")
	if err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, cliError{code: "io_error", exitCode: exitFail, msg: fmt.Sprintf("cannot determine working directory: %v", err)}
	}
	scope, explicitScope, err := resolveScope(c, cwd)
	if err != nil {
		return nil, err
	}
	var resolvedSrc string
	if rawSrc != "" {
		resolvedSrc, err = supagents.ExpandPath(rawSrc)
		if err != nil {
			return nil, cli.Exit(fmt.Errorf("source directory cannot be expanded: %w", err), exitUsage)
		}
	}
	cfg, err := supagents.LoadConfig(rawCfg)
	if err != nil {
		return nil, cliError{code: classifyErrorCode(err.Error()), exitCode: exitFail, msg: err.Error()}
	}
	var targets map[string]bool
	if rawTargets := c.StringSlice("target"); len(rawTargets) > 0 {
		targets, err = cfg.ResolveTargets(rawTargets)
		if err != nil {
			return nil, cli.Exit(err, exitUsage)
		}
	}
	effectiveDir := resolvedSrc
	if effectiveDir == "" {
		effectiveDir, err = supagents.SourceRoot(scope, cwd)
		if err != nil {
			return nil, cliError{code: "runtime_error", exitCode: exitFail, msg: fmt.Sprintf("cannot resolve source directory: %v", err)}
		}
	}
	absDir, err := filepath.Abs(effectiveDir)
	if err != nil {
		return nil, cliError{code: "runtime_error", exitCode: exitFail, msg: fmt.Sprintf("cannot resolve source directory: %v", err)}
	}
	ctx := &runContext{
		config:             cfg,
		scope:              scope,
		explicitScope:      explicitScope,
		targets:            targets,
		sourceDir:          resolvedSrc,
		effectiveSourceDir: absDir,
		cwd:                cwd,
		quiet:              c.Bool("quiet"),
		asJSON:             c.Bool("json"),
		color:              colorConfigFrom(c),
		allowCustomOutput:  c.Bool("allow-custom-output"),
		stdin:              stdin,
		stdout:             stdout,
		stderr:             stderr,
	}
	if !ctx.quiet && !ctx.asJSON {
		origin := "auto-detected"
		if explicitScope {
			origin = "explicit"
		}
		writeErr(stderr, fmt.Sprintf("Scope: %s (%s); sources: %s", scope, origin, ttyText(stderr, absDir, ctx.color)))
	}
	return ctx, nil
}
