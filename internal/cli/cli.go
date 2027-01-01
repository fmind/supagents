// Package cli implements the urfave/cli/v3 command-line interface for supagents.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"

	supagents "github.com/fmind/supagents/v7"
	"github.com/fmind/supagents/v7/internal/fsutil"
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
	targets            []string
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

func (ctx *runContext) workspace() supagents.Workspace {
	return supagents.Workspace{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	}
}

func validateColorMode(v string) error {
	switch v {
	case "", "auto", "always", "never":
		return nil
	default:
		return cli.Exit(fmt.Errorf("invalid --color value %q (expected auto, always, or never)", v), exitUsage)
	}
}

func validateScopeMode(v string) error {
	switch v {
	case "", string(supagents.ScopeProject), string(supagents.ScopeGlobal):
		return nil
	default:
		return cli.Exit(fmt.Errorf("invalid --scope value %q (expected project or global)", v), exitUsage)
	}
}

func colorConfigFrom(c *cli.Command) colorConfig {
	for _, cmd := range c.Lineage() {
		if cmd.IsSet("no-color") && cmd.Bool("no-color") {
			return colorConfig{mode: "never", noColor: true}
		}
		if cmd.IsSet("color") {
			return colorConfig{mode: cmd.String("color"), noColor: false}
		}
		if cmd.IsSet("no-color") {
			return colorConfig{mode: "auto", noColor: false}
		}
	}
	return colorConfig{mode: "auto", noColor: false}
}

