// Package supagents compiles shared Markdown subagent sources and _*.md partials
// into native configurations across supported coding harnesses.
//
// Use [Compile] for pure in-memory compilation over any [io/fs.FS], or configure
// a [Workspace] for confined filesystem operations via [Workspace.Build],
// [Workspace.Check], [Workspace.List], [Workspace.PlanClean], and [Workspace.Init].
// Workspace methods accept a [context.Context] first; compilation and check
// results embed [Report], and [BuildResult], [CheckResult], and [CleanPlan]
// expose root-pinned [BuildResult.Diff], [CheckResult.Diff], and [CleanPlan.Diff].
package supagents
