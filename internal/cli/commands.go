package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	supagents "github.com/fmind/supagents/v6"
)

func rejectExtraArgs(c *cli.Command) error {
	if c.Args().Len() > 0 {
		return cli.Exit(fmt.Errorf("unexpected argument(s): %s", strings.Join(c.Args().Slice(), " ")), exitUsage)
	}
	return nil
}

func collectDiffs(
	ctx *runContext,
	paths []string,
	diffFn func(path string) (string, error),
	fatal *[]supagents.PathError,
) (map[string]string, []string) {
	diffsMap := make(map[string]string, len(paths))
	var ordered []string
	for _, path := range paths {
		d, err := diffFn(path)
		if err != nil {
			*fatal = append(*fatal, supagents.PathError{Path: path, Message: err.Error(), Err: err})
			if !ctx.asJSON {
				writeErr(ctx.stderr, fmt.Sprintf("%s Could not preview %s: %s", style("ERROR", "red", ctx.stderr, ctx.color), ttyText(ctx.stderr, path, ctx.color), ttyText(ctx.stderr, err.Error(), ctx.color)))
			}
			continue
		}
		diffsMap[path] = d
		ordered = append(ordered, d)
	}
	return diffsMap, ordered
}

func diffPathsFor(plans []supagents.Plan, changed, obsolete []string) []string {
	changedSet := make(map[string]bool, len(changed))
	for _, p := range changed {
		changedSet[p] = true
	}
	paths := make([]string, 0, len(changed)+len(obsolete))
	for _, plan := range plans {
		if changedSet[plan.OutputPath] {
			paths = append(paths, plan.OutputPath)
		}
	}
	paths = append(paths, obsolete...)
	return paths
}

func reportFatalAndSourceIssues(ctx *runContext, sources []*supagents.Source, fatal []supagents.PathError) {
	if ctx.asJSON {
		return
	}
	printSourceIssues(ctx.stderr, sources, ctx.color)
	for _, pe := range fatal {
		printPathError(ctx.stderr, pe, ctx.color)
	}
}

func preReportError(ctx *runContext, err error) error {
	if !ctx.asJSON {
		if pe, ok := errors.AsType[supagents.PathError](err); ok {
			printPathError(ctx.stderr, pe, ctx.color)
			return cli.Exit("", exitFail)
		}
	}
	return cliError{code: classifyErrorCode(err), exitCode: exitFail, msg: err.Error()}
}

func runBuild(goCtx context.Context, ctx *runContext, dryRun, wantDiff, strict, verbose bool) error {
	noWrite := dryRun || wantDiff
	res, err := supagents.Build(goCtx, supagents.BuildOptions{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
		DryRun:            noWrite,
		Strict:            strict,
	})
	if err != nil {
		return preReportError(ctx, err)
	}
	reportFatalAndSourceIssues(ctx, res.Sources, res.FatalErrors)
	var diffsMap map[string]string
	var orderedDiffs []string
	if wantDiff && res.ErrorCount() == 0 {
		paths := diffPathsFor(res.Plans, res.Written, nil)
		diffsMap, orderedDiffs = collectDiffs(ctx, paths, res.Diff, &res.FatalErrors)
	}
	failed := !res.OK(strict)
	if err := emitBuildOutput(ctx, res, failed, noWrite, wantDiff, verbose, diffsMap, orderedDiffs); err != nil {
		return err
	}
	if failed {
		return cli.Exit("", exitFail)
	}
	return nil
}

func emitBuildOutput(
	ctx *runContext,
	res supagents.BuildResult,
	failed, noWrite, wantDiff, verbose bool,
	diffsMap map[string]string,
	orderedDiffs []string,
) error {
	if ctx.asJSON {
		return emitJSON(ctx.stdout, buildJSONPayload(res, failed, ctx.scope, ctx.effectiveSourceDir, noWrite, wantDiff, diffsMap))
	}
	if ctx.quiet || (len(res.FatalErrors) > 0 && len(res.Written) == 0) {
		return nil
	}
	return renderBuildSummary(ctx.stdout, res, orderedDiffs, noWrite, verbose, ctx.color)
}

