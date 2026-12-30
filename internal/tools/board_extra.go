package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultKeepDone = 20

var boardSkillSnippets = map[string][]string{
	"ui": {
		"Keep UI modules focused and well under 500 lines.",
		"Follow repository UI component & styling standards.",
		"Run typecheck, unit tests, and build before reporting done.",
	},
	"rust": {
		"Respect crate/package boundaries and keep modules focused.",
		"Avoid concurrent heavy cargo builds; check free disk space first.",
		"Run fmt check, clippy with -D warnings, and tests.",
	},
	"qa": {
		"Fix only failing checks or review comments; never touch locked branches.",
		"Report results in #ci via board say.",
	},
	"review": {
		"Read-only audit: check exports preserved, comments, tests, and no secrets.",
		"Post concise review checklist in #ci.",
	},
	"feat": {
		"Keep changes atomic (one outcome, one boundary) and link related issues.",
	},
	"perf": {
		"Measure before/after benchmarks and report real metrics.",
	},
	"ops": {
		"Run board health and board reap with dry_run=true before cleaning anything.",
	},
	"git": {
		"Use isolated worktrees (git_worktree) and symlink shared caches when needed.",
		"Never commit secrets, credentials, or local databases.",
	},
	"core": {
		"Keep code concise, tested, and verified before marking tasks done.",
		"Never push to upstream unless explicitly requested.",
	},
}

func boardArchivePath(boardPath string) string {
	dir := filepath.Join(filepath.Dir(boardPath), "archive")
	base := strings.TrimSuffix(filepath.Base(boardPath), ".json")
	return filepath.Join(dir, base+".jsonl")
}

func archiveDoneTasks(boardPath string, tasks []boardTask, keep int) ([]boardTask, int, error) {
	if keep < 0 {
		keep = defaultKeepDone
	}
	var doneIdx []int
	for i, t := range tasks {
		if t.Status == "done" {
			doneIdx = append(doneIdx, i)
		}
	}
	if len(doneIdx) <= keep {
		return tasks, 0, nil
	}
	toArchiveCount := len(doneIdx) - keep
	archiveSet := make(map[int]bool, toArchiveCount)
	var archived []boardTask
	for i := 0; i < toArchiveCount; i++ {
		idx := doneIdx[i]
		archiveSet[idx] = true
		archived = append(archived, tasks[idx])
	}

	archPath := boardArchivePath(boardPath)
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		return tasks, 0, err
	}
	f, err := os.OpenFile(archPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return tasks, 0, err
	}
	for _, t := range archived {
		line, err := json.Marshal(t)
		if err != nil {
			_ = f.Close()
			return tasks, 0, err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			_ = f.Close()
			return tasks, 0, err
		}
	}
	if err := f.Close(); err != nil {
		return tasks, 0, err
	}

	remaining := make([]boardTask, 0, len(tasks)-toArchiveCount)
	for i, t := range tasks {
		if !archiveSet[i] {
			remaining = append(remaining, t)
		}
	}
	return remaining, toArchiveCount, nil
}

func findBranchConflict(tasks []boardTask, branch, excludeTask string) string {
	b := strings.TrimSpace(branch)
	if b == "" {
		return ""
	}
	for _, t := range tasks {
		if t.Status == "claimed" && t.Task != excludeTask && strings.EqualFold(strings.TrimSpace(t.Branch), b) {
			return t.Task
		}
	}
	return ""
}

func countDoneTasks(tasks []boardTask) int {
	n := 0
	for _, t := range tasks {
		if t.Status == "done" {
			n++
		}
	}
	return n
}

func buildBoardHealth(tasks []boardTask, staleMin int) map[string]any {
	if staleMin <= 0 {
		staleMin = 45
	}
	cutoff := time.Now().UTC().Add(-time.Duration(staleMin) * time.Minute)
	var stale []string
	var conflicts []map[string]string
	branchOwner := map[string]string{}

	for _, t := range tasks {
		if t.Status != "claimed" {
			continue
		}
		hbStr := t.Heartbeat
		if hbStr == "" {
			hbStr = t.UpdatedAt
		}
		if hb, err := time.Parse(time.RFC3339, hbStr); err == nil && hb.Before(cutoff) {
			stale = append(stale, t.Task)
		}
		if b := strings.TrimSpace(t.Branch); b != "" {
			if prev, exists := branchOwner[b]; exists {
				conflicts = append(conflicts, map[string]string{
					"branch": b,
					"taskA":  prev,
					"taskB":  t.Task,
				})
			} else {
				branchOwner[b] = t.Task
			}
		}
	}

	return map[string]any{
		"counts":          boardCounts(tasks),
		"active":          buildBoardWho(tasks),
		"stale_min":       staleMin,
		"stale_locks":     stale,
		"branch_conflict": conflicts,
	}
}

const lowDiskWarnBytes uint64 = 12 * 1024 * 1024 * 1024 // 12 GiB

func attachDiskFree(h map[string]any, wsPath string) {
	freeBytes, ok := diskFreeBytes(wsPath)
	if !ok {
		return
	}
	freeGB := float64(freeBytes) / (1024 * 1024 * 1024)
	h["disk_free_bytes"] = freeBytes
	h["disk_free_gb"] = float64(int(freeGB*100+0.5)) / 100
	h["disk_low_warn"] = freeBytes < lowDiskWarnBytes
}

func lookupBoardSkills(topic string) map[string][]string {
	t := strings.ToLower(strings.TrimSpace(topic))
	if t == "" || t == "full" || t == "all" {
		return boardSkillSnippets
	}
	if lines, ok := boardSkillSnippets[t]; ok {
		return map[string][]string{t: lines}
	}
	return map[string][]string{"core": boardSkillSnippets["core"]}
}