func commandFlagSpecs(cmd *cli.Command) (valueFlags map[string]bool, hasJSON bool) {
	valueFlags = make(map[string]bool)
	for _, f := range cmd.Flags {
		takesVal := false
		if doc, ok := f.(cli.DocGenerationFlag); ok {
			takesVal = doc.TakesValue()
		}
		for _, name := range f.Names() {
			if name == "json" {
				hasJSON = true
			}
			if !takesVal {
				continue
			}
			if len(name) == 1 {
				valueFlags["-"+name] = true
			} else {
				valueFlags["--"+name] = true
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

func isVersionFlagActive(a string) bool {
	if a == "--version" {
		return true
	}
	if raw, ok := strings.CutPrefix(a, "--version="); ok {
		b, valid := parseBoolToken(raw)
		return valid && b
	}
	return false
}

func applyPrescanColor(a string, cc *colorConfig) bool {
	switch {
	case a == "--no-color":
		cc.noColor = true
		return true
	case strings.HasPrefix(a, "--no-color="):
		if b, ok := parseBoolToken(strings.TrimPrefix(a, "--no-color=")); ok {
			cc.noColor = b
			return true
		}
	case strings.HasPrefix(a, "--color="):
		switch v := strings.TrimPrefix(a, "--color="); v {
		case "auto", "always", "never":
			cc.mode = v
			return true
		}
	}
	return false
}

func applyPrescanJSON(a string, seenJSON *bool) bool {
	if a == "--json" {
		*seenJSON = true
		return true
	}
	if raw, ok := strings.CutPrefix(a, "--json="); ok {
		if b, valid := parseBoolToken(raw); valid {
			*seenJSON = b
		}
		return true
	}
	return false
}

type prescanState struct {
	cur         *cli.Command
	valueFlags  map[string]bool
	hasJSON     bool
	rootColor   colorConfig
	subColor    colorConfig
	subColorSet bool
	inSubcmd    bool
	seenJSON    bool
}

func (s *prescanState) recordColor(tok string) {
	target := &s.rootColor
	if s.inSubcmd {
		target = &s.subColor
	}
	if applyPrescanColor(tok, target) && s.inSubcmd {
		s.subColorSet = true
	}
}

func (s *prescanState) enterSubcommand(name string) bool {
	sub := findSubcommand(s.cur, name)
	if sub == nil {
		return false
	}
	s.cur = sub
	s.valueFlags, s.hasJSON = commandFlagSpecs(sub)
	s.inSubcmd = true
	return true
}

func (s *prescanState) recordFlag(tok string) (stopVersion bool) {
	if !s.inSubcmd && isVersionFlagActive(tok) {
		return true
	}
	if !s.hasJSON || !applyPrescanJSON(tok, &s.seenJSON) {
		s.recordColor(tok)
	}
	return false
}

func prescanFlags(root *cli.Command, args []string) runFlags {
	valueFlags, hasJSON := commandFlagSpecs(root)
	s := prescanState{
		cur:        root,
		valueFlags: valueFlags,
		hasJSON:    hasJSON,
		rootColor:  colorConfig{mode: "auto"},
		subColor:   colorConfig{mode: "auto"},
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if s.valueFlags[a] {
			if a == "--color" && i+1 < len(args) {
				s.recordColor("--color=" + args[i+1])
			}
			i++
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if s.recordFlag(a) {
				return runFlags{asJSON: false, color: s.rootColor}
			}
			continue
		}
		if !s.inSubcmd && !s.enterSubcommand(a) {
			break
		}
	}
	color := s.rootColor
	if s.subColorSet {
		color = s.subColor
	}
	return runFlags{asJSON: s.hasJSON && s.seenJSON, color: color}
}

func attachFlagCapture(cmd *cli.Command, capture func(*cli.Command)) {
	prevBefore := cmd.Before
	cmd.Before = func(ctx context.Context, c *cli.Command) (context.Context, error) {
		capture(c)
		if c.IsSet("color") && c.String("color") == "" {
			return ctx, cli.Exit(errors.New(`invalid --color value "" (expected auto, always, or never)`), exitUsage)
		}
		if c != c.Root() && c.IsSet("scope") && c.String("scope") == "" {
			return ctx, cli.Exit(errors.New(`invalid --scope value "" (expected project or global)`), exitUsage)
		}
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

func classifyErrorCode(err error) string {
	if err == nil {
		return "runtime_error"
	}
	if ce, ok := errors.AsType[*supagents.ConfigError](err); ok {
		if ce.Err != nil {
			return classifyErrorCode(ce.Err)
		}
		return "runtime_error"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, supagents.ErrScopeRequired), errors.Is(err, supagents.ErrUnknownTarget):
		return "usage_error"
	case errors.Is(err, os.ErrNotExist):
		return "not_found"
	case errors.Is(err, os.ErrPermission):
		return "io_error"
	case errors.Is(err, os.ErrExist),
		errors.Is(err, supagents.ErrUnownedFile),
		errors.Is(err, supagents.ErrCollision),
		errors.Is(err, supagents.ErrSymlink),
		errors.Is(err, supagents.ErrNonRegular):
		return "conflict"
	}
	if _, ok := errors.AsType[*fs.PathError](err); ok {
		return "io_error"
	}
	if _, ok := errors.AsType[*os.LinkError](err); ok {
		return "io_error"
	}
	return "runtime_error"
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
	if len(args) == 0 {
		args = []string{"supagents"}
	}
	var unknownCmd string
	var flags runFlags
	capture := func(c *cli.Command) {
		if c == nil {
			return
		}
		flags.color = colorConfigFrom(c)
		if c != c.Root() {
			flags.asJSON = c.Bool("json")
		}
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
	emitCLIError(stderr, flags, classifyErrorCode(err), exitFail, err.Error(), "")
	return exitFail
}

func sharedFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:      "scope",
			Aliases:   []string{"s"},
			Sources:   cli.EnvVars("SUPAGENTS_SCOPE"),
			Usage:     "Target scope: project or global (auto-detected when unset).",
			Validator: validateScopeMode,
		},
		&cli.StringSliceFlag{
			Name:    "target",
			Aliases: []string{"t"},
			Usage:   "Operate only on the named target(s), repeatable and case-insensitive.",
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
			Usage:   "Override the source directory (requires --scope or SUPAGENTS_SCOPE).",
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
		Description: "Examples:\n  supagents init reviewer --scope project --target claude --target codex\n  supagents build --scope project --diff\n  supagents build --scope project --strict\n  supagents check --scope project --strict --json\n  supagents clean --scope project --dry-run\n\nExit codes:\n  0    Success\n  1    Operational error (drift, source/config/I/O error, strict warning, or refused write)\n  2    CLI usage error (invalid flags, unknown --target, or missing subcommand)\n  130  Interrupted (SIGINT)\n  143  Terminated (SIGTERM)",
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

func resolveScope(c *cli.Command, cwd string, hasSourceDir bool) (supagents.Scope, bool, error) {
	raw := c.String("scope")
	if raw != "" {
		return supagents.Scope(raw), true, nil
	}
	if hasSourceDir {
		return "", false, cliError{
			code:     "usage_error",
			exitCode: exitUsage,
			msg:      "--scope is required when --source-dir is set",
			hint:     "Pass --scope project or --scope global (or set SUPAGENTS_SCOPE).",
		}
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
	scope, explicitScope, err := resolveScope(c, cwd, rawSrc != "")
	if err != nil {
		return nil, err
	}
	var resolvedSrc string
	if rawSrc != "" {
		resolvedSrc, err = fsutil.ExpandUser(rawSrc)
		if err != nil {
			return nil, cli.Exit(fmt.Errorf("source directory cannot be expanded: %w", err), exitUsage)
		}
		if !filepath.IsAbs(resolvedSrc) {
			resolvedSrc = filepath.Join(cwd, resolvedSrc)
		}
	}
	cfg, err := supagents.LoadConfig(rawCfg)
	if err != nil {
		return nil, cliError{code: classifyErrorCode(err), exitCode: exitFail, msg: err.Error()}
	}
	var targets []string
	if rawTargets := c.StringSlice("target"); len(rawTargets) > 0 {
		if err := cfg.ValidateTargets(rawTargets); err != nil {
			return nil, cli.Exit(err, exitUsage)
		}
		targets = rawTargets
	}
	effectiveDir := resolvedSrc
	if effectiveDir == "" {
		effectiveDir, err = (supagents.Workspace{Scope: scope, CWD: cwd}).SourceRoot()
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
