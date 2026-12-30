package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	commitSummaryMaxChars = 72
	commitMaxDetailItems  = 6
)

var validCommitTypes = map[string]bool{
	"feat":     true,
	"fix":      true,
	"refactor": true,
	"perf":     true,
	"docs":     true,
	"test":     true,
	"build":    true,
	"ci":       true,
	"chore":    true,
	"style":    true,
	"revert":   true,
	"deps":     true,
	"security": true,
	"config":   true,
	"ux":       true,
	"release":  true,
	"hotfix":   true,
	"infra":    true,
	"init":     true,
	"merge":    true,
	"hack":     true,
	"wip":      true,
}

var (
	commitScopeRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*$`)
	hunkHeaderRe    = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
	commitFillerWds = []string{"comprehensive", "various", "several", "improved", "enhanced", "better"}
	commitMetaPh    = []string{"this commit", "this change", "updated code", "modified files"}
)

type commitNumstat struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

type parsedHunk struct {
	Index    int    `json:"index"`
	Header   string `json:"header"`
	OldStart int    `json:"oldStart"`
	OldLines int    `json:"oldLines"`
	NewStart int    `json:"newStart"`
	NewLines int    `json:"newLines"`
	Content  string `json:"content"`
}

type parsedFileDiff struct {
	Path     string       `json:"path"`
	Header   string       `json:"-"`
	IsBinary bool         `json:"isBinary,omitempty"`
	Hunks    []parsedHunk `json:"hunks"`
}

type hunkSelector struct {
	Path    string `json:"path"`
	Indices []int  `json:"indices"`
}

func (r *Registry) commitTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "git_commit_context",
			Description: "Inspect branch, status, numstat, recent commits, and numbered diff hunks in one call.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"recentCount":  map[string]any{"type": "integer"},
					"includeHunks": map[string]any{"type": "boolean"},
					"stagedOnly":   map[string]any{"type": "boolean"},
					"maxDiffBytes": map[string]any{"type": "integer"},
				},
			},
			ReadOnly: true,
			Run:      r.handleGitCommitContext,
		},
		{
			Name:        "git_commit",
			Description: "Create one Conventional Commit or a dependency-ordered batch via commits[] (never pushes).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"type":     map[string]any{"type": "string"},
					"scope":    map[string]any{"type": "string"},
					"breaking": map[string]any{"type": "boolean"},
					"summary":  map[string]any{"type": "string"},
					"details":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"footers":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"files":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"hunks": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path":    map[string]any{"type": "string"},
								"indices": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
							},
							"required": []string{"path", "indices"},
						},
					},
					"stageAll": map[string]any{"type": "boolean"},
					"dryRun":   map[string]any{"type": "boolean"},
					"commits": map[string]any{
						"type":        "array",
						"description": "Multi-commit split plan; each item accepts type, scope, breaking, summary, details, footers, files, hunks, dependencies.",
						"items":       map[string]any{"type": "object"},
					},
				},
			},
			Write: true,
			Run:   r.handleGitCommit,
		},
	}
}

func (r *Registry) handleGitCommitContext(ctx context.Context, raw json.RawMessage) (string, error) {
	a, err := decodeArgs[struct {
		RecentCount  *int  `json:"recentCount"`
		IncludeHunks *bool `json:"includeHunks"`
		StagedOnly   bool  `json:"stagedOnly"`
		MaxDiffBytes int   `json:"maxDiffBytes"`
	}](raw)
	if err != nil {
		return "", err
	}
	recentCount := 10
	if a.RecentCount != nil {
		recentCount = *a.RecentCount
	}
	if recentCount < 0 {
		recentCount = 0
	} else if recentCount > 50 {
		recentCount = 50
	}
	includeHunks := true
	if a.IncludeHunks != nil {
		includeHunks = *a.IncludeHunks
	}
	maxDiffBytes := a.MaxDiffBytes
	if maxDiffBytes <= 0 {
		maxDiffBytes = 24000
	} else if maxDiffBytes > 64000 {
		maxDiffBytes = 64000
	}

	code, branch, err := r.runGit(ctx, []string{"rev-parse", "--abbrev-ref", "HEAD"}, 15*time.Second)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("not a git repository or git error: %s", branch)
	}

	_, statusOut, err := r.runGit(ctx, []string{"status", "--short"}, 15*time.Second)
	if err != nil {
		return "", err
	}
	_, stagedOut, _ := r.runGit(ctx, []string{"diff", "--cached", "--name-only"}, 15*time.Second)
	_, unstagedOut, _ := r.runGit(ctx, []string{"diff", "--name-only"}, 15*time.Second)
	_, untrackedOut, _ := r.runGit(ctx, []string{"ls-files", "--others", "--exclude-standard"}, 15*time.Second)

	numstatArgs := []string{"diff", "--numstat", "--no-ext-diff", "--no-textconv"}
	if a.StagedOnly {
		numstatArgs = append(numstatArgs, "--cached")
	}
	_, numstatOut, _ := r.runGit(ctx, numstatArgs, 15*time.Second)

	var recentCommits []string
	if recentCount > 0 {
		rc, logOut, _ := r.runGit(ctx, []string{"log", "--oneline", "-n", strconv.Itoa(recentCount)}, 15*time.Second)
		if rc == 0 && logOut != "" {
			recentCommits = splitNonEmptyLines(logOut)
		}
	}

	resp := map[string]any{
		"branch":         branch,
		"status":         splitNonEmptyLines(statusOut),
		"stagedFiles":    splitNonEmptyLines(stagedOut),
		"unstagedFiles":  splitNonEmptyLines(unstagedOut),
		"untrackedFiles": splitNonEmptyLines(untrackedOut),
		"numstat":        parseNumstat(numstatOut),
		"recentCommits":  recentCommits,
	}

	if includeHunks {
		diffArgs := []string{"diff", "--no-ext-diff", "--no-textconv"}
		if a.StagedOnly {
			diffArgs = append(diffArgs, "--cached")
		}
		_, rawDiff, err := r.runGit(ctx, diffArgs, 20*time.Second)
		if err != nil {
			return "", err
		}
		files := parseUnifiedDiff(rawDiff)
		truncated := applyHunkBudget(files, maxDiffBytes)
		resp["files"] = files
		if truncated {
			markTruncated(ctx)
			resp["hunksTruncated"] = true
		}
	}

	b, err := json.MarshalIndent(resp, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func splitNonEmptyLines(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	raw := strings.Split(s, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func parseNumstat(raw string) []commitNumstat {
	lines := splitNonEmptyLines(raw)
	out := make([]commitNumstat, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		entry := commitNumstat{Path: parts[2]}
		if parts[0] == "-" || parts[1] == "-" {
			entry.Binary = true
		} else {
			entry.Additions, _ = strconv.Atoi(parts[0])
			entry.Deletions, _ = strconv.Atoi(parts[1])
		}
		out = append(out, entry)
	}
	return out
}

func parseUnifiedDiff(raw string) []parsedFileDiff {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	var files []parsedFileDiff
	var curFile *parsedFileDiff
	var curHunk *parsedHunk
	var headerBuf []string
	var hunkBuf []string

	flushHunk := func() {
		if curFile != nil && curHunk != nil {
			curHunk.Content = strings.Join(hunkBuf, "\n")
			curFile.Hunks = append(curFile.Hunks, *curHunk)
			curHunk = nil
			hunkBuf = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if curFile != nil {
			curFile.Header = strings.Join(headerBuf, "\n")
			files = append(files, *curFile)
			curFile = nil
			headerBuf = nil
		}
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			path := parseDiffGitPath(line)
			curFile = &parsedFileDiff{Path: path}
			headerBuf = []string{line}
			continue
		}
		if curFile == nil {
			continue
		}
		if curHunk == nil {
			if strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch" {
				curFile.IsBinary = true
			}
			if m := hunkHeaderRe.FindStringSubmatch(line); m != nil {
				oldStart, _ := strconv.Atoi(m[1])
				oldLines := 1
				if m[2] != "" {
					oldLines, _ = strconv.Atoi(m[2])
				}
				newStart, _ := strconv.Atoi(m[3])
				newLines := 1
				if m[4] != "" {
					newLines, _ = strconv.Atoi(m[4])
				}
				curHunk = &parsedHunk{
					Index:    len(curFile.Hunks) + 1,
					Header:   line,
					OldStart: oldStart,
					OldLines: oldLines,
					NewStart: newStart,
					NewLines: newLines,
				}
				hunkBuf = []string{line}
				continue
			}
			headerBuf = append(headerBuf, line)
			continue
		}
		if m := hunkHeaderRe.FindStringSubmatch(line); m != nil {
			flushHunk()
			oldStart, _ := strconv.Atoi(m[1])
			oldLines := 1
			if m[2] != "" {
				oldLines, _ = strconv.Atoi(m[2])
			}
			newStart, _ := strconv.Atoi(m[3])
			newLines := 1
			if m[4] != "" {
				newLines, _ = strconv.Atoi(m[4])
			}
			curHunk = &parsedHunk{
				Index:    len(curFile.Hunks) + 1,
				Header:   line,
				OldStart: oldStart,
				OldLines: oldLines,
				NewStart: newStart,
				NewLines: newLines,
			}
			hunkBuf = []string{line}
			continue
		}
		hunkBuf = append(hunkBuf, line)
	}
	flushFile()
	return files
}

func parseDiffGitPath(line string) string {
	// Format: diff --git a/foo/bar b/foo/bar (or quoted "a/..." "b/...")
	rest := strings.TrimPrefix(line, "diff --git ")
	idx := strings.LastIndex(rest, " b/")
	if idx >= 0 {
		return rest[idx+3:]
	}
	idx = strings.LastIndex(rest, ` "b/`)
	if idx >= 0 {
		s := rest[idx+2:]
		if unq, err := strconv.Unquote(s); err == nil {
			return strings.TrimPrefix(unq, "b/")
		}
	}
	return rest
}

