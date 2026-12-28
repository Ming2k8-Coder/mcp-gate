package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	if override := strings.TrimSpace(os.Getenv("MCP_GATE_BOARD_DIR")); override != "" {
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
	return filepath.Join(base, "mcp-gate", "board", sanitizeBoardName(wsName)+".json"), nil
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

func inferBoardArea(agent string) string {
	low := strings.ToLower(strings.TrimSpace(agent))
	switch {
	case strings.HasPrefix(low, "fe-"), strings.HasPrefix(low, "ui-"):
		return "ui"
	case strings.HasPrefix(low, "be-"), strings.HasPrefix(low, "rs-"), strings.HasPrefix(low, "rust-"):
		return "rust"
	case strings.HasPrefix(low, "qa-"), strings.HasPrefix(low, "ci-"):
		return "qa"
	case strings.HasPrefix(low, "rev-"), strings.HasPrefix(low, "review-"):
		return "review"
	case strings.HasPrefix(low, "feat-"):
		return "feat"
	case strings.HasPrefix(low, "perf-"), strings.HasPrefix(low, "bench-"):
		return "perf"
	case strings.HasPrefix(low, "ops-"):
		return "ops"
	default:
		return "all"
	}
}

func (r *Registry) boardTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "board",
			Description: "Atomic multi-agent task queue and group messageboard stored outside the git tree.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type": "string",
						"enum": []string{"status", "enqueue", "next", "done", "fail", "ping", "say", "reap"},
					},
					"agent":     map[string]any{"type": "string"},
					"task":      map[string]any{"type": "string"},
					"area":      map[string]any{"type": "string"},
					"branch":    map[string]any{"type": "string"},
					"file":      map[string]any{"type": "string"},
					"note":      map[string]any{"type": "string"},
					"pr":        map[string]any{"type": "string"},
					"room":      map[string]any{"type": "string"},
					"to":        map[string]any{"type": "string"},
					"priority":  map[string]any{"type": "integer"},
					"wait_sec":  map[string]any{"type": "integer"},
					"stale_min": map[string]any{"type": "integer"},
					"requeue":   map[string]any{"type": "boolean"},
					"limit":     map[string]any{"type": "integer"},
				},
				"required": []string{"action"},
			},
			Write: false,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Action   string `json:"action"`
					Agent    string `json:"agent"`
					Task     string `json:"task"`
					Area     string `json:"area"`
					Branch   string `json:"branch"`
					File     string `json:"file"`
					Note     string `json:"note"`
					PR       string `json:"pr"`
					Room     string `json:"room"`
					To       string `json:"to"`
					Priority int    `json:"priority"`
					WaitSec  int    `json:"wait_sec"`
					StaleMin int    `json:"stale_min"`
					Requeue  bool   `json:"requeue"`
					Limit    int    `json:"limit"`
				}](raw)
				if err != nil {
					return "", err
				}
				ws, err := r.workspaceOf(ctx)
				if err != nil {
					return "", err
				}
				path, err := boardFilePath(ws.Name)
				if err != nil {
					return "", err
				}
				now := time.Now().UTC().Format(time.RFC3339)
				action := strings.ToLower(strings.TrimSpace(a.Action))
				agent := strings.TrimSpace(a.Agent)
				if agent == "" {
					agent = "agent"
				}

				if action == "next" {
					waitSec := a.WaitSec
					if waitSec < 0 {
						waitSec = 0
					}
					if waitSec > 30 {
						waitSec = 30
					}
					deadline := time.Now().Add(time.Duration(waitSec) * time.Second)
					area := strings.TrimSpace(a.Area)
					if area == "" || area == "auto" {
						area = inferBoardArea(agent)
					}
					for {
						boardMu.Lock()
						st, err := loadBoardState(path)
						if err != nil {
							boardMu.Unlock()
							return "", err
						}
						var candidates []int
						for i, t := range st.Tasks {
							if t.Status == "pending" && (area == "all" || t.Area == area) {
								candidates = append(candidates, i)
							}
						}
						if len(candidates) > 0 {
							sort.Slice(candidates, func(i, j int) bool {
								ti, tj := st.Tasks[candidates[i]], st.Tasks[candidates[j]]
								if ti.Priority != tj.Priority {
									return ti.Priority < tj.Priority
								}
								return ti.CreatedAt < tj.CreatedAt
							})
							idx := candidates[0]
							st.Tasks[idx].Status = "claimed"
							st.Tasks[idx].Agent = agent
							st.Tasks[idx].UpdatedAt = now
							st.Tasks[idx].Heartbeat = now
							room := st.Tasks[idx].Area
							if room == "" {
								room = "general"
							}
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: room, Tag: "claim",
								Msg: "Pulled " + st.Tasks[idx].Task,
							})
							if err := saveBoardState(path, st); err != nil {
								boardMu.Unlock()
								return "", err
							}
							picked := st.Tasks[idx]
							boardMu.Unlock()
							out, _ := json.MarshalIndent(map[string]any{
								"status": "claimed",
								"task":   picked,
							}, "", "  ")
							return string(out), nil
						}
						boardMu.Unlock()
						if time.Now().After(deadline) {
							out, _ := json.Marshal(map[string]any{
								"status":     "empty",
								"area":       area,
								"waited_sec": waitSec,
							})
							return string(out), nil
						}
						select {
						case <-ctx.Done():
							return "", ctx.Err()
						case <-time.After(500 * time.Millisecond):
						}
					}
				}

				boardMu.Lock()
				defer boardMu.Unlock()
				st, err := loadBoardState(path)
				if err != nil {
					return "", err
				}

				switch action {
				case "status":
					counts := map[string]int{"pending": 0, "claimed": 0, "done": 0, "failed": 0}
					for _, t := range st.Tasks {
						counts[t.Status]++
					}
					limit := a.Limit
					if limit <= 0 {
						limit = 15
					}
					events := st.Events
					if len(events) > limit {
						events = events[len(events)-limit:]
					}
					out, _ := json.MarshalIndent(map[string]any{
						"workspace": ws.Name,
						"counts":    counts,
						"tasks":     st.Tasks,
						"events":    events,
					}, "", "  ")
					return string(out), nil

				case "enqueue":
					tid := sanitizeBoardName(a.Task)
					if strings.TrimSpace(a.Task) == "" {
						return "", fmt.Errorf("task is required for enqueue")
					}
					for _, t := range st.Tasks {
						if t.Task == tid {
							return "", fmt.Errorf("task %q already exists", tid)
						}
					}
					prio := a.Priority
					if prio == 0 {
						prio = 50
					}
					area := strings.TrimSpace(a.Area)
					if area == "" {
						area = "general"
					}
					t := boardTask{
						Task: tid, Area: area, Branch: a.Branch, File: a.File, Note: a.Note,
						Priority: prio, Status: "pending", CreatedAt: now, UpdatedAt: now,
					}
					st.Tasks = append(st.Tasks, t)
					st.Events = append(st.Events, boardEvent{
						TS: now, Agent: agent, Room: area, Tag: "enqueue", Msg: "Queued " + tid,
					})
					if err := saveBoardState(path, st); err != nil {
						return "", err
					}
					out, _ := json.Marshal(t)
					return string(out), nil

				case "done", "fail":
					tid := sanitizeBoardName(a.Task)
					found := -1
					for i, t := range st.Tasks {
						if t.Task == tid {
							found = i
							break
						}
					}
					if found < 0 {
						return "", fmt.Errorf("task %q not found", tid)
					}
					if st.Tasks[found].Agent != "" && st.Tasks[found].Agent != agent {
						return "", fmt.Errorf("task %q is owned by %q, not %q", tid, st.Tasks[found].Agent, agent)
					}
					newStatus := "done"
					if action == "fail" {
						if a.Requeue {
							newStatus = "pending"
							st.Tasks[found].Agent = ""
						} else {
							newStatus = "failed"
						}
					}
					st.Tasks[found].Status = newStatus
					st.Tasks[found].UpdatedAt = now
					if a.PR != "" {
						st.Tasks[found].PR = strings.TrimPrefix(strings.TrimSpace(a.PR), "#")
					}
					if a.Note != "" {
						st.Tasks[found].Result = a.Note
					}
					st.Events = append(st.Events, boardEvent{
						TS: now, Agent: agent, Room: "general", Tag: newStatus,
						Msg: strings.ToUpper(newStatus) + " " + tid + " " + a.Note,
					})
					if err := saveBoardState(path, st); err != nil {
						return "", err
					}
					out, _ := json.Marshal(st.Tasks[found])
					return string(out), nil

				case "ping":
					var updated []string
					for i := range st.Tasks {
						if st.Tasks[i].Status == "claimed" && st.Tasks[i].Agent == agent {
							if a.Task == "" || st.Tasks[i].Task == sanitizeBoardName(a.Task) {
								st.Tasks[i].Heartbeat = now
								st.Tasks[i].UpdatedAt = now
								updated = append(updated, st.Tasks[i].Task)
							}
						}
					}
					if a.Note != "" {
						st.Events = append(st.Events, boardEvent{
							TS: now, Agent: agent, Room: "general", Tag: "ping", Msg: a.Note,
						})
					}
					if err := saveBoardState(path, st); err != nil {
						return "", err
					}
					out, _ := json.Marshal(map[string]any{"agent": agent, "updated": updated, "ts": now})
					return string(out), nil

				case "say":
					room := strings.TrimSpace(a.Room)
					if room == "" {
						room = "general"
					}
					ev := boardEvent{TS: now, Agent: agent, Room: room, Tag: "chat", To: a.To, Msg: a.Note}
					st.Events = append(st.Events, ev)
					if err := saveBoardState(path, st); err != nil {
						return "", err
					}
					out, _ := json.Marshal(ev)
					return string(out), nil

				case "reap":
					staleMin := a.StaleMin
					if staleMin <= 0 {
						staleMin = 45
					}
					cutoff := time.Now().UTC().Add(-time.Duration(staleMin) * time.Minute)
					var reaped []string
					for i := range st.Tasks {
						if st.Tasks[i].Status != "claimed" {
							continue
						}
						hbStr := st.Tasks[i].Heartbeat
						if hbStr == "" {
							hbStr = st.Tasks[i].UpdatedAt
						}
						hb, err := time.Parse(time.RFC3339, hbStr)
						if err != nil || !hb.Before(cutoff) {
							continue
						}
						prev := st.Tasks[i].Agent
						st.Tasks[i].Status = "pending"
						st.Tasks[i].Agent = ""
						st.Tasks[i].UpdatedAt = now
						st.Tasks[i].Result = fmt.Sprintf("reaped stale lock from %s", prev)
						reaped = append(reaped, st.Tasks[i].Task)
					}
					if len(reaped) > 0 {
						st.Events = append(st.Events, boardEvent{
							TS: now, Agent: agent, Room: "general", Tag: "reap",
							Msg: "Reaped stale tasks: " + strings.Join(reaped, ", "),
						})
						if err := saveBoardState(path, st); err != nil {
							return "", err
						}
					}
					out, _ := json.Marshal(map[string]any{"reaped": reaped, "stale_min": staleMin})
					return string(out), nil

				default:
					return "", fmt.Errorf("unknown board action %q", a.Action)
				}
			},
		},
	}
}
