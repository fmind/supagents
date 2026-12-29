# Reproducible offline supagents CLI demo (recorded with vhs 2.0.1 and ffmpeg 7.1.6).
# Regenerate from docs/assets/ with supagents, vhs, and ffmpeg on PATH: vhs demo.tape
Require supagents
Require ffmpeg

Output demo.gif

Set Shell bash
Set FontFamily "GoogleSansCode Nerd Font Mono"
Set FontSize 18
Set LineHeight 1.25
Set Padding 28
Set BorderRadius 12
Set Margin 14
Set MarginFill "#F1F3F4"
Set Width 1040
Set Height 560
Set TypingSpeed 32ms
Set Framerate 15
Set CursorBlink false

Source theme.tape

# Use a fresh disposable project directory.
Hide
Type@0ms `DEMO="$(mktemp -d)" && cd "$DEMO" && printf '__REA''DY__\n'`
Enter
Wait+Screen@10s /__READY__/
Type@0ms "clear"
Enter
Sleep 600ms
Show

# Act 1: Scaffold a shared role targeting Claude Code and Codex.
Sleep 350ms
Type "supagents init reviewer --scope project --target claude --target codex"
Enter
Wait+Screen@10s /reviewer\.md/
Sleep 1.8s

# Act 2: Compile strictly and verify zero drift.
Type "supagents build --scope project --strict"
Enter
Wait+Screen@10s /2 written/
Sleep 1.8s

Type "supagents check --scope project --strict"
Enter
Wait+Screen@10s /2 unchanged/
Sleep 2.4s

# Act 3: Inspect generated Markdown output with ownership marker.
Hide
Type@0ms "clear"
Enter
Sleep 350ms
Show

Sleep 350ms
Type "cat .claude/agents/reviewer.md"
Enter
Wait+Screen@10s /persona/
Sleep 2.6s
