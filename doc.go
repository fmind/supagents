// Package supagents compiles shared Markdown subagent sources and _*.md partials
// into native configurations across supported coding harnesses.
//
// Use [Compile] for pure in-memory compilation over any [io/fs.FS], or configure
// a [Workspace] for confined filesystem operations via [Workspace.Build],
// [Workspace.Check], [Workspace.List], [Workspace.PlanClean], and [Workspace.Init].
// All filesystem entry points accept a [context.Context] first and return concrete
// results embedding [Report] with [Report.OK] and [Report.Diff].
package supagents
