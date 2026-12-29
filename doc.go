// Package supagents compiles shared Markdown subagent sources and _*.md partials
// into native configurations across supported coding harnesses.
//
// Primary entry points are [LoadConfig], [DetectScope], [Build], [Check],
// [PlanClean], [CleanPlan.Unlink], [InitSource], and [List].
// All I/O entry points accept a [context.Context] first, honor optional
// [Options.CWD] and [Options.HomeDir] overrides, and return concrete results
// with [BuildResult.OK], [CheckResult.OK], [ListResult.OK], and [BuildResult.Diff].
package supagents
