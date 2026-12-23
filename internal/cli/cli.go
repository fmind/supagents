// Package cli implements the urfave/cli/v3 command-line interface for supagents.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"

	supagents "github.com/fmind/supagents/v3"
	"github.com/fmind/supagents/v3/internal/fsutil"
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
	ErrSIGTERM        = errors.New("terminated by SIGTERM")
	errVersionPrinted = errors.New("version printed")
)

type operationalError struct{ msg string }

func (e operationalError) Error() string { return e.msg }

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
	noColor            bool
	allowCustomOutput  bool
	stdin              io.Reader
	stdout             io.Writer
	stderr             io.Writer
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

// Run executes supagents with the supplied argv, streams, and version string,
// returning a POSIX exit code (0 ok, 1 error/drift, 2 usage, 130 SIGINT, 143 SIGTERM).
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, version string) int {
	var unknownCmd string

	root := newRootCommand(stdin, stdout, stderr, version, &unknownCmd)
	err := root.Run(ctx, args)
	if code, ok := signalExitCode(ctx); ok {
		return code
	}
	if errors.Is(err, errVersionPrinted) {
		return exitOK
	}
	if err == nil && unknownCmd != "" {
		err = cli.Exit(fmt.Errorf("unknown command: %s", unknownCmd), exitUsage)
	}
	if err == nil || errors.Is(err, syscall.EPIPE) {
		return exitOK
	}
	if exitErr, ok := errors.AsType[cli.ExitCoder](err); ok {
		code := exitErr.ExitCode()
		if code == exitUsage && err.Error() != "" {
			writeErr(stderr, "supagents: "+ttyText(stderr, err.Error()))
		}
		return code
	}
	noColor := root.Bool("no-color")
	if opErr, ok := errors.AsType[operationalError](err); ok {
		writeErr(stderr, fmt.Sprintf("%s: %s", style("ERROR", "red", stderr, noColor), ttyText(stderr, opErr.msg)))
		return exitFail
	}
	writeErr(stderr, fmt.Sprintf("%s: %s", style("ERROR", "red", stderr, noColor), ttyText(stderr, err.Error())))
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
			&cli.BoolFlag{
				Name:  "no-color",
				Usage: "Disable ANSI color output.",
			},
		},
		Before: func(ctx context.Context, c *cli.Command) (context.Context, error) {
			if c.Bool("version") {
				if c.Args().Len() > 0 {
					return ctx, cli.Exit(fmt.Errorf("unexpected argument with --version: %s", c.Args().First()), exitUsage)
				}
				if err := writeOut(stdout, "supagents "+version+"\n"); err != nil {
					return ctx, err
				}
				return ctx, errVersionPrinted
			}
			return ctx, nil
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if unknownCmd != nil && *unknownCmd != "" {
				return cli.Exit(fmt.Errorf("unknown command: %s", *unknownCmd), exitUsage)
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

func resolveTargets(c *cli.Command, cfg *supagents.Config) (map[string]bool, error) {
	rawTargets := c.StringSlice("target")
	if len(rawTargets) == 0 {
		return nil, nil
	}
	targets := make(map[string]bool, len(rawTargets))
	var unknown []string
	for _, t := range rawTargets {
		upper := strings.ToUpper(t)
		if _, ok := cfg.Target(upper); !ok {
			if !slices.Contains(unknown, upper) {
				unknown = append(unknown, upper)
			}
			continue
		}
		targets[upper] = true
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, cli.Exit(fmt.Errorf("unknown target(s): %s. Known: %s", strings.Join(unknown, ", "), strings.Join(cfg.TargetNames(), ", ")), exitUsage)
	}
	return targets, nil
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
		return nil, operationalError{msg: fmt.Sprintf("cannot determine working directory: %v", err)}
	}
	scope, explicitScope, err := resolveScope(c, cwd)
	if err != nil {
		return nil, err
	}
	var resolvedSrc string
	if rawSrc != "" {
		resolvedSrc, err = fsutil.ExpandUser(rawSrc)
		if err != nil {
			return nil, cli.Exit(fmt.Errorf("source directory cannot be expanded: %w", err), exitUsage)
		}
	}
	cfg, err := supagents.LoadConfig(rawCfg)
	if err != nil {
		return nil, operationalError{msg: err.Error()}
	}
	targets, err := resolveTargets(c, cfg)
	if err != nil {
		return nil, err
	}
	effectiveDir := resolvedSrc
	if effectiveDir == "" {
		effectiveDir, err = supagents.SourceRoot(scope, cwd)
		if err != nil {
			return nil, operationalError{msg: fmt.Sprintf("cannot resolve source directory: %v", err)}
		}
	}
	absDir, err := filepath.Abs(effectiveDir)
	if err != nil {
		return nil, operationalError{msg: fmt.Sprintf("cannot resolve source directory: %v", err)}
	}
	noColor := c.Bool("no-color")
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
		noColor:            noColor,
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
		writeErr(stderr, fmt.Sprintf("Scope: %s (%s); sources: %s", scope, origin, ttyText(stderr, absDir)))
	}
	return ctx, nil
}
