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

type boardEvidence struct {
	CommitSHA   string `json:"commitSha,omitempty"`
	CheckName   string `json:"checkName,omitempty"`
	ExitCode    *int   `json:"exitCode,omitempty"`
	OutputHash  string `json:"outputHash,omitempty"`
	OutputBytes int64  `json:"outputBytes,omitempty"`
	DiffStats   string `json:"diffStats,omitempty"`
}

func isHexRange(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func validateBoardEvidence(ev *boardEvidence, strict bool) error {
	if ev == nil {
		if strict {
			return fmt.Errorf("evidence is required when strict evidence linking is enabled (commitSha, checkName, exitCode=0, outputHash)")
		}
		return nil
	}
	sha := strings.TrimSpace(ev.CommitSHA)
	if sha != "" && !isHexRange(sha, 7, 40) {
		return fmt.Errorf("invalid evidence commitSha %q (expected 7-40 hex chars)", sha)
	}
	hash := strings.TrimSpace(strings.TrimPrefix(ev.OutputHash, "sha256:"))
	if hash != "" && !isHexRange(hash, 8, 64) {
		return fmt.Errorf("invalid evidence outputHash %q (expected 8-64 hex chars)", ev.OutputHash)
	}
	if ev.OutputBytes < 0 {
		return fmt.Errorf("invalid evidence outputBytes %d (must be >= 0)", ev.OutputBytes)
	}
	if ev.ExitCode != nil && *ev.ExitCode != 0 {
		return fmt.Errorf("evidence exitCode must be 0 for done task (got %d)", *ev.ExitCode)
	}
	if strict {
		if sha == "" {
			return fmt.Errorf("evidence commitSha is required")
		}
		if strings.TrimSpace(ev.CheckName) == "" {
			return fmt.Errorf("evidence checkName is required")
		}
		if ev.ExitCode == nil {
			return fmt.Errorf("evidence exitCode=0 is required")
		}
		if hash == "" {
			return fmt.Errorf("evidence outputHash is required")
		}
	}
	return nil
}

type boardCriterion struct {
	Text     string `json:"text"`
	Pass     bool   `json:"pass"`
	Evidence string `json:"evidence,omitempty"`
}

func initBoardCriteria(criteria []boardCriterion) ([]boardCriterion, error) {
	if len(criteria) == 0 {
		return nil, nil
	}
	out := make([]boardCriterion, 0, len(criteria))
	for i, c := range criteria {
		text := strings.TrimSpace(c.Text)
		if text == "" {
			return nil, fmt.Errorf("criterion %d text is required", i+1)
		}
		// Default-FAIL contract: Initializer criteria always start with pass=false.
		out = append(out, boardCriterion{Text: text, Pass: false})
	}
	return out, nil
}

func mergeBoardCriteria(existing, updates []boardCriterion) ([]boardCriterion, error) {
	if len(updates) == 0 {
		return existing, nil
	}
	if len(existing) == 0 {
		out := make([]boardCriterion, 0, len(updates))
		for i, u := range updates {
			text := strings.TrimSpace(u.Text)
			if text == "" {
				return nil, fmt.Errorf("criterion %d text is required", i+1)
			}
			out = append(out, boardCriterion{
				Text:     text,
				Pass:     u.Pass,
				Evidence: strings.TrimSpace(u.Evidence),
			})
		}
		return out, nil
	}
	byText := make(map[string]boardCriterion, len(updates))
	for _, u := range updates {
		text := strings.TrimSpace(u.Text)
		if text != "" {
			byText[text] = u
		}
	}
	out := make([]boardCriterion, len(existing))
	copy(out, existing)
	for i, c := range out {
		if u, ok := byText[strings.TrimSpace(c.Text)]; ok {
			out[i].Pass = u.Pass
			out[i].Evidence = strings.TrimSpace(u.Evidence)
		}
	}
	return out, nil
}

func validateBoardCriteria(criteria []boardCriterion, strict bool) error {
	if !strict || len(criteria) == 0 {
		return nil
	}
	for i, c := range criteria {
		if !c.Pass {
			return fmt.Errorf("criterion %d %q is not passing (pass=false)", i+1, c.Text)
		}
		if strings.TrimSpace(c.Evidence) == "" {
			return fmt.Errorf("criterion %d %q is missing evidence", i+1, c.Text)
		}
	}
	return nil
}

type boardTask struct {
	Task             string           `json:"task"`
	Area             string           `json:"area"`
	Branch           string           `json:"branch,omitempty"`
	File             string           `json:"file,omitempty"`
	Note             string           `json:"note,omitempty"`
	Priority         int              `json:"priority"`
	Status           string           `json:"status"` // pending | claimed | done | failed
	Agent            string           `json:"agent,omitempty"`
	PR               string           `json:"pr,omitempty"`
	Result           string           `json:"result,omitempty"`
	Evidence         *boardEvidence   `json:"evidence,omitempty"`
	Criteria         []boardCriterion `json:"criteria,omitempty"`
	CreatedAt        string           `json:"createdAt"`
	UpdatedAt        string           `json:"updatedAt"`
	Heartbeat        string           `json:"heartbeatAt,omitempty"`
	RecoveryAttempts int              `json:"recoveryAttempts,omitempty"`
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