func runCheck(goCtx context.Context, ctx *runContext, wantDiff, strict, verbose bool) error {
	res, err := supagents.Check(goCtx, supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	})
	if err != nil {
		return preReportError(ctx, err)
	}
	reportFatalAndSourceIssues(ctx, res.Sources, res.FatalErrors)
	var diffsMap map[string]string
	var orderedDiffs []string
	if wantDiff && res.ErrorCount() == 0 {
		paths := diffPathsFor(res.Plans, res.Changed, res.Obsolete)
		diffsMap, orderedDiffs = collectDiffs(ctx, paths, res.Diff, &res.FatalErrors)
	}
	if res.OrphanScanSkipped && !ctx.asJSON {
		writeErr(ctx.stderr, "Orphan scan skipped: resolve source errors or warnings to determine ownership.")
	}
	failed := !res.OK(strict)
	if ctx.asJSON {
		if err := emitJSON(ctx.stdout, checkJSONPayload(res, failed, ctx.scope, ctx.effectiveSourceDir, wantDiff, diffsMap)); err != nil {
			return err
		}
	} else if !ctx.quiet && len(res.FatalErrors) == 0 {
		if err := renderCheckSummary(ctx.stdout, res, orderedDiffs, verbose, ctx.color); err != nil {
			return err
		}
	}
	if failed {
		return cli.Exit("", exitFail)
	}
	return nil
}

func buildCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	flags := append(sharedFlags(), customOutputFlag(),
		&cli.BoolFlag{Name: "dry-run", Aliases: []string{"n"}, Usage: "Preview actions without writing files."},
		&cli.BoolFlag{Name: "diff", Usage: "Show unified content diffs without writing."},
		&cli.BoolFlag{Name: "strict", Usage: "Fail on source warnings and write nothing on warnings."},
		&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Also print unchanged files."},
	)
	return &cli.Command{
		Name:         "build",
		Usage:        "Compile sources to target outputs.",
		Description:  "Mutating unless --dry-run or --diff. Env: SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, SUPAGENTS_SOURCE_DIR.\n--json emits {ok, command, scope, source_dir, dry_run, written, unchanged, warnings, errors, mappings, diffs?}. Pre-report failures emit a JSON error envelope on stderr.\n\nExamples:\n  supagents build --scope project --diff\n  supagents build --scope project --strict\n  supagents build --scope project --strict --json",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := rejectExtraArgs(c); err != nil {
				return err
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			return runBuild(goCtx, ctx, c.Bool("dry-run"), c.Bool("diff"), c.Bool("strict"), c.Bool("verbose"))
		},
	}
}

func checkCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	flags := append(sharedFlags(), customOutputFlag(),
		&cli.BoolFlag{Name: "strict", Usage: "Fail on source warnings."},
		&cli.BoolFlag{Name: "diff", Usage: "Show unified content diffs for missing, modified, and obsolete outputs."},
		&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Also print unchanged files."},
	)
	return &cli.Command{
		Name:         "check",
		Usage:        "Check missing, modified, and obsolete outputs without writing (read-only).",
		Description:  "Read-only. Env: SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, SUPAGENTS_SOURCE_DIR.\n--json emits {ok, command, scope, source_dir, orphan_scan_skipped, changed, unchanged, obsolete, warnings, errors, mappings, diffs?}. Pre-report failures emit a JSON error envelope on stderr.\n\nExamples:\n  supagents check --scope project --strict\n  supagents check --scope project --diff\n  supagents check --scope project --strict --json",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := rejectExtraArgs(c); err != nil {
				return err
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			return runCheck(goCtx, ctx, c.Bool("diff"), c.Bool("strict"), c.Bool("verbose"))
		},
	}
}

