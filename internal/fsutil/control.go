package fsutil

import (
	"fmt"
	"strings"
)

// IsControlRune reports whether r is a C0/C1 control, DEL, Unicode line separator,
// or Unicode bidirectional spoofing rune.
func IsControlRune(r rune) bool {
	if r < 0x20 || (r >= 0x7F && r <= 0x9F) || r == '\u2028' || r == '\u2029' {
		return true
	}
	return r == '\u061c' || r == '\u200e' || r == '\u200f' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// HasControlChars reports whether s contains disallowed control, line-separator, or bidi runes.
func HasControlChars(s string) bool {
	for _, r := range s {
		if IsControlRune(r) {
			return true
		}
	}
	return false
}

// EscapeControlRunes escapes ESC as \x1b and other control, line-separator, or bidi
// runes as \uXXXX unless permitted by allow. When maxRunes > 0, at most maxRunes input
// runes are emitted.
func EscapeControlRunes(s string, allow func(rune) bool, maxRunes int) string {
	var b strings.Builder
	b.Grow(len(s))
	count := 0
	for _, r := range s {
		if maxRunes > 0 && count >= maxRunes {
			break
		}
		switch {
		case allow != nil && allow(r):
			b.WriteRune(r)
		case r == 0x1b:
			b.WriteString(`\x1b`)
		case IsControlRune(r):
			_, _ = fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
		count++
	}
	return b.String()
}
