package render

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/fmind/supagents/v3/internal/fsutil"
)

const diffContextLines = 3

// OutputDiff previews an addition, modification, or removal for path without modifying disk.
func OutputDiff(path, content string) (string, error) {
	previous, err := fsutil.ReadRegularUTF8(path, false)
	exists := true
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			previous = ""
			exists = false
		} else {
			return "", err
		}
	}
	fromName := "/dev/null"
	if exists {
		fromName = path
	}
	toName := "/dev/null"
	if content != "" {
		toName = path
	}
	return UnifiedDiff(fromName, toName, previous, content), nil
}

type diffLine struct {
	text  string
	hasNL bool
}

type diffOp struct {
	kind byte // ' ', '-', '+'
	line diffLine
}

func splitDiffLines(s string) []diffLine {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	if strings.HasSuffix(s, "\n") {
		parts = parts[:len(parts)-1]
	}
	out := make([]diffLine, len(parts))
	for i, p := range parts {
		hasNL := i < len(parts)-1 || strings.HasSuffix(s, "\n")
		out[i] = diffLine{text: p, hasNL: hasNL}
	}
	return out
}

// UnifiedDiff formats a standard unified diff with 3 lines of context and
// "\ No newline at end of file" markers when applicable.
func UnifiedDiff(fromName, toName, fromText, toText string) string {
	if fromText == toText {
		return ""
	}
	a := splitDiffLines(fromText)
	b := splitDiffLines(toText)
	ops := computeEditScript(a, b)
	if len(ops) == 0 {
		return ""
	}
	hunks := buildHunks(ops, diffContextLines)
	if len(hunks) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("--- " + fromName + "\n")
	out.WriteString("+++ " + toName + "\n")
	for _, h := range hunks {
		out.WriteString("@@ -" + formatRange(h.aStart, h.aCount) + " +" + formatRange(h.bStart, h.bCount) + " @@\n")
		for _, op := range h.ops {
			out.WriteByte(op.kind)
			out.WriteString(op.line.text)
			out.WriteByte('\n')
			if !op.line.hasNL {
				out.WriteString(`\ No newline at end of file` + "\n")
			}
		}
	}
	return out.String()
}

type diffHunk struct {
	aStart int
	aCount int
	bStart int
	bCount int
	ops    []diffOp
}

func formatRange(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	if count == 0 {
		return strconv.Itoa(start) + ",0"
	}
	return strconv.Itoa(start) + "," + strconv.Itoa(count)
}

func buildHunks(ops []diffOp, context int) []diffHunk {
	var hunks []diffHunk
	i := 0
	for i < len(ops) {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start := max(0, i-context)
		end := i
		for end < len(ops) {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			// Extend through gaps small enough to merge adjacent hunks.
			next := end
			for next < len(ops) && ops[next].kind == ' ' {
				next++
			}
			if next < len(ops) && next-end <= context*2 {
				end = next
				continue
			}
			end = min(len(ops), end+context)
			break
		}
		aStart, bStart := countLinesBefore(ops[:start])
		var aCount, bCount int
		for _, op := range ops[start:end] {
			if op.kind == ' ' || op.kind == '-' {
				aCount++
			}
			if op.kind == ' ' || op.kind == '+' {
				bCount++
			}
		}
		if aCount > 0 {
			aStart++
		}
		if bCount > 0 {
			bStart++
		}
		hunks = append(hunks, diffHunk{
			aStart: aStart,
			aCount: aCount,
			bStart: bStart,
			bCount: bCount,
			ops:    ops[start:end],
		})
		i = end
	}
	return hunks
}

func countLinesBefore(ops []diffOp) (int, int) {
	var a, b int
	for _, op := range ops {
		if op.kind == ' ' || op.kind == '-' {
			a++
		}
		if op.kind == ' ' || op.kind == '+' {
			b++
		}
	}
	return a, b
}

// computeEditScript trims common prefix/suffix lines and uses LCS DP on the differing core,
// falling back to a single replace hunk on very large diffs to stay bounded.
func computeEditScript(a, b []diffLine) []diffOp {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	if prefix+suffix == len(a) && prefix+suffix == len(b) {
		return nil
	}
	aMid := a[prefix : len(a)-suffix]
	bMid := b[prefix : len(b)-suffix]

	ops := make([]diffOp, 0, len(a)+len(b))
	for _, l := range a[:prefix] {
		ops = append(ops, diffOp{kind: ' ', line: l})
	}
	if len(aMid)*len(bMid) > 250_000 {
		for _, l := range aMid {
			ops = append(ops, diffOp{kind: '-', line: l})
		}
		for _, l := range bMid {
			ops = append(ops, diffOp{kind: '+', line: l})
		}
	} else {
		ops = append(ops, lcsOps(aMid, bMid)...)
	}
	for _, l := range a[len(a)-suffix:] {
		ops = append(ops, diffOp{kind: ' ', line: l})
	}
	return ops
}

func lcsOps(a, b []diffLine) []diffOp {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{kind: ' ', line: a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{kind: '-', line: a[i]})
			i++
		default:
			ops = append(ops, diffOp{kind: '+', line: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{kind: '-', line: a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{kind: '+', line: b[j]})
	}
	return ops
}
