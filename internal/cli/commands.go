package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	supagents "github.com/fmind/supagents/v3"
	"github.com/fmind/supagents/v3/internal/frontmatter"
	"github.com/fmind/supagents/v3/internal/render"
)

func rejectExtraArgs(c *cli.Command) error {
	if c.Args().Len() > 0 {
		return cli.Exit(fmt.Errorf("unexpected argument(s): %s", strings.Join(c.Args().Slice(), " ")), exitUsage)
	}
	return nil
}

func collectDiffs(ctx *runContext, summary *supagents.BuildSummary) (map[string]string, []string) {
	diffsMap := make(map[string]string)
	var ordered []string
	writtenSet := make(map[string]bool, len(summary.Written))
	for _, p := range summary.Written {
		writtenSet[p] = true
	}
	record := func(path, content string) {
		d, err := render.OutputDiff(path, content)
		if err != nil {
			summary.FatalErrors = append(summary.FatalErrors, supagents.PathError{Path: path, Message: err.Error()})
			writeErr(ctx.stderr, fmt.Sprintf("%s Could not preview %s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, path), ttyText(ctx.stderr, err.Error())))
			return
		}
		diffsMap[path] = d
		ordered = append(ordered, d)
	}
	for _, plan := range summary.Plans {
		if writtenSet[plan.OutputPath] {
			record(plan.OutputPath, plan.Rendered)
		}
	}
	for _, orphan := range summary.Orphans {
		record(orphan, "")
	}
	return diffsMap, ordered
}

func runBuildOrCheck(goCtx context.Context, ctx *runContext, dryRun, isCheck, wantDiff, strict, verbose bool) error {
	if err := goCtx.Err(); err != nil {
		return err
	}
	noWrite := dryRun || isCheck || wantDiff
	opts := supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
		DryRun:            noWrite,
		Strict:            strict,
	}
	var summary supagents.BuildSummary
	if isCheck {
		summary = supagents.Check(opts)
	} else {
		summary = supagents.Build(opts)
	}

	printSourceIssues(ctx.stderr, summary.Sources, ctx.noColor)
	for _, pe := range summary.FatalErrors {
		writeErr(ctx.stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, pe.Path), ttyText(ctx.stderr, pe.Message)))
	}
	if len(summary.FatalErrors) > 0 && (noWrite || len(summary.Written) == 0) {
		return cli.Exit("", exitFail)
	}

	var diffsMap map[string]string
	var orderedDiffs []string
	if wantDiff && len(summary.FatalErrors) == 0 && summary.ErrorCount() == 0 {
		diffsMap, orderedDiffs = collectDiffs(ctx, &summary)
	}
	if summary.OrphanScanSkipped {
		writeErr(ctx.stderr, "Orphan scan skipped: resolve source errors or warnings to determine ownership.")
	}

	failed := len(summary.FatalErrors) > 0 ||
		summary.ErrorCount() > 0 ||
		(strict && summary.WarningCount() > 0) ||
		(isCheck && (len(summary.Written) > 0 || len(summary.Orphans) > 0))

	if ctx.asJSON {
		if len(summary.FatalErrors) > 0 {
			return cli.Exit("", exitFail)
		}
		payload := buildJSONPayload(summary, failed, isCheck, ctx.scope, ctx.effectiveSourceDir, noWrite, wantDiff, diffsMap)
		if err := emitJSON(ctx.stdout, payload); err != nil {
			return err
		}
	} else if !ctx.quiet {
		if err := renderBuildSummary(ctx.stdout, summary, orderedDiffs, noWrite, verbose, ctx.noColor); err != nil {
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
		&cli.BoolFlag{Name: "check", Usage: "Check missing, modified, and obsolete outputs without writing. Useful in CI."},
		&cli.BoolFlag{Name: "diff", Usage: "Show unified content diffs without writing."},
		&cli.BoolFlag{Name: "strict", Usage: "Fail on source warnings; build writes nothing on warnings."},
		&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Also print unchanged files."},
	)
	return &cli.Command{
		Name:         "build",
		Usage:        "Compile sources to target outputs.",
		Description:  "Compile sources to target outputs (mutating unless --dry-run, --check, or --diff).",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := rejectExtraArgs(c); err != nil {
				return err
			}
			if c.Bool("dry-run") && c.Bool("check") {
				return cli.Exit(errors.New("--dry-run and --check are mutually exclusive"), exitUsage)
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			return runBuildOrCheck(goCtx, ctx, c.Bool("dry-run"), c.Bool("check"), c.Bool("diff"), c.Bool("strict"), c.Bool("verbose"))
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
		Description:  "Check missing, modified, and obsolete outputs without writing (read-only).",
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
			return runBuildOrCheck(goCtx, ctx, false, true, c.Bool("diff"), c.Bool("strict"), c.Bool("verbose"))
		},
	}
}

