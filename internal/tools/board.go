package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"swarm-gate/internal/security"
)

func (r *Registry) boardTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "board",
			Description: "Multi-agent queue, rooms, health, skills, archive.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":           map[string]any{"type": "string"},
					"agent":            map[string]any{"type": "string"},
					"task":             map[string]any{"type": "string"},
					"area":             map[string]any{"type": "string"},
					"branch":           map[string]any{"type": "string"},
					"file":             map[string]any{"type": "string"},
					"note":             map[string]any{"type": "string"},
					"pr":               map[string]any{"type": "string"},
					"room":             map[string]any{"type": "string"},
					"to":               map[string]any{"type": "string"},
					"topic":            map[string]any{"type": "string"},
					"keep":             map[string]any{"type": "integer"},
					"priority":         map[string]any{"type": "integer"},
					"wait_sec":         map[string]any{"type": "integer"},
					"stale_min":        map[string]any{"type": "integer"},
					"requeue":          map[string]any{"type": "boolean"},
					"auto_next":        map[string]any{"type": "boolean"},
					"dry_run":          map[string]any{"type": "boolean"},
					"limit":            map[string]any{"type": "integer"},
					"require_evidence": map[string]any{"type": "boolean"},
					"evidence":         map[string]any{"type": "object"},
					"commit_sha":       map[string]any{"type": "string"},
					"check_name":       map[string]any{"type": "string"},
					"exit_code":        map[string]any{"type": "integer"},
					"output_hash":      map[string]any{"type": "string"},
					"output_bytes":     map[string]any{"type": "integer"},
					"diff_stats":       map[string]any{"type": "string"},
					"criteria": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"text":     map[string]any{"type": "string"},
								"pass":     map[string]any{"type": "boolean"},
								"evidence": map[string]any{"type": "string"},
							},
							"required": []string{"text"},
						},
					},
				},
				"required": []string{"action"},
			},
			Write: false,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Action          string           `json:"action"`
					Agent           string           `json:"agent"`
					Task            string           `json:"task"`
					Area            string           `json:"area"`
					Branch          string           `json:"branch"`
					File            string           `json:"file"`
					Note            string           `json:"note"`
					PR              string           `json:"pr"`
					Room            string           `json:"room"`
					To              string           `json:"to"`
					Topic           string           `json:"topic"`
					Keep            int              `json:"keep"`
					Priority        int              `json:"priority"`
					WaitSec         int              `json:"wait_sec"`
					StaleMin        int              `json:"stale_min"`
					Requeue         bool             `json:"requeue"`
					AutoNext        bool             `json:"auto_next"`
					DryRun          bool             `json:"dry_run"`
					Limit           int              `json:"limit"`
					RequireEvidence bool             `json:"require_evidence"`
					Evidence        *boardEvidence   `json:"evidence"`
					CommitSHA       string           `json:"commit_sha"`
					CheckName       string           `json:"check_name"`
					ExitCode        *int             `json:"exit_code"`
					OutputHash      string           `json:"output_hash"`
					OutputBytes     int64            `json:"output_bytes"`
					DiffStats       string           `json:"diff_stats"`
					Criteria        []boardCriterion `json:"criteria"`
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
				if id, ok := security.AgentIdentityFromContext(ctx); ok {
					if agent != "" && agent != id.ID && !strings.EqualFold(id.Role, "leader") && action != "status" && action != "health" {
						return "", fmt.Errorf("agent token %q cannot impersonate %q", id.ID, agent)
					}
					if agent == "" {
						agent = id.ID
					}
				} else if agent == "" {
					agent = "agent"
				}

				if action == "next" {
					waitSec := a.WaitSec
					if waitSec < 0 {
						waitSec = 0
					}
					if waitSec > 60 {
						waitSec = 60
					}
					deadline := time.Now().Add(time.Duration(waitSec) * time.Second)
					area := strings.ToLower(strings.TrimSpace(a.Area))
					roleArea := inferBoardArea(agent)
					if area == "" || area == "auto" {
						area = roleArea
					} else if area == "all" && roleArea != "all" {
						// Enforce strict role->area routing for specialized workers.
						area = roleArea
					}
					for {
						var picked boardTask
						var found bool
						var branchLocked int
						if err := withBoardLock(path, func() error {
							st, err := loadBoardState(path)
							if err != nil {
								return err
							}
							var candidates []int
							for i, t := range st.Tasks {
								if t.Status == "pending" && (area == "all" || strings.EqualFold(t.Area, area)) {
									if findBranchConflict(st.Tasks, t.Branch, t.Task) != "" {
										branchLocked++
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
							resp := map[string]any{
								"status":     "empty",
								"area":       area,
								"waited_sec": waitSec,
							}
							if branchLocked > 0 {
								resp["branch_locked"] = branchLocked
							}
							out, _ := json.Marshal(resp)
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
						attachDiskFree(h, ws.Path)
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

					case "prune-done", "prune_done":
						keep := a.Keep
						if keep < 0 {
							keep = 0
						}
						doneTotal := countDoneTasks(st.Tasks)
						wouldPrune := 0
						if doneTotal > keep {
							wouldPrune = doneTotal - keep
						}
						if a.DryRun {
							out, _ := json.Marshal(map[string]any{
								"pruned":  wouldPrune,
								"kept":    keep,
								"dry_run": true,
								"archive": boardArchivePath(path),
							})
							result = string(out)
							return nil
						}
						remaining, archivedCount, err := archiveDoneTasks(path, st.Tasks, keep)
						if err != nil {
							return err
						}
						if archivedCount > 0 {
							st.Tasks = remaining
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: "general", Tag: "archive",
								Msg: fmt.Sprintf("Pruned %d done tasks (kept %d)", archivedCount, keep),
							})
							if err := saveBoardState(path, st); err != nil {
								return err
							}
						}
						out, _ := json.Marshal(map[string]any{
							"pruned":  archivedCount,
							"kept":    keep,
							"dry_run": false,
							"archive": boardArchivePath(path),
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
						criteria, err := initBoardCriteria(a.Criteria)
						if err != nil {
							return err
						}
						t := boardTask{
							Task: tid, Area: area, Branch: a.Branch, File: a.File, Note: a.Note,
							Priority: prio, Status: "pending", Criteria: criteria, CreatedAt: now, UpdatedAt: now,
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

					case "claim":
						tid := sanitizeBoardName(a.Task)
						if tid == "" {
							return fmt.Errorf("task is required for claim")
						}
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
						if conflict := findBranchConflict(st.Tasks, st.Tasks[found].Branch, st.Tasks[found].Task); conflict != "" {
							return fmt.Errorf("branch conflict with claimed task %q", conflict)
						}
						st.Tasks[found].Status = "claimed"
						st.Tasks[found].Agent = agent
						st.Tasks[found].UpdatedAt = now
						st.Tasks[found].Heartbeat = now
						if a.Note != "" {
							st.Tasks[found].Result = a.Note
						}
						room := st.Tasks[found].Area
						if room == "" {
							room = "general"
						}
						st.Events = append(st.Events, boardEvent{
							TS: now, Agent: agent, Room: room, Tag: "claim",
							Msg: "CLAIMED " + tid,
						})
						if err := saveBoardState(path, st); err != nil {
							return err
						}
						out, _ := json.Marshal(st.Tasks[found])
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
						if action == "done" {
							ev := a.Evidence
							if ev == nil && (a.CommitSHA != "" || a.CheckName != "" || a.ExitCode != nil || a.OutputHash != "" || a.OutputBytes != 0 || a.DiffStats != "") {
								ev = &boardEvidence{
									CommitSHA:   strings.TrimSpace(a.CommitSHA),
									CheckName:   strings.TrimSpace(a.CheckName),
									ExitCode:    a.ExitCode,
									OutputHash:  strings.TrimSpace(a.OutputHash),
									OutputBytes: a.OutputBytes,
									DiffStats:   strings.TrimSpace(a.DiffStats),
								}
							}
							strict := a.RequireEvidence || os.Getenv("SWARM_GATE_STRICT_EVIDENCE") == "1"
							if err := validateBoardEvidence(ev, strict); err != nil {
								return err
							}
							mergedCriteria, err := mergeBoardCriteria(st.Tasks[found].Criteria, a.Criteria)
							if err != nil {
								return err
							}
							if err := validateBoardCriteria(mergedCriteria, strict); err != nil {
								return err
							}
							if len(mergedCriteria) > 0 {
								st.Tasks[found].Criteria = mergedCriteria
							}
							if ev != nil {
								st.Tasks[found].Evidence = ev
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
						evMsg := strings.ToUpper(newStatus) + " " + tid + " " + a.Note
						if ev := st.Tasks[found].Evidence; ev != nil && ev.CommitSHA != "" {
							evMsg = strings.TrimSpace(evMsg) + fmt.Sprintf(" [sha=%s check=%s]", ev.CommitSHA, ev.CheckName)
						}
						st.Events = append(st.Events, boardEvent{
							TS: now, Agent: agent, Room: "general", Tag: newStatus,
							Msg: evMsg,
						})
						updatedTask := st.Tasks[found]
						if newStatus == "done" {
							if remaining, archivedCount, archErr := archiveDoneTasks(path, st.Tasks, defaultKeepDone); archErr == nil && archivedCount > 0 {
								st.Tasks = remaining
								st.Events = append(st.Events, boardEvent{
									TS: now, Agent: agent, Room: "general", Tag: "archive",
									Msg: fmt.Sprintf("Auto-archived %d done tasks (kept %d)", archivedCount, defaultKeepDone),
								})
							}
						}
						var nextTask *boardTask
						if newStatus == "done" && a.AutoNext {
							area := strings.ToLower(strings.TrimSpace(a.Area))
							roleArea := inferBoardArea(agent)
							if area == "" || area == "auto" || (area == "all" && roleArea != "all") {
								area = roleArea
							}
							var candidates []int
							for i, t := range st.Tasks {
								if t.Status == "pending" && (area == "all" || strings.EqualFold(t.Area, area)) {
									if findBranchConflict(st.Tasks, t.Branch, t.Task) != "" {
										continue
									}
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
									Msg: "AUTO-CLAIM " + st.Tasks[idx].Task,
								})
								nt := st.Tasks[idx]
								nextTask = &nt
							}
						}
						if err := saveBoardState(path, st); err != nil {
							return err
						}
						if nextTask != nil {
							b, _ := json.Marshal(updatedTask)
							var resp map[string]any
							_ = json.Unmarshal(b, &resp)
							resp["next_task"] = nextTask
							resp["loop_instruction"] = "Do NOT end your turn. Execute next_task immediately and call board done when finished."
							out, _ := json.Marshal(resp)
							result = string(out)
						} else {
							out, _ := json.Marshal(updatedTask)
							result = string(out)
						}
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

					case "retry-failed", "retry_failed":
						var retried []string
						for i := range st.Tasks {
							if st.Tasks[i].Status != "failed" {
								continue
							}
							st.Tasks[i].Status = "pending"
							st.Tasks[i].Agent = ""
							st.Tasks[i].UpdatedAt = now
							if a.Note != "" {
								st.Tasks[i].Result = a.Note
							}
							retried = append(retried, st.Tasks[i].Task)
						}
						if len(retried) > 0 {
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: "general", Tag: "retry",
								Msg: fmt.Sprintf("Bulk retried %d failed task(s)", len(retried)),
							})
							if err := saveBoardState(path, st); err != nil {
								return err
							}
						}
						out, _ := json.Marshal(map[string]any{"retried": len(retried), "tasks": retried})
						result = string(out)
						return nil

					case "purge-failed", "purge_failed":
						targetTID := sanitizeBoardName(a.Task)
						var purged []string
						kept := make([]boardTask, 0, len(st.Tasks))
						for _, t := range st.Tasks {
							if t.Status == "failed" && (targetTID == "" || t.Task == targetTID) {
								purged = append(purged, t.Task)
								continue
							}
							kept = append(kept, t)
						}
						if len(purged) > 0 {
							st.Tasks = kept
							st.Events = append(st.Events, boardEvent{
								TS: now, Agent: agent, Room: "general", Tag: "purge",
								Msg: fmt.Sprintf("Bulk purged %d failed task(s)", len(purged)),
							})
							if err := saveBoardState(path, st); err != nil {
								return err
							}
						}
						out, _ := json.Marshal(map[string]any{"purged": len(purged), "tasks": purged})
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
