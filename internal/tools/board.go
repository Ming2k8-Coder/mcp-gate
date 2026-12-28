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
						"enum": []string{"status", "join", "inbox", "who", "health", "skills", "archive", "enqueue", "next", "done", "fail", "ping", "say", "reap"},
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
					"topic":     map[string]any{"type": "string"},
					"keep":      map[string]any{"type": "integer"},
					"priority":  map[string]any{"type": "integer"},
					"wait_sec":  map[string]any{"type": "integer"},
					"stale_min": map[string]any{"type": "integer"},
					"requeue":   map[string]any{"type": "boolean"},
					"dry_run":   map[string]any{"type": "boolean"},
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
					Topic    string `json:"topic"`
					Keep     int    `json:"keep"`
					Priority int    `json:"priority"`
					WaitSec  int    `json:"wait_sec"`
					StaleMin int    `json:"stale_min"`
					Requeue  bool   `json:"requeue"`
					DryRun   bool   `json:"dry_run"`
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
						var picked boardTask
						var found bool
						if err := withBoardLock(path, func() error {
							st, err := loadBoardState(path)
							if err != nil {
								return err
							}
							var candidates []int
							for i, t := range st.Tasks {
								if t.Status == "pending" && (area == "all" || t.Area == area) {
									if findBranchConflict(st.Tasks, t.Branch, t.Task) != "" {
										continue
									}
									candidates = append(candidates, i)
								}
							}
							if len(candidates) == 0 {
								return nil
							}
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
								return err
							}
							picked = st.Tasks[idx]
							found = true
							return nil
						}); err != nil {
							return "", err
						}
						if found {
							out, _ := json.MarshalIndent(map[string]any{
								"status": "claimed",
								"task":   picked,
							}, "", "  ")
							return string(out), nil
						}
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

				var result string
				err = withBoardLock(path, func() error {
					st, err := loadBoardState(path)
					if err != nil {
						return err
					}

					switch action {
					case "status":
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
							"counts":    boardCounts(st.Tasks),
							"who":       buildBoardWho(st.Tasks),
							"tasks":     st.Tasks,
							"events":    events,
						}, "", "  ")
						result = string(out)
						return nil

					case "join":
						role := inferBoardRole(agent)
						room := strings.TrimSpace(a.Room)
						if room == "" {
							room = role.Room
						}
						st.Events = append(st.Events, boardEvent{
							TS: now, Agent: agent, Room: room, Tag: "join",
							Msg: fmt.Sprintf("%s joined (%s)", agent, role.Role),
						})
						if err := saveBoardState(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(map[string]any{
							"workspace": ws.Name,
							"agent":     agent,
							"role":      role,
							"counts":    boardCounts(st.Tasks),
							"who":       buildBoardWho(st.Tasks),
							"inbox":     filterBoardInbox(st.Events, agent, room, a.Limit),
						}, "", "  ")
						result = string(out)
						return nil

					case "inbox":
						role := inferBoardRole(agent)
						room := strings.TrimSpace(a.Room)
						if room == "" {
							room = role.Room
						}
						out, _ := json.MarshalIndent(map[string]any{
							"agent":  agent,
							"room":   room,
							"events": filterBoardInbox(st.Events, agent, room, a.Limit),
						}, "", "  ")
						result = string(out)
						return nil

					case "who":
						out, _ := json.MarshalIndent(map[string]any{
							"workspace": ws.Name,
							"active":    buildBoardWho(st.Tasks),
						}, "", "  ")
						result = string(out)
						return nil

					case "health":
						h := buildBoardHealth(st.Tasks, a.StaleMin)
						h["workspace"] = ws.Name
						out, _ := json.MarshalIndent(h, "", "  ")
						result = string(out)
						return nil

					case "skills":
						out, _ := json.MarshalIndent(map[string]any{
							"topic":  a.Topic,
							"skills": lookupBoardSkills(a.Topic),
						}, "", "  ")
						result = string(out)
						return nil

					case "archive":
						keep := a.Keep
						if keep <= 0 {
							keep = defaultKeepDone
						}
						remaining, archivedCount, err := archiveDoneTasks(path, st.Tasks, keep)
						if err != nil {
							return err
						}
						if archivedCount > 0 {
							st.Tasks = remaining
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: "general", Tag: "archive",
								Msg: fmt.Sprintf("Archived %d done tasks (kept %d)", archivedCount, keep),
							})
							if err := saveBoardState(path, st); err != nil {
								return err
							}
						}
						out, _ := json.Marshal(map[string]any{
							"archived": archivedCount,
							"kept":     keep,
							"archive":  boardArchivePath(path),
						})
						result = string(out)
						return nil

					case "enqueue":
						tid := sanitizeBoardName(a.Task)
						if strings.TrimSpace(a.Task) == "" {
							return fmt.Errorf("task is required for enqueue")
						}
						for _, t := range st.Tasks {
							if t.Task == tid {
								return fmt.Errorf("task %q already exists", tid)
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
							return err
						}
						out, _ := json.Marshal(t)
						result = string(out)
						return nil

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
							return fmt.Errorf("task %q not found", tid)
						}
						if st.Tasks[found].Agent != "" && st.Tasks[found].Agent != agent {
							return fmt.Errorf("task %q is owned by %q, not %q", tid, st.Tasks[found].Agent, agent)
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
							return err
						}
						out, _ := json.Marshal(st.Tasks[found])
						result = string(out)
						return nil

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
							return err
						}
						out, _ := json.Marshal(map[string]any{"agent": agent, "updated": updated, "ts": now})
						result = string(out)
						return nil

					case "say":
						room := strings.TrimSpace(a.Room)
						if room == "" {
							room = "general"
						}
						ev := boardEvent{TS: now, Agent: agent, Room: room, Tag: "chat", To: a.To, Msg: a.Note}
						st.Events = append(st.Events, ev)
						if err := saveBoardState(path, st); err != nil {
							return err
						}
						out, _ := json.Marshal(ev)
						result = string(out)
						return nil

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
							reaped = append(reaped, st.Tasks[i].Task)
							if a.DryRun {
								continue
							}
							prev := st.Tasks[i].Agent
							st.Tasks[i].Status = "pending"
							st.Tasks[i].Agent = ""
							st.Tasks[i].UpdatedAt = now
							st.Tasks[i].Result = fmt.Sprintf("reaped stale lock from %s", prev)
						}
						if !a.DryRun && len(reaped) > 0 {
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: "general", Tag: "reap",
								Msg: "Reaped stale tasks: " + strings.Join(reaped, ", "),
							})
							if err := saveBoardState(path, st); err != nil {
								return err
							}
						}
						out, _ := json.Marshal(map[string]any{"reaped": reaped, "stale_min": staleMin, "dry_run": a.DryRun})
						result = string(out)
						return nil

					default:
						return fmt.Errorf("unknown board action %q", a.Action)
					}
				})
				if err != nil {
					return "", err
				}
				return result, nil
			},
		},
	}
}