func confirmAutoGlobalClean(goCtx context.Context, ctx *runContext, orphans []string, noInput bool) (bool, error) {
	if noInput || ctx.asJSON || !isFileTTY(ctx.stdin) {
		msg := fmt.Sprintf("refusing to remove %d global orphan(s) under auto-detected global scope without --scope global or --yes", len(orphans))
		hint := "Preview with 'supagents clean --scope global --dry-run'."
		if ctx.asJSON {
			return false, cliError{code: "conflict", exitCode: exitFail, msg: msg, hint: hint}
		}
		writeErr(ctx.stderr, fmt.Sprintf("%s: %s. %s", style("ERROR", "red", ctx.stderr, ctx.color), msg, hint))
		return false, nil
	}
	for _, p := range orphans {
		writeErr(ctx.stderr, "  "+ttyText(ctx.stderr, p, ctx.color))
	}
	_, _ = fmt.Fprintf(ctx.stderr, "Remove %d global orphan(s) under auto-detected global scope? [y/N]: ", len(orphans))
	answerCh := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(io.LimitReader(ctx.stdin, 64))
		answer, _ := reader.ReadString('\n')
		answerCh <- answer
	}()
	select {
	case <-goCtx.Done():
		return false, goCtx.Err()
	case answer := <-answerCh:
		trimmed := strings.ToLower(strings.TrimSpace(answer))
		if trimmed != "y" && trimmed != "yes" {
			writeErr(ctx.stderr, "Aborted.")
			return false, nil
		}
		return true, nil
	}
}

func emitCleanOutput(ctx *runContext, processed []string, cleanErrs []jsonIssue, firstErr error, dryRun bool) error {
	failed := len(cleanErrs) > 0
	if ctx.asJSON {
		if failed && len(processed) == 0 {
			return cliError{code: classifyErrorCode(firstErr), exitCode: exitFail, msg: cleanErrs[0].Source + ": " + cleanErrs[0].Message}
		}
		payload := struct {
			OK        bool        `json:"ok"`
			Command   string      `json:"command"`
			Scope     string      `json:"scope"`
			SourceDir string      `json:"source_dir"`
			DryRun    bool        `json:"dry_run"`
			Removed   []string    `json:"removed"`
			Errors    []jsonIssue `json:"errors"`
		}{
			OK:        !failed,
			Command:   "clean",
			Scope:     string(ctx.scope),
			SourceDir: ctx.effectiveSourceDir,
			DryRun:    dryRun,
			Removed:   nonNilSlice(processed),
			Errors:    nonNilSlice(cleanErrs),
		}
		return emitJSON(ctx.stdout, payload)
	}
	if ctx.quiet {
		return nil
	}
	if len(processed) == 0 && !failed {
		return writeOut(ctx.stdout, style("Nothing to clean.", "dim", ctx.stdout, ctx.color)+"\n")
	}
	verb, tone := "removed", "red"
	if dryRun {
		verb, tone = "would remove", "cyan"
	}
	for _, item := range processed {
		if err := writeOut(ctx.stdout, fmt.Sprintf("%s %s\n", style(verb, tone, ctx.stdout, ctx.color), ttyText(ctx.stdout, item, ctx.color))); err != nil {
			return err
		}
	}
	return nil
}

func firstCleanBlocker(plan supagents.CleanPlan) (code, displayMsg string) {
	if len(plan.FatalErrors) > 0 {
		pe := plan.FatalErrors[0]
		code := classifyErrorCode(pe.Err)
		if code == "runtime_error" {
			code = "conflict"
		}
		return code, pe.Error()
	}
	for _, src := range plan.Sources {
		if len(src.Errors) > 0 {
			return "conflict", src.Path + ": " + src.Errors[0]
		}
		if len(src.Warnings) > 0 {
			return "conflict", src.Path + ": " + src.Warnings[0]
		}
	}
	return "conflict", "cannot clean while sources have errors or warnings"
}

