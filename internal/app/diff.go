package app

import (
	"fmt"
	"strings"
)

// diffContext is how many unchanged lines a hunk of a diff shows around a change, as diff -u does.
const diffContext = 3

// diffCellLimit bounds the table of the line diff: past it, the changed middle of a file is shown
// as removed and added whole, which is still a correct diff.
const diffCellLimit = 4_000_000

// diffOp is one line of an edit script: kept, removed or added.
type diffOp struct {
	recipe byte // ' ', '-' or '+'
	line   string
}

// unifiedDiff gives the unified diff that turns before into after, with the paths of its header;
// before of a created file is empty and its path /dev/null.
func unifiedDiff(beforePath, afterPath string, before, after []byte) string {
	ops := diffLines(splitLines(string(before)), splitLines(string(after)))
	var result strings.Builder
	fmt.Fprintf(&result, "--- %s\n+++ %s\n", beforePath, afterPath)

	beforeLine, afterLine := 1, 1 // line numbers at ops[index]
	for index := 0; index < len(ops); {
		if ops[index].recipe == ' ' {
			beforeLine, afterLine, index = beforeLine+1, afterLine+1, index+1
			continue
		}
		// A hunk: context before the change, then changes and the context between them while two
		// changes are close enough, then context after.
		start := max(0, index-diffContext)
		beforeLine, afterLine = beforeLine-(index-start), afterLine-(index-start)
		end := index
		for end < len(ops) {
			if ops[end].recipe != ' ' {
				end++
				continue
			}
			run := end
			for run < len(ops) && ops[run].recipe == ' ' {
				run++
			}
			if run == len(ops) || run-end > 2*diffContext {
				end = min(end+diffContext, len(ops))
				break
			}
			end = run
		}

		beforeCount, afterCount := 0, 0
		for _, op := range ops[start:end] {
			if op.recipe != '+' {
				beforeCount++
			}
			if op.recipe != '-' {
				afterCount++
			}
		}
		fmt.Fprintf(&result, "@@ -%s +%s @@\n", hunkRange(beforeLine, beforeCount), hunkRange(afterLine, afterCount))
		for _, op := range ops[start:end] {
			result.WriteByte(op.recipe)
			result.WriteString(strings.TrimSuffix(op.line, "\n"))
			result.WriteByte('\n')
			if !strings.HasSuffix(op.line, "\n") {
				result.WriteString("\\ No newline at end of file\n")
			}
		}
		beforeLine += beforeCount
		afterLine += afterCount
		index = end
	}
	return result.String()
}

// hunkRange gives the start and count of a hunk header: an empty range starts at the line before.
func hunkRange(start, count int) string {
	if count == 0 {
		start--
	}
	if count == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}

// splitLines gives the lines of text, each with its line end; the last may have none.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// diffLines gives an edit script from before to after: the common start and end are kept, and
// the middle is the longest common subsequence of its lines.
func diffLines(before, after []string) []diffOp {
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix &&
		before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}

	ops := make([]diffOp, 0, len(before)+len(after))
	for _, line := range before[:prefix] {
		ops = append(ops, diffOp{' ', line})
	}
	ops = append(ops, diffMiddle(before[prefix:len(before)-suffix], after[prefix:len(after)-suffix])...)
	for _, line := range before[len(before)-suffix:] {
		ops = append(ops, diffOp{' ', line})
	}
	return ops
}

// diffMiddle gives the edit script of two runs of lines by their longest common subsequence.
func diffMiddle(before, after []string) []diffOp {
	var ops []diffOp
	if len(before)*len(after) > diffCellLimit {
		for _, line := range before {
			ops = append(ops, diffOp{'-', line})
		}
		for _, line := range after {
			ops = append(ops, diffOp{'+', line})
		}
		return ops
	}

	// common[i][j] is the length of the longest common subsequence of before[i:] and after[j:].
	width := len(after) + 1
	common := make([]int32, (len(before)+1)*width)
	for i := len(before) - 1; i >= 0; i-- {
		for j := len(after) - 1; j >= 0; j-- {
			if before[i] == after[j] {
				common[i*width+j] = common[(i+1)*width+j+1] + 1
			} else {
				common[i*width+j] = max(common[(i+1)*width+j], common[i*width+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(before) && j < len(after) {
		switch {
		case before[i] == after[j]:
			ops = append(ops, diffOp{' ', before[i]})
			i, j = i+1, j+1
		case common[(i+1)*width+j] >= common[i*width+j+1]:
			ops = append(ops, diffOp{'-', before[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', after[j]})
			j++
		}
	}
	for ; i < len(before); i++ {
		ops = append(ops, diffOp{'-', before[i]})
	}
	for ; j < len(after); j++ {
		ops = append(ops, diffOp{'+', after[j]})
	}
	return ops
}
