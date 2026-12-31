package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (r *Registry) handleGitCommit(ctx context.Context, raw json.RawMessage) (string, error) {
	var probe struct {
		Commits json.RawMessage `json:"commits"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil && len(bytes.TrimSpace(probe.Commits)) > 0 && string(bytes.TrimSpace(probe.Commits)) != "null" {
		return r.handleGitSplitCommit(ctx, raw)
	}
	a, err := decodeArgs[struct {
		Type     string         `json:"type"`
		Scope    string         `json:"scope"`
		Breaking bool           `json:"breaking"`
		Summary  string         `json:"summary"`
		Details  []string       `json:"details"`
		Footers  []string       `json:"footers"`
		Files    []string       `json:"files"`
		Hunks    []hunkSelector `json:"hunks"`
		StageAll bool           `json:"stageAll"`
		DryRun   bool           `json:"dryRun"`
	}](raw)
	if err != nil {
		return "", err
	}

	if a.StageAll && (len(a.Files) > 0 || len(a.Hunks) > 0) {
		return "", errors.New("cannot combine stageAll with explicit files or hunks")
	}

	commitType := strings.ToLower(strings.TrimSpace(a.Type))
	scope := strings.TrimSpace(a.Scope)
	summary := normalizeCommitSummary(a.Summary, commitType, scope)
	details := normalizeCommitDetails(a.Details)
	footers := normalizeCommitDetails(a.Footers)

	var errs, warnings []string
	if !validCommitTypes[commitType] {
		errs = append(errs, fmt.Sprintf("invalid commit type %q", a.Type))
	}
	if scope != "" && !commitScopeRe.MatchString(scope) {
		errs = append(errs, fmt.Sprintf("invalid scope %q (expected lowercase alphanumeric, ., _, /, -)", scope))
	}
	sErrs, sWarns := validateCommitSummary(summary)
	errs = append(errs, sErrs...)
	warnings = append(warnings, sWarns...)
	if len(details) > commitMaxDetailItems {
		warnings = append(warnings, fmt.Sprintf("details has %d items (recommended <= %d)", len(details), commitMaxDetailItems))
	}

	// Resolve and jail-check all requested file/hunk paths up front.
	resolvedFiles := make([]string, 0, len(a.Files))
	for _, p := range a.Files {
		rel, err := r.resolveGitPath(ctx, p)
		if err != nil {
			return "", err
		}
		resolvedFiles = append(resolvedFiles, rel)
	}
	resolvedHunks := make([]hunkSelector, 0, len(a.Hunks))
	for _, h := range a.Hunks {
		rel, err := r.resolveGitPath(ctx, h.Path)
		if err != nil {
			return "", err
		}
		if len(h.Indices) == 0 {
			return "", fmt.Errorf("hunks for %s must include at least one 1-based index", rel)
		}
		resolvedHunks = append(resolvedHunks, hunkSelector{Path: rel, Indices: h.Indices})
	}

	// Build selective patch if hunks were requested (validate even on dryRun).
	var patchText string
	if len(resolvedHunks) > 0 {
		_, rawDiff, err := r.runGit(ctx, []string{"diff", "--no-ext-diff", "--no-textconv"}, 20*time.Second)
		if err != nil {
			return "", err
		}
		patch, err := buildSelectedHunksPatch(rawDiff, resolvedHunks)
		if err != nil {
			return "", err
		}
		patchText = patch
	}

	// Determine target files for type-consistency validation.
	targetFiles, err := r.collectCommitTargetFiles(ctx, a.StageAll, resolvedFiles, resolvedHunks)
	if err != nil {
		return "", err
	}
	if len(targetFiles) == 0 {
		errs = append(errs, "no staged or selected changes to commit")
	} else {
		tErrs, tWarns := validateCommitTypeConsistency(commitType, targetFiles, summary, details)
		errs = append(errs, tErrs...)
		warnings = append(warnings, tWarns...)
	}

	message := formatConventionalCommit(commitType, scope, a.Breaking, summary, details, footers)

	if len(errs) > 0 || a.DryRun {
		resp := map[string]any{
			"valid":     len(errs) == 0,
			"dryRun":    a.DryRun,
			"committed": false,
			"message":   message,
			"files":     targetFiles,
			"errors":    errs,
			"warnings":  warnings,
		}
		b, _ := json.MarshalIndent(resp, "", "  ")
		return string(b), nil
	}

	// Stage changes as requested.
	if a.StageAll {
		code, out, err := r.runGit(ctx, []string{"add", "-A"}, 30*time.Second)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("git add -A failed: %s", out)
		}
	}
	if len(resolvedFiles) > 0 {
		args := append([]string{"add", "--"}, resolvedFiles...)
		code, out, err := r.runGit(ctx, args, 30*time.Second)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("git add failed: %s", out)
		}
	}
	if patchText != "" {
		code, out, err := r.runGitWithInput(ctx, []string{"apply", "--cached", "--whitespace=nowarn"}, patchText, 30*time.Second)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("git apply --cached failed: %s", out)
		}
	}

	// Verify index actually has staged changes before committing.
	_, stagedAfter, err := r.runGit(ctx, []string{"diff", "--cached", "--name-only"}, 15*time.Second)
	if err != nil {
		return "", err
	}
	stagedList := splitNonEmptyLines(stagedAfter)
	if len(stagedList) == 0 {
		return "", errors.New("no staged changes to commit after staging")
	}

	code, commitOut, err := r.runGitWithInput(ctx, []string{"commit", "-F", "-"}, message+"\n", 60*time.Second)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("git commit failed (possibly rejected by git hook):\n%s", commitOut)
	}

	_, hash, _ := r.runGit(ctx, []string{"rev-parse", "--short", "HEAD"}, 10*time.Second)
	resp := map[string]any{
		"valid":      true,
		"dryRun":     false,
		"committed":  true,
		"commitHash": hash,
		"message":    message,
		"files":      stagedList,
		"warnings":   warnings,
		"output":     commitOut,
	}
	b, err := json.MarshalIndent(resp, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (r *Registry) resolveGitPath(ctx context.Context, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("empty file path")
	}
	_, rel, err := r.resolve(ctx, p)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, ":") || strings.HasPrefix(rel, "-") {
		return "", fmt.Errorf("invalid git pathspec: %s", p)
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return "", fmt.Errorf("cannot stage internal git path: %s", rel)
	}
	return rel, nil
}

func (r *Registry) collectCommitTargetFiles(ctx context.Context, stageAll bool, files []string, hunks []hunkSelector) ([]string, error) {
	seen := make(map[string]bool)
	var out []string
	add := func(list []string) {
		for _, f := range list {
			f = filepath.ToSlash(strings.TrimSpace(f))
			if f != "" && !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	_, stagedOut, err := r.runGit(ctx, []string{"diff", "--cached", "--name-only"}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	add(splitNonEmptyLines(stagedOut))
	if stageAll {
		_, unstagedOut, _ := r.runGit(ctx, []string{"diff", "--name-only"}, 15*time.Second)
		_, untrackedOut, _ := r.runGit(ctx, []string{"ls-files", "--others", "--exclude-standard"}, 15*time.Second)
		add(splitNonEmptyLines(unstagedOut))
		add(splitNonEmptyLines(untrackedOut))
	}
	add(files)
	for _, h := range hunks {
		add([]string{h.Path})
	}
	slices.Sort(out)
	return out, nil
}

func (r *Registry) handleGitSplitCommit(ctx context.Context, raw json.RawMessage) (string, error) {
	a, err := decodeArgs[struct {
		Commits []splitCommitItem `json:"commits"`
		DryRun  bool              `json:"dryRun"`
	}](raw)
	if err != nil {
		return "", err
	}
	if len(a.Commits) == 0 {
		return "", errors.New("commits must contain at least 1 commit")
	}

	_, stagedBefore, err := r.runGit(ctx, []string{"diff", "--cached", "--name-only"}, 15*time.Second)
	if err != nil {
		return "", err
	}
	if !a.DryRun && len(splitNonEmptyLines(stagedBefore)) > 0 {
		return "", errors.New("git index already has staged changes; commit or unstage them before running git_split_commit")
	}

	_, rawDiff, err := r.runGit(ctx, []string{"diff", "--no-ext-diff", "--no-textconv"}, 20*time.Second)
	if err != nil {
		return "", err
	}
	parsedDiffs := parseUnifiedDiff(rawDiff)
	diffByPath := make(map[string]parsedFileDiff, len(parsedDiffs))
	for _, f := range parsedDiffs {
		diffByPath[filepath.ToSlash(f.Path)] = f
	}

	var errs, warnings []string
	prepared := make([]preparedSplitCommit, len(a.Commits))
	wholeFileOwner := make(map[string]int)
	hunkOwner := make(map[string]map[int]int) // path -> hunkIndex -> commitIndex

	for i, c := range a.Commits {
		prefix := fmt.Sprintf("commit[%d]", i)
		commitType := strings.ToLower(strings.TrimSpace(c.Type))
		scope := strings.TrimSpace(c.Scope)
		summary := normalizeCommitSummary(c.Summary, commitType, scope)
		details := normalizeCommitDetails(c.Details)
		footers := normalizeCommitDetails(c.Footers)

		if !validCommitTypes[commitType] {
			errs = append(errs, fmt.Sprintf("%s: invalid commit type %q", prefix, c.Type))
		}
		if scope != "" && !commitScopeRe.MatchString(scope) {
			errs = append(errs, fmt.Sprintf("%s: invalid scope %q", prefix, scope))
		}
		sErrs, sWarns := validateCommitSummary(summary)
		for _, e := range sErrs {
			errs = append(errs, prefix+": "+e)
		}
		for _, w := range sWarns {
			warnings = append(warnings, prefix+": "+w)
		}
		if len(details) > commitMaxDetailItems {
			warnings = append(warnings, fmt.Sprintf("%s: details has %d items (recommended <= %d)", prefix, len(details), commitMaxDetailItems))
		}

		var resFiles []string
		seenInCommit := make(map[string]bool)
		for _, p := range c.Files {
			rel, err := r.resolveGitPath(ctx, p)
			if err != nil {
				return "", fmt.Errorf("%s: %w", prefix, err)
			}
			if seenInCommit[rel] {
				errs = append(errs, fmt.Sprintf("%s: duplicate file %s", prefix, rel))
				continue
			}
			seenInCommit[rel] = true
			if prev, exists := wholeFileOwner[rel]; exists {
				errs = append(errs, fmt.Sprintf("%s: file %s already claimed by commit[%d]", prefix, rel, prev))
			} else if owners, exists := hunkOwner[rel]; exists && len(owners) > 0 {
				errs = append(errs, fmt.Sprintf("%s: file %s cannot be staged whole because another commit selects hunks of it", prefix, rel))
			} else {
				wholeFileOwner[rel] = i
			}
			resFiles = append(resFiles, rel)
		}

		var resHunks []hunkSelector
		for _, h := range c.Hunks {
			rel, err := r.resolveGitPath(ctx, h.Path)
			if err != nil {
				return "", fmt.Errorf("%s: %w", prefix, err)
			}
			if len(h.Indices) == 0 {
				errs = append(errs, fmt.Sprintf("%s: hunks for %s must include at least one index", prefix, rel))
				continue
			}
			if prev, exists := wholeFileOwner[rel]; exists {
				errs = append(errs, fmt.Sprintf("%s: file %s already claimed whole by commit[%d]", prefix, rel, prev))
			}
			fd, ok := diffByPath[rel]
			if !ok {
				errs = append(errs, fmt.Sprintf("%s: no unstaged diff found for %s", prefix, rel))
			} else if fd.IsBinary {
				errs = append(errs, fmt.Sprintf("%s: cannot select hunks of binary file %s", prefix, rel))
			}
			if hunkOwner[rel] == nil {
				hunkOwner[rel] = make(map[int]int)
			}
			for _, idx := range h.Indices {
				if ok && (idx < 1 || idx > len(fd.Hunks)) {
					errs = append(errs, fmt.Sprintf("%s: hunk index %d out of range for %s (1..%d)", prefix, idx, rel, len(fd.Hunks)))
					continue
				}
				if prev, exists := hunkOwner[rel][idx]; exists {
					errs = append(errs, fmt.Sprintf("%s: hunk %d of %s already claimed by commit[%d]", prefix, idx, rel, prev))
				} else {
					hunkOwner[rel][idx] = i
				}
			}
			resHunks = append(resHunks, hunkSelector{Path: rel, Indices: h.Indices})
		}

		targetSet := make(map[string]bool)
		var targetFiles []string
		for _, f := range resFiles {
			if !targetSet[f] {
				targetSet[f] = true
				targetFiles = append(targetFiles, f)
			}
		}
		for _, h := range resHunks {
			if !targetSet[h.Path] {
				targetSet[h.Path] = true
				targetFiles = append(targetFiles, h.Path)
			}
		}
		slices.Sort(targetFiles)

		if len(targetFiles) == 0 {
			errs = append(errs, fmt.Sprintf("%s: must specify at least one file or hunk", prefix))
		} else {
			tErrs, tWarns := validateCommitTypeConsistency(commitType, targetFiles, summary, details)
			for _, e := range tErrs {
				errs = append(errs, prefix+": "+e)
			}
			for _, w := range tWarns {
				warnings = append(warnings, prefix+": "+w)
			}
		}

		prepared[i] = preparedSplitCommit{
			OrigIndex:    i,
			Type:         commitType,
			Scope:        scope,
			Summary:      summary,
			Message:      formatConventionalCommit(commitType, scope, c.Breaking, summary, details, footers),
			Files:        resFiles,
			Hunks:        resHunks,
			TargetFiles:  targetFiles,
			Dependencies: c.Dependencies,
		}
	}

	order, depErrs := topoSortCommits(prepared)
	errs = append(errs, depErrs...)

	planPreview := make([]map[string]any, 0, len(order))
	for step, idx := range order {
		p := prepared[idx]
		planPreview = append(planPreview, map[string]any{
			"step":          step + 1,
			"originalIndex": p.OrigIndex,
			"message":       p.Message,
			"files":         p.TargetFiles,
		})
	}

	if len(errs) > 0 || a.DryRun {
		resp := map[string]any{
			"valid":     len(errs) == 0,
			"dryRun":    a.DryRun,
			"committed": false,
			"order":     order,
			"plan":      planPreview,
			"errors":    errs,
			"warnings":  warnings,
		}
		b, _ := json.MarshalIndent(resp, "", "  ")
		return string(b), nil
	}

	// Track applied hunks per file (origOldStart + line delta) so subsequent commits
	// selecting other hunks in the same file adjust their hunk headers accurately.
	type appliedHunkDelta struct {
		origOldStart int
		delta        int
	}
	appliedDeltas := make(map[string][]appliedHunkDelta)

	var results []map[string]any
	for step, idx := range order {
		p := prepared[idx]
		if len(p.Files) > 0 {
			args := append([]string{"add", "--"}, p.Files...)
			code, out, err := r.runGit(ctx, args, 30*time.Second)
			if err != nil {
				return "", err
			}
			if code != 0 {
				_, _, _ = r.runGit(ctx, []string{"reset", "--quiet"}, 15*time.Second)
				return "", fmt.Errorf("split commit %d/%d (commit[%d]) failed during git add (%d previously committed): %s", step+1, len(order), p.OrigIndex, len(results), out)
			}
		}
		if len(p.Hunks) > 0 {
			var patchBuf strings.Builder
			for _, sel := range p.Hunks {
				fd := diffByPath[sel.Path]
				wanted := make(map[int]bool, len(sel.Indices))
				for _, hi := range sel.Indices {
					wanted[hi] = true
				}
				patchBuf.WriteString(fd.Header)
				patchBuf.WriteByte('\n')
				for _, h := range fd.Hunks {
					if !wanted[h.Index] {
						continue
					}
					shift := 0
					for _, prev := range appliedDeltas[sel.Path] {
						if prev.origOldStart < h.OldStart {
							shift += prev.delta
						}
					}
					patchBuf.WriteString(shiftHunkContent(h, shift))
					patchBuf.WriteByte('\n')
				}
			}
			code, out, err := r.runGitWithInput(ctx, []string{"apply", "--cached", "--whitespace=nowarn"}, patchBuf.String(), 30*time.Second)
			if err != nil {
				return "", err
			}
			if code != 0 {
				_, _, _ = r.runGit(ctx, []string{"reset", "--quiet"}, 15*time.Second)
				return "", fmt.Errorf("split commit %d/%d (commit[%d]) failed during git apply --cached (%d previously committed): %s", step+1, len(order), p.OrigIndex, len(results), out)
			}
		}

		code, commitOut, err := r.runGitWithInput(ctx, []string{"commit", "-F", "-"}, p.Message+"\n", 60*time.Second)
		if err != nil {
			return "", err
		}
		if code != 0 {
			_, _, _ = r.runGit(ctx, []string{"reset", "--quiet"}, 15*time.Second)
			return "", fmt.Errorf("split commit %d/%d (commit[%d]) failed (%d previously committed; possibly rejected by git hook):\n%s", step+1, len(order), p.OrigIndex, len(results), commitOut)
		}

		// Record applied hunk deltas now that this commit succeeded.
		for _, sel := range p.Hunks {
			fd := diffByPath[sel.Path]
			wanted := make(map[int]bool, len(sel.Indices))
			for _, hi := range sel.Indices {
				wanted[hi] = true
			}
			for _, h := range fd.Hunks {
				if wanted[h.Index] {
					appliedDeltas[sel.Path] = append(appliedDeltas[sel.Path], appliedHunkDelta{
						origOldStart: h.OldStart,
						delta:        h.NewLines - h.OldLines,
					})
				}
			}
		}

		_, hash, _ := r.runGit(ctx, []string{"rev-parse", "--short", "HEAD"}, 10*time.Second)
		results = append(results, map[string]any{
			"step":          step + 1,
			"originalIndex": p.OrigIndex,
			"commitHash":    hash,
			"message":       p.Message,
			"files":         p.TargetFiles,
		})
	}

	resp := map[string]any{
		"valid":     true,
		"dryRun":    false,
		"committed": true,
		"count":     len(results),
		"commits":   results,
		"warnings":  warnings,
	}
	b, err := json.MarshalIndent(resp, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}