func reportCleanBlockers(ctx *runContext, plan supagents.CleanPlan) error {
	if ctx.asJSON {
		code, msg := firstCleanBlocker(plan)
		return cliError{
			code:     code,
			exitCode: exitFail,
			msg:      msg,
			hint:     "Run 'supagents check --strict' to inspect and resolve issues.",
		}
	}
	printSourceIssues(ctx.stderr, plan.Sources, ctx.color)
	for _, pe := range plan.FatalErrors {
		printPathError(ctx.stderr, pe, ctx.color)
	}
	writeErr(ctx.stderr, style("ERROR", "red", ctx.stderr, ctx.color)+": cannot clean while sources have errors or warnings. Run 'supagents check --strict' to inspect and resolve issues.")
	return cli.Exit("", exitFail)
}

func runClean(goCtx context.Context, ctx *runContext, dryRun, yes, noInput bool) error {
	plan, err := supagents.PlanClean(goCtx, supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	})
	if err != nil {
		return preReportError(ctx, err)
	}
	if plan.HasBlockers() {
		return reportCleanBlockers(ctx, plan)
	}
	if len(plan.Orphans) > 0 && !dryRun && ctx.scope == supagents.ScopeGlobal && !ctx.explicitScope && !yes {
		ok, err := confirmAutoGlobalClean(goCtx, ctx, plan.Orphans, noInput)
		if err != nil {
			return err
		}
		if !ok {
			return cli.Exit("", exitFail)
		}
	}
	processed := make([]string, 0, len(plan.Orphans))
	var cleanErrs []jsonIssue
	var firstErr error
	for _, p := range plan.Orphans {
		if err := goCtx.Err(); err != nil {
			return err
		}
		if !dryRun {
			if err := plan.Unlink(goCtx, p); err != nil {
				if !ctx.asJSON {
					writeErr(ctx.stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", ctx.stderr, ctx.color), ttyText(ctx.stderr, p, ctx.color), ttyText(ctx.stderr, err.Error(), ctx.color)))
				}
				firstErr = err
				cleanErrs = append(cleanErrs, jsonIssue{Source: p, Message: err.Error()})
				break
			}
		}
		processed = append(processed, p)
	}
	if err := emitCleanOutput(ctx, processed, cleanErrs, firstErr, dryRun); err != nil {
		return err
	}
	if len(cleanErrs) > 0 {
		return cli.Exit("", exitFail)
	}
	return nil
}

func cleanCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	flags := append(sharedFlags(), customOutputFlag(),
		&cli.BoolFlag{Name: "dry-run", Aliases: []string{"n"}, Usage: "Preview actions without removing files."},
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "Skip interactive confirmation when removing auto-detected global orphans."},
		&cli.BoolFlag{Name: "no-input", Usage: "Never prompt for confirmation on stdin."},
	)
	return &cli.Command{
		Name:         "clean",
		Usage:        "Remove orphaned outputs (marker-bearing files no longer produced).",
		Description:  "Mutating unless --dry-run. Env: SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, SUPAGENTS_SOURCE_DIR.\n--json emits {ok, command, scope, source_dir, dry_run, removed, errors}. Blockers and refusals emit a JSON error envelope on stderr.\n\nExamples:\n  supagents clean --scope project --dry-run\n  supagents clean --scope project --json\n  supagents clean --scope global --yes",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := rejectExtraArgs(c); err != nil {
				return err
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			return runClean(goCtx, ctx, c.Bool("dry-run"), c.Bool("yes"), c.Bool("no-input"))
		},
	}
}

func initCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	flags := append(sharedFlags(),
		&cli.BoolFlag{Name: "force", Aliases: []string{"f"}, Usage: "Overwrite the file if it already exists."},
		&cli.BoolFlag{Name: "dry-run", Aliases: []string{"n"}, Usage: "Preview actions without writing files."},
	)
	return &cli.Command{
		Name:         "init",
		Usage:        "Scaffold a new source file with target boilerplate.",
		ArgsUsage:    "NAME",
		Description:  "Mutating unless --dry-run. Env: SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, SUPAGENTS_SOURCE_DIR.\n--json emits {ok, command, scope, source_dir, dry_run, path, targets}. Failures emit a JSON error envelope on stderr.\n\nExamples:\n  supagents init reviewer --scope project --target claude --target codex\n  supagents init reviewer --scope project --dry-run --json\n  supagents init reviewer --scope global --force",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := goCtx.Err(); err != nil {
				return err
			}
			if c.Args().Len() != 1 {
				return cli.Exit(errors.New("init requires exactly one NAME argument"), exitUsage)
			}
			stem, err := supagents.ValidateSourceName(c.Args().First())
			if err != nil {
				return cli.Exit(err, exitUsage)
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			dryRun := c.Bool("dry-run")
			res, err := supagents.InitSource(goCtx, stem, supagents.InitOptions{
				Scope:     ctx.scope,
				Config:    ctx.config,
				CWD:       ctx.cwd,
				Targets:   ctx.targets,
				SourceDir: ctx.sourceDir,
				Force:     c.Bool("force"),
				DryRun:    dryRun,
			})
			if err != nil {
				return cliError{code: classifyErrorCode(err), exitCode: exitFail, msg: err.Error()}
			}
			if ctx.asJSON {
				payload := struct {
					OK        bool     `json:"ok"`
					Command   string   `json:"command"`
					Scope     string   `json:"scope"`
					SourceDir string   `json:"source_dir"`
					DryRun    bool     `json:"dry_run"`
					Path      string   `json:"path"`
					Targets   []string `json:"targets"`
				}{
					OK:        true,
					Command:   "init",
					Scope:     string(ctx.scope),
					SourceDir: ctx.effectiveSourceDir,
					DryRun:    dryRun,
					Path:      res.Path,
					Targets:   nonNilSlice(res.Targets),
				}
				return emitJSON(ctx.stdout, payload)
			}
			if !ctx.quiet {
				verb, tone := "created", "green"
				if dryRun {
					verb, tone = "would create", "cyan"
				}
				return writeOut(ctx.stdout, fmt.Sprintf("%s %s\n", style(verb, tone, ctx.stdout, ctx.color), ttyText(ctx.stdout, res.Path, ctx.color)))
			}
			return nil
		},
	}
}

func emitListOutput(ctx *runContext, res supagents.ListResult, failed bool) error {
	if ctx.asJSON {
		return emitJSON(ctx.stdout, listJSONPayload(res, failed, ctx.scope, ctx.effectiveSourceDir))
	}
	if ctx.quiet {
		return nil
	}
	if len(res.Plans) == 0 {
		if !failed {
			return writeOut(ctx.stdout, style("No sources found.", "dim", ctx.stdout, ctx.color)+"\n")
		}
		return nil
	}
	rows := make([][]string, 0, len(res.Plans))
	for _, p := range res.Plans {
		rows = append(rows, []string{p.Source.Name, p.TargetName, p.OutputPath})
	}
	toneFn := func(_, col int, _ string) string {
		if col == 0 {
			return "bold"
		}
		if col == 1 {
			return "cyan"
		}
		return ""
	}
	return writeTable(ctx.stdout, []string{"SOURCE", "TARGET", "OUTPUT"}, rows, toneFn, ctx.color)
}

func runList(goCtx context.Context, ctx *runContext) error {
	res, err := supagents.List(goCtx, supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	})
	if err != nil {
		return preReportError(ctx, err)
	}
	reportFatalAndSourceIssues(ctx, res.Sources, res.FatalErrors)
	failed := !res.OK(false)
	if err := emitListOutput(ctx, res, failed); err != nil {
		return err
	}
	if failed {
		return cli.Exit("", exitFail)
	}
	return nil
}

func listCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	return &cli.Command{
		Name:         "list",
		Usage:        "List defined sources and the outputs each would produce (read-only).",
		Description:  "Read-only. Env: SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, SUPAGENTS_SOURCE_DIR.\n--json emits {ok, command, scope, source_dir, mappings, warnings, errors}. Pre-report failures emit a JSON error envelope on stderr.\n\nExamples:\n  supagents list --scope project\n  supagents list --scope project --json\n  supagents list --scope global --target claude",
		Flags:        append(sharedFlags(), customOutputFlag()),
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := rejectExtraArgs(c); err != nil {
				return err
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			return runList(goCtx, ctx)
		},
	}
}
