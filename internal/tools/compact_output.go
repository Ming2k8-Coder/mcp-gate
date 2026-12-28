package tools

import (
	"fmt"
	"regexp"
	"strings"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07`)

// compactCommandOutput applies RTK-style token reduction to noisy CLI output:
// strips ANSI escape codes, collapses progress carriage-returns, deduplicates
// consecutive identical lines, limits blank runs, and applies head-tail folding.
func compactCommandOutput(raw string, maxLines int) string {
	if raw == "" {
		return ""
	}
	cleaned := ansiEscapeRe.ReplaceAllString(raw, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")

	rawLines := strings.Split(cleaned, "\n")
	lines := make([]string, 0, len(rawLines))
	blankRun := 0
	for _, line := range rawLines {
		// For progress bars using bare '\r', keep only the final overwritten frame.
		if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
			line = line[idx+1:]
		}
		if strings.TrimSpace(line) == "" {
			blankRun++
			if blankRun > 1 {
				continue
			}
			lines = append(lines, "")
			continue
		}
		blankRun = 0
		lines = append(lines, line)
	}

	// Collapse consecutive identical non-empty lines into "<line> (xN)".
	dedup := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		cur := lines[i]
		if cur == "" {
			dedup = append(dedup, "")
			i++
			continue
		}
		j := i + 1
		for j < len(lines) && lines[j] == cur {
			j++
		}
		count := j - i
		if count >= 3 {
			dedup = append(dedup, fmt.Sprintf("%s (x%d)", cur, count))
		} else {
			for k := 0; k < count; k++ {
				dedup = append(dedup, cur)
			}
		}
		i = j
	}

	if maxLines > 0 && len(dedup) > maxLines {
		head := maxLines / 2
		tail := maxLines - head
		omitted := len(dedup) - maxLines
		folded := make([]string, 0, maxLines+1)
		folded = append(folded, dedup[:head]...)
		folded = append(folded, fmt.Sprintf("... [%d lines omitted] ...", omitted))
		folded = append(folded, dedup[len(dedup)-tail:]...)
		dedup = folded
	}

	return strings.Join(dedup, "\n")
}
