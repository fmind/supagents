// Package supagents compiles shared Markdown subagent sources and _*.md partials
// into native configurations across supported coding harnesses.
//
// Primary entry points are [LoadConfig], [DetectScope], [Build], [Check],
// [PlanClean], [CleanPlan.Unlink], [InitSource], and [List].
// Build behavior is configured with [BuildOptions] (returning [BuildResult]),
// while read-only and cleanup planning share [Options].
package supagents