func applyHunkBudget(files []parsedFileDiff, maxBytes int) bool {
	used := 0
	truncated := false
	for fi := range files {
		for hi := range files[fi].Hunks {
			c := files[fi].Hunks[hi].Content
			if used+len(c) > maxBytes {
				rem := maxBytes - used
				if rem > 64 {
					files[fi].Hunks[hi].Content = c[:rem] + "\n... (truncated)"
				} else {
					files[fi].Hunks[hi].Content = "... (truncated; narrow diff or raise maxDiffBytes)"
				}
				used = maxBytes
				truncated = true
			} else {
				used += len(c)
			}
		}
	}
	return truncated
}

func buildSelectedHunksPatch(rawDiff string, selectors []hunkSelector) (string, error) {
	files := parseUnifiedDiff(rawDiff)
	byPath := make(map[string]parsedFileDiff, len(files))
	for _, f := range files {
		byPath[filepath.ToSlash(f.Path)] = f
	}

	var b strings.Builder
	for _, sel := range selectors {
		fd, ok := byPath[sel.Path]
		if !ok {
			return "", fmt.Errorf("no unstaged diff found for %s", sel.Path)
		}
		if fd.IsBinary {
			return "", fmt.Errorf("cannot selectively stage hunks of binary file %s (use files instead)", sel.Path)
		}
		wanted := make(map[int]bool, len(sel.Indices))
		for _, idx := range sel.Indices {
			if idx < 1 || idx > len(fd.Hunks) {
				return "", fmt.Errorf("hunk index %d out of range for %s (1..%d)", idx, sel.Path, len(fd.Hunks))
			}
			wanted[idx] = true
		}
		b.WriteString(fd.Header)
		b.WriteByte('\n')
		for _, h := range fd.Hunks {
			if wanted[h.Index] {
				b.WriteString(h.Content)
				b.WriteByte('\n')
			}
		}
	}
	return b.String(), nil
}