func confirmAutoGlobalClean(goCtx context.Context, ctx *runContext, orphans []string, noInput bool) (bool, error) {
	if noInput || !isFileTTY(ctx.stdin) {
		writeErr(ctx.stderr, fmt.Sprintf(
			"%s: refusing to remove %d global orphan(s) under auto-detected global scope without --global or --yes. Preview with 'supagents clean --global --dry-run'.",
			style("ERROR", "red", ctx.stderr, ctx.noColor),
			len(orphans),
		))
		return false, nil
	}
	for _, p := range orphans {
		writeErr(ctx.stderr, "  "+ttyText(ctx.stderr, p))
	}
	_, _ = fmt.Fprintf(ctx.stderr, "Remove %d global orphan(s) under auto-detected global scope? [y/N]: ", len(orphans))
	answerCh := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(ctx.stdin)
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

func emitCleanOutput(ctx *runContext, processed []string, dryRun, failed bool) error {
	if ctx.asJSON {
		if failed {
			return nil
		}
		payload := struct {
			OK        bool     `json:"ok"`
			Command   string   `json:"command"`
			Scope     string   `json:"scope"`
			SourceDir string   `json:"source_dir"`
			DryRun    bool     `json:"dry_run"`
			Removed   []string `json:"removed"`
		}{
			OK:        true,
			Command:   "clean",
			Scope:     string(ctx.scope),
			SourceDir: ctx.effectiveSourceDir,
			DryRun:    dryRun,
			Removed:   processed,
		}
		return emitJSON(ctx.stdout, payload)
	}
	if ctx.quiet {
		return nil
	}
	if len(processed) == 0 && !failed {
		return writeOut(ctx.stdout, style("Nothing to clean.", "dim", ctx.stdout, ctx.noColor)+"\n")
	}
	verb, tone := "removed", "red"
	if dryRun {
		verb, tone = "would remove", "cyan"
	}
	for _, item := range processed {
		if err := writeOut(ctx.stdout, fmt.Sprintf("%s %s\n", style(verb, tone, ctx.stdout, ctx.noColor), ttyText(ctx.stdout, item))); err != nil {
			return err
		}
	}
	return nil
}

func runClean(goCtx context.Context, ctx *runContext, dryRun, yes, noInput bool) error {
	if err := goCtx.Err(); err != nil {
		return err
	}
	plan := supagents.PlanClean(supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	})
	if plan.HasBlockers() {
		printSourceIssues(ctx.stderr, plan.Sources, ctx.noColor)
		for _, pe := range plan.FatalErrors {
			writeErr(ctx.stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, pe.Path), ttyText(ctx.stderr, pe.Message)))
		}
		writeErr(ctx.stderr, style("ERROR", "red", ctx.stderr, ctx.noColor)+": cannot clean while sources have errors or warnings. Run 'supagents check --strict' to inspect and resolve issues.")
		return cli.Exit("", exitFail)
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
	failed := false
	for _, p := range plan.Orphans {
		if err := goCtx.Err(); err != nil {
			return err
		}
		if !dryRun {
			if err := supagents.UnlinkOrphan(p); err != nil {
				writeErr(ctx.stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, p), ttyText(ctx.stderr, err.Error())))
				failed = true
				break
			}
		}
		processed = append(processed, p)
	}
	if err := emitCleanOutput(ctx, processed, dryRun, failed); err != nil {
		return err
	}
	if failed {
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
		Description:  "Remove orphaned outputs (mutating unless --dry-run).",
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
		Description:  "Scaffold a new source file with target boilerplate (mutating unless --dry-run).",
		Flags:        flags,
		OnUsageError: onUsage,
		Action: func(goCtx context.Context, c *cli.Command) error {
			if err := goCtx.Err(); err != nil {
				return err
			}
			if c.Args().Len() != 1 {
				return cli.Exit(errors.New("init requires exactly one NAME argument"), exitUsage)
			}
			name := c.Args().First()
			stem := strings.TrimSuffix(name, ".md")
			if !frontmatter.SourceFilenameRe.MatchString(stem + ".md") {
				return cli.Exit(fmt.Errorf("name %q must match ^[a-z0-9][a-z0-9_-]*$ (lowercase letters, digits, '-_')", name), exitUsage)
			}
			ctx, err := prepare(c, stdin, stdout, stderr)
			if err != nil {
				return err
			}
			dryRun := c.Bool("dry-run")
			res := supagents.InitSource(supagents.InitOptions{
				Stem:      stem,
				Scope:     ctx.scope,
				Config:    ctx.config,
				CWD:       ctx.cwd,
				Targets:   ctx.targets,
				SourceDir: ctx.sourceDir,
				Force:     c.Bool("force"),
				DryRun:    dryRun,
			})
			if res.Err != nil {
				writeErr(ctx.stderr, fmt.Sprintf("%s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, res.Err.Error())))
				return cli.Exit("", exitFail)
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
				return writeOut(ctx.stdout, fmt.Sprintf("%s %s\n", style(verb, tone, ctx.stdout, ctx.noColor), ttyText(ctx.stdout, res.Path)))
			}
			return nil
		},
	}
}

func emitListOutput(ctx *runContext, plans []supagents.Plan, hasErrors bool) error {
	if ctx.asJSON {
		if hasErrors {
			return cli.Exit("", exitFail)
		}
		items := make([]jsonMapping, 0, len(plans))
		for _, p := range plans {
			items = append(items, jsonMapping{Source: p.Source.Name, Target: p.TargetName, Output: p.OutputPath})
		}
		payload := struct {
			OK        bool          `json:"ok"`
			Command   string        `json:"command"`
			Scope     string        `json:"scope"`
			SourceDir string        `json:"source_dir"`
			Items     []jsonMapping `json:"items"`
		}{
			OK:        true,
			Command:   "list",
			Scope:     string(ctx.scope),
			SourceDir: ctx.effectiveSourceDir,
			Items:     items,
		}
		return emitJSON(ctx.stdout, payload)
	}
	if ctx.quiet {
		return nil
	}
	if len(plans) == 0 {
		if !hasErrors {
			return writeOut(ctx.stdout, style("No sources found.", "dim", ctx.stdout, ctx.noColor)+"\n")
		}
		return nil
	}
	rows := make([][]string, 0, len(plans))
	for _, p := range plans {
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
	return writeTable(ctx.stdout, []string{"SOURCE", "TARGET", "OUTPUT"}, rows, toneFn, ctx.noColor)
}

func runList(goCtx context.Context, ctx *runContext) error {
	if err := goCtx.Err(); err != nil {
		return err
	}
	res := supagents.List(supagents.Options{
		Scope:             ctx.scope,
		Config:            ctx.config,
		CWD:               ctx.cwd,
		Targets:           ctx.targets,
		SourceDir:         ctx.sourceDir,
		AllowCustomOutput: ctx.allowCustomOutput,
	})
	for _, pe := range res.FatalErrors {
		writeErr(ctx.stderr, fmt.Sprintf("%s %s: %s", style("ERROR", "red", ctx.stderr, ctx.noColor), ttyText(ctx.stderr, pe.Path), ttyText(ctx.stderr, pe.Message)))
	}
	if len(res.FatalErrors) > 0 {
		return cli.Exit("", exitFail)
	}
	printSourceIssues(ctx.stderr, res.Sources, ctx.noColor)
	hasErrors := false
	for _, src := range res.Sources {
		if len(src.Errors) > 0 {
			hasErrors = true
			break
		}
	}
	if err := emitListOutput(ctx, res.Plans, hasErrors); err != nil {
		return err
	}
	if hasErrors {
		return cli.Exit("", exitFail)
	}
	return nil
}

func listCommand(stdin io.Reader, stdout, stderr io.Writer, onUsage cli.OnUsageErrorFunc) *cli.Command {
	return &cli.Command{
		Name:         "list",
		Usage:        "List defined sources and the outputs each would produce (read-only).",
		Description:  "List defined sources and the outputs each would produce (read-only).",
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
