package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type boardTask struct {
	Task      string `json:"task"`
	Area      string `json:"area"`
	Branch    string `json:"branch,omitempty"`
	File      string `json:"file,omitempty"`
	Note      string `json:"note,omitempty"`
	Priority  int    `json:"priority"`
	Status    string `json:"status"` // pending | claimed | done | failed
	Agent     string `json:"agent,omitempty"`
	PR        string `json:"pr,omitempty"`
	Result    string `json:"result,omitempty"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Heartbeat string `json:"heartbeatAt,omitempty"`
}

type boardEvent struct {
	TS    string `json:"ts"`
	Agent string `json:"agent"`
	Room  string `json:"room"`
	Tag   string `json:"tag"`
	To    string `json:"to,omitempty"`
	Msg   string `json:"msg"`
}

type boardState struct {
	Tasks  []boardTask  `json:"tasks"`
	Events []boardEvent `json:"events"`
}

var boardMu sync.Mutex

func boardFilePath(wsName string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("SWARM_GATE_BOARD_DIR")); override != "" {
		return filepath.Join(override, sanitizeBoardName(wsName)+".json"), nil
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "swarm-gate", "board", sanitizeBoardName(wsName)+".json"), nil
}

func sanitizeBoardName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func loadBoardState(path string) (boardState, error) {
	var st boardState
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return st, nil
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, fmt.Errorf("parse board state: %w", err)
	}
	return st, nil
}

const maxBoardEvents = 500

func saveBoardState(path string, st boardState) error {
	if len(st.Events) > maxBoardEvents {
		st.Events = st.Events[len(st.Events)-maxBoardEvents:]
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".board-*.tmp")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

type boardRoleSpec struct {
	Role    string `json:"role"`
	Area    string `json:"area"`
	Room    string `json:"room"`
	Summary string `json:"summary"`
}

func inferBoardRole(agent string) boardRoleSpec {
	low := strings.ToLower(strings.TrimSpace(agent))
	switch {
	case strings.HasPrefix(low, "leader"), strings.HasPrefix(low, "lead-"):
		return boardRoleSpec{Role: "leader", Area: "all", Room: "general", Summary: "Orchestrate queue, monitor CI/PRs, and unblock agents."}
	case strings.HasPrefix(low, "fe-"), strings.HasPrefix(low, "ui-"):
		return boardRoleSpec{Role: "fe", Area: "ui", Room: "ui", Summary: "Frontend engineer: UI modules, checks, tests, and builds."}
	case strings.HasPrefix(low, "be-"), strings.HasPrefix(low, "rs-"), strings.HasPrefix(low, "rust-"):
		return boardRoleSpec{Role: "be", Area: "rust", Room: "rust", Summary: "Backend/Rust engineer: core crates and verification."}
	case strings.HasPrefix(low, "go-"):
		return boardRoleSpec{Role: "go", Area: "go", Room: "go", Summary: "Go engineer: server, tools, and unit tests."}
	case strings.HasPrefix(low, "docs-"), strings.HasPrefix(low, "doc-"):
		return boardRoleSpec{Role: "docs", Area: "docs", Room: "docs", Summary: "Documentation engineer: README, ADRs, and specs."}
	case strings.HasPrefix(low, "qa-"), strings.HasPrefix(low, "ci-"):
		return boardRoleSpec{Role: "qa", Area: "qa", Room: "ci", Summary: "CI & review fixer: watch open PRs for red CI or comments."}
	case strings.HasPrefix(low, "rev-"), strings.HasPrefix(low, "review-"):
		return boardRoleSpec{Role: "rev", Area: "review", Room: "ci", Summary: "Read-only diff reviewer: audit PRs and post checklists."}
	case strings.HasPrefix(low, "feat-"):
		return boardRoleSpec{Role: "feat", Area: "feat", Room: "general", Summary: "Feature/issue closer: deliver atomic feature PRs."}
	case strings.HasPrefix(low, "perf-"), strings.HasPrefix(low, "bench-"):
		return boardRoleSpec{Role: "perf", Area: "perf", Room: "general", Summary: "Performance runner: measure before/after benchmarks."}
	case strings.HasPrefix(low, "ops-"):
		return boardRoleSpec{Role: "ops", Area: "ops", Room: "general", Summary: "Housekeeper: clean orphan worktrees and reap stale locks."}
	default:
		return boardRoleSpec{Role: "worker", Area: "all", Room: "general", Summary: "General agent worker."}
	}
}

func inferBoardArea(agent string) string {
	return inferBoardRole(agent).Area
}

func filterBoardInbox(events []boardEvent, agent, room string, limit int) []boardEvent {
	if limit <= 0 {
		limit = 20
	}
	lowAgent := strings.ToLower(strings.TrimSpace(agent))
	mention := "@" + lowAgent
	lowRoom := strings.ToLower(strings.TrimSpace(room))
	var out []boardEvent
	for _, ev := range events {
		evRoom := strings.ToLower(ev.Room)
		evTo := strings.ToLower(strings.TrimSpace(ev.To))
		evMsg := strings.ToLower(ev.Msg)
		isDM := lowAgent != "" && (evTo == lowAgent || strings.Contains(evMsg, mention))
		isRoom := evRoom == "general" || (lowRoom != "" && evRoom == lowRoom)
		if isDM || isRoom {
			out = append(out, ev)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func buildBoardWho(tasks []boardTask) []map[string]any {
	now := time.Now().UTC()
	var active []map[string]any
	for _, t := range tasks {
		if t.Status != "claimed" {
			continue
		}
		hbStr := t.Heartbeat
		if hbStr == "" {
			hbStr = t.UpdatedAt
		}
		ageMin := -1
		if hb, err := time.Parse(time.RFC3339, hbStr); err == nil {
			ageMin = int(now.Sub(hb).Minutes())
		}
		active = append(active, map[string]any{
			"agent":       t.Agent,
			"task":        t.Task,
			"area":        t.Area,
			"branch":      t.Branch,
			"heartbeatAt": hbStr,
			"ageMin":      ageMin,
		})
	}
	return active
}

func boardCounts(tasks []boardTask) map[string]int {
	counts := map[string]int{"pending": 0, "claimed": 0, "done": 0, "failed": 0}
	for _, t := range tasks {
		counts[t.Status]++
	}
	return counts
}
