package tools

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func normalizeCommitSummary(summary, commitType, scope string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(summary)), " ")
	if commitType != "" {
		prefixes := []string{commitType + ":"}
		if scope != "" {
			prefixes = append([]string{
				fmt.Sprintf("%s(%s):", commitType, scope),
				fmt.Sprintf("%s(%s)!:", commitType, scope),
			}, prefixes...)
		}
		prefixes = append(prefixes, commitType+"!:")
		lower := strings.ToLower(s)
		for _, p := range prefixes {
			if strings.HasPrefix(lower, strings.ToLower(p)) {
				s = strings.TrimSpace(s[len(p):])
				break
			}
		}
	}
	s = strings.TrimRight(s, ".")
	return strings.TrimSpace(s)
}

func normalizeCommitDetails(items []string) []string {
	var out []string
	for _, item := range items {
		s := strings.TrimSpace(item)
		s = strings.TrimPrefix(s, "- ")
		s = strings.TrimPrefix(s, "* ")
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func validateCommitSummary(summary string) (errs []string, warnings []string) {
	if summary == "" {
		errs = append(errs, "summary must not be empty")
		return errs, warnings
	}
	if len([]rune(summary)) > commitSummaryMaxChars {
		errs = append(errs, fmt.Sprintf("summary exceeds %d characters (%d)", commitSummaryMaxChars, len([]rune(summary))))
	}
	lower := strings.ToLower(summary)
	for _, w := range commitFillerWds {
		if strings.Contains(lower, w) {
			warnings = append(warnings, fmt.Sprintf("avoid filler word %q in summary", w))
		}
	}
	for _, p := range commitMetaPh {
		if strings.Contains(lower, p) {
			warnings = append(warnings, fmt.Sprintf("avoid meta phrase %q in summary", p))
		}
	}
	return errs, warnings
}

func validateCommitTypeConsistency(commitType string, files []string, summary string, details []string) (errs []string, warnings []string) {
	var hasDocs, hasTests, hasCI, hasBuild, hasPerfFile bool
	for _, f := range files {
		lf := strings.ToLower(filepath.ToSlash(f))
		base := filepath.Base(lf)
		if strings.HasSuffix(lf, ".md") || strings.HasSuffix(lf, ".mdx") || strings.HasSuffix(lf, ".rst") || strings.HasSuffix(lf, ".adoc") {
			hasDocs = true
		}
		if strings.Contains(lf, "/test/") || strings.Contains(lf, "/tests/") || strings.Contains(lf, "/__tests__/") ||
			strings.HasPrefix(lf, "test/") || strings.HasPrefix(lf, "tests/") ||
			strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
			hasTests = true
		}
		if strings.HasPrefix(lf, ".github/workflows/") || strings.HasPrefix(lf, ".gitlab-ci") {
			hasCI = true
		}
		if base == "makefile" || base == "go.mod" || base == "go.sum" || base == "package.json" || base == "cargo.toml" || base == "dockerfile" {
			hasBuild = true
		}
		if strings.Contains(lf, "bench") || strings.Contains(lf, "perf") {
			hasPerfFile = true
		}
	}

	switch commitType {
	case "docs":
		if !hasDocs {
			errs = append(errs, "docs commit should include documentation file changes")
		}
	case "test":
		if !hasTests {
			errs = append(errs, "test commit should include test file changes")
		}
	case "ci":
		if !hasCI {
			errs = append(errs, "ci commit should include CI configuration changes")
		}
	case "build":
		if !hasBuild {
			errs = append(errs, "build commit should include build-related files")
		}
	case "perf":
		joined := strings.ToLower(summary + " " + strings.Join(details, " "))
		hasPerfKW := false
		for _, kw := range []string{"perf", "optimiz", "latency", "throughput", "benchmark", "faster", "memory", "alloc"} {
			if strings.Contains(joined, kw) {
				hasPerfKW = true
				break
			}
		}
		if !hasPerfFile && !hasPerfKW {
			warnings = append(warnings, "perf commit lacks benchmark files or performance keywords")
		}
	}
	return errs, warnings
}

func formatConventionalCommit(commitType, scope string, breaking bool, summary string, details, footers []string) string {
	var b strings.Builder
	b.WriteString(commitType)
	if scope != "" {
		b.WriteByte('(')
		b.WriteString(scope)
		b.WriteByte(')')
	}
	if breaking {
		b.WriteByte('!')
	}
	b.WriteString(": ")
	b.WriteString(summary)

	if len(details) > 0 {
		b.WriteString("\n\n")
		for i, d := range details {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("- ")
			b.WriteString(d)
		}
	}
	if len(footers) > 0 {
		b.WriteString("\n\n")
		b.WriteString(strings.Join(footers, "\n"))
	}
	return b.String()
}

type splitCommitItem struct {
	Type         string         `json:"type"`
	Scope        string         `json:"scope"`
	Breaking     bool           `json:"breaking"`
	Summary      string         `json:"summary"`
	Details      []string       `json:"details"`
	Footers      []string       `json:"footers"`
	Files        []string       `json:"files"`
	Hunks        []hunkSelector `json:"hunks"`
	Dependencies []int          `json:"dependencies"`
}

type preparedSplitCommit struct {
	OrigIndex    int
	Type         string
	Scope        string
	Summary      string
	Message      string
	Files        []string
	Hunks        []hunkSelector
	TargetFiles  []string
	Dependencies []int
}

func topoSortCommits(commits []preparedSplitCommit) ([]int, []string) {
	n := len(commits)
	var errs []string
	inDegree := make([]int, n)
	adj := make([][]int, n)

	for i, c := range commits {
		seenDep := make(map[int]bool)
		for _, dep := range c.Dependencies {
			if dep == i {
				errs = append(errs, fmt.Sprintf("commit[%d]: cannot depend on itself", i))
				continue
			}
			if dep < 0 || dep >= n {
				errs = append(errs, fmt.Sprintf("commit[%d]: dependency index %d out of range (0..%d)", i, dep, n-1))
				continue
			}
			if seenDep[dep] {
				continue
			}
			seenDep[dep] = true
			adj[dep] = append(adj[dep], i)
			inDegree[i]++
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}

	var ready []int
	for i := 0; i < n; i++ {
		if inDegree[i] == 0 {
			ready = append(ready, i)
		}
	}

	order := make([]int, 0, n)
	for len(ready) > 0 {
		slices.Sort(ready)
		cur := ready[0]
		ready = ready[1:]
		order = append(order, cur)
		for _, next := range adj[cur] {
			inDegree[next]--
			if inDegree[next] == 0 {
				ready = append(ready, next)
			}
		}
	}
	if len(order) != n {
		return nil, []string{"circular dependency detected among commits"}
	}
	return order, nil
}

func shiftHunkContent(h parsedHunk, shift int) string {
	if shift == 0 {
		return h.Content
	}
	nl := strings.IndexByte(h.Content, '\n')
	if nl < 0 {
		return h.Content
	}
	header := h.Content[:nl]
	rest := h.Content[nl:]
	suffix := ""
	if idx := strings.Index(header[3:], " @@"); idx >= 0 {
		suffix = header[3+idx+3:]
	}
	newOldStart := h.OldStart + shift
	newNewStart := h.NewStart + shift
	newHeader := fmt.Sprintf("@@ -%d,%d +%d,%d @@%s", newOldStart, h.OldLines, newNewStart, h.NewLines, suffix)
	return newHeader + rest
}
