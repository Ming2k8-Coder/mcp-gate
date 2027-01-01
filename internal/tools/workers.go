package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"swarm-gate/internal/security"
)

type workerSlot struct {
	ID            string `json:"id"`
	Role          string `json:"role"`
	Status        string `json:"status"` // idle | busy | cooldown | paused
	ReadOnly      bool   `json:"readOnly,omitempty"`
	CurrentTask   string `json:"currentTask,omitempty"`
	Calls         int64  `json:"calls"`
	Errors        int64  `json:"errors"`
	RespBytes     int64  `json:"respBytes"`
	LastSeenAt    string `json:"lastSeenAt,omitempty"`
	CooldownUntil string `json:"cooldownUntil,omitempty"`
	Note          string `json:"note,omitempty"`
}

type workerPoolState struct {
	Workers []workerSlot `json:"workers"`
}

func workerPoolFilePath(wsName string) (string, error) {
	bp, err := boardFilePath(wsName)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(bp), "workers-"+sanitizeBoardName(wsName)+".json"), nil
}

func loadWorkerPool(path string) (workerPoolState, error) {
	var st workerPoolState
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
		return st, fmt.Errorf("parse worker pool: %w", err)
	}
	return st, nil
}

func saveWorkerPool(path string, st workerPoolState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".workers-*.tmp")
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

func expireWorkerCooldowns(st *workerPoolState, now time.Time) bool {
	changed := false
	for i := range st.Workers {
		if st.Workers[i].Status != "cooldown" || st.Workers[i].CooldownUntil == "" {
			continue
		}
		until, err := time.Parse(time.RFC3339, st.Workers[i].CooldownUntil)
		if err == nil && !now.Before(until) {
			st.Workers[i].Status = "idle"
			st.Workers[i].CooldownUntil = ""
			changed = true
		}
	}
	return changed
}

func (r *Registry) workerPoolTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "worker_pool",
			Description: "Worker pool & cooldown.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":       map[string]any{"type": "string"},
					"worker":       map[string]any{"type": "string"},
					"role":         map[string]any{"type": "string"},
					"task":         map[string]any{"type": "string"},
					"read_only":    map[string]any{"type": "boolean"},
					"ok":           map[string]any{"type": "boolean"},
					"resp_bytes":   map[string]any{"type": "integer"},
					"cooldown_min": map[string]any{"type": "integer"},
					"note":         map[string]any{"type": "string"},
				},
				"required": []string{"action"},
			},
			Write: false,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Action      string `json:"action"`
					Worker      string `json:"worker"`
					Role        string `json:"role"`
					Task        string `json:"task"`
					ReadOnly    bool   `json:"read_only"`
					OK          *bool  `json:"ok"`
					RespBytes   int64  `json:"resp_bytes"`
					CooldownMin int    `json:"cooldown_min"`
					Note        string `json:"note"`
				}](raw)
				if err != nil {
					return "", err
				}
				ws, err := r.workspaceOf(ctx)
				if err != nil {
					return "", err
				}
				path, err := workerPoolFilePath(ws.Name)
				if err != nil {
					return "", err
				}
				action := strings.ToLower(strings.TrimSpace(a.Action))
				wid := strings.TrimSpace(a.Worker)
				if id, ok := security.AgentIdentityFromContext(ctx); ok {
					if wid != "" && wid != id.ID && !strings.EqualFold(id.Role, "leader") && action != "status" && action != "usage" && action != "list" {
						return "", fmt.Errorf("agent token %q cannot impersonate worker %q", id.ID, wid)
					}
					if wid == "" {
						wid = id.ID
					}
				}
				nowTime := time.Now().UTC()
				now := nowTime.Format(time.RFC3339)

				var result string
				err = withBoardLock(path, func() error {
					st, err := loadWorkerPool(path)
					if err != nil {
						return err
					}
					dirty := expireWorkerCooldowns(&st, nowTime)

					findIdx := func(id string) int {
						for i, w := range st.Workers {
							if w.ID == id {
								return i
							}
						}
						return -1
					}

					switch action {
					case "register":
						if wid == "" {
							return fmt.Errorf("worker id is required for register")
						}
						role := strings.TrimSpace(a.Role)
						if role == "" {
							role = inferBoardRole(wid).Role
						}
						idx := findIdx(wid)
						if idx >= 0 {
							st.Workers[idx].Role = role
							st.Workers[idx].ReadOnly = a.ReadOnly
							st.Workers[idx].Note = a.Note
						} else {
							st.Workers = append(st.Workers, workerSlot{
								ID:       wid,
								Role:     role,
								Status:   "idle",
								ReadOnly: a.ReadOnly,
								Note:     a.Note,
							})
						}
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(st.Workers[findIdx(wid)], "", "  ")
						result = string(out)
						return nil

					case "status":
						if dirty {
							if err := saveWorkerPool(path, st); err != nil {
								return err
							}
						}
						counts := map[string]int{"idle": 0, "busy": 0, "cooldown": 0, "paused": 0}
						for _, w := range st.Workers {
							counts[w.Status]++
						}
						out, _ := json.MarshalIndent(map[string]any{
							"workspace": ws.Name,
							"total":     len(st.Workers),
							"counts":    counts,
							"workers":   st.Workers,
						}, "", "  ")
						result = string(out)
						return nil

					case "list":
						if dirty {
							if err := saveWorkerPool(path, st); err != nil {
								return err
							}
						}
						out, _ := json.MarshalIndent(map[string]any{
							"workspace": ws.Name,
							"workers":   st.Workers,
						}, "", "  ")
						result = string(out)
						return nil

					case "usage":
						stats := r.Stats()
						var workers []workerSlot
						for _, w := range st.Workers {
							if wid == "" || w.ID == wid {
								workers = append(workers, w)
							}
						}
						out, _ := json.MarshalIndent(map[string]any{
							"workspace":      ws.Name,
							"totalCalls":     stats.TotalCalls,
							"totalErrors":    stats.TotalErrors,
							"totalRespBytes": stats.TotalResponseBytes,
							"totalTruncated": stats.TotalTruncated,
							"byTool":         stats.ByTool,
							"workers":        workers,
						}, "", "  ")
						result = string(out)
						return nil

					case "pick":
						roleFilter := strings.ToLower(strings.TrimSpace(a.Role))
						var candidates []int
						for i, w := range st.Workers {
							if w.Status != "idle" {
								continue
							}
							if roleFilter != "" && roleFilter != "all" && strings.ToLower(w.Role) != roleFilter {
								continue
							}
							candidates = append(candidates, i)
						}
						if len(candidates) == 0 {
							if dirty {
								_ = saveWorkerPool(path, st)
							}
							out, _ := json.Marshal(map[string]any{"status": "none_available", "role": roleFilter})
							result = string(out)
							return nil
						}
						sort.Slice(candidates, func(i, j int) bool {
							wi, wj := st.Workers[candidates[i]], st.Workers[candidates[j]]
							if wi.Calls != wj.Calls {
								return wi.Calls < wj.Calls
							}
							return wi.ID < wj.ID
						})
						idx := candidates[0]
						if a.Task != "" {
							st.Workers[idx].Status = "busy"
							st.Workers[idx].CurrentTask = a.Task
						}
						st.Workers[idx].LastSeenAt = now
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(map[string]any{
							"status": "picked",
							"worker": st.Workers[idx],
						}, "", "  ")
						result = string(out)
						return nil

					case "record":
						idx := findIdx(wid)
						if idx < 0 {
							return fmt.Errorf("worker %q not found", wid)
						}
						st.Workers[idx].Calls++
						if a.OK != nil && !*a.OK {
							st.Workers[idx].Errors++
						}
						if a.RespBytes > 0 {
							st.Workers[idx].RespBytes += a.RespBytes
						}
						st.Workers[idx].LastSeenAt = now
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.Marshal(st.Workers[idx])
						result = string(out)
						return nil

					case "cooldown":
						idx := findIdx(wid)
						if idx < 0 {
							return fmt.Errorf("worker %q not found", wid)
						}
						mins := a.CooldownMin
						if mins <= 0 {
							mins = 30
						}
						st.Workers[idx].Status = "cooldown"
						st.Workers[idx].CurrentTask = ""
						st.Workers[idx].CooldownUntil = nowTime.Add(time.Duration(mins) * time.Minute).Format(time.RFC3339)
						if a.Note != "" {
							st.Workers[idx].Note = a.Note
						}
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(st.Workers[idx], "", "  ")
						result = string(out)
						return nil

					case "pause":
						idx := findIdx(wid)
						if idx < 0 {
							return fmt.Errorf("worker %q not found", wid)
						}
						st.Workers[idx].Status = "paused"
						st.Workers[idx].CurrentTask = ""
						st.Workers[idx].CooldownUntil = ""
						if a.Note != "" {
							st.Workers[idx].Note = a.Note
						}
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(st.Workers[idx], "", "  ")
						result = string(out)
						return nil

					case "resume":
						idx := findIdx(wid)
						if idx < 0 {
							return fmt.Errorf("worker %q not found", wid)
						}
						st.Workers[idx].Status = "idle"
						st.Workers[idx].CurrentTask = ""
						st.Workers[idx].CooldownUntil = ""
						st.Workers[idx].LastSeenAt = now
						if a.Note != "" {
							st.Workers[idx].Note = a.Note
						}
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.MarshalIndent(st.Workers[idx], "", "  ")
						result = string(out)
						return nil

					case "remove":
						idx := findIdx(wid)
						if idx < 0 {
							return fmt.Errorf("worker %q not found", wid)
						}
						st.Workers = append(st.Workers[:idx], st.Workers[idx+1:]...)
						if err := saveWorkerPool(path, st); err != nil {
							return err
						}
						out, _ := json.Marshal(map[string]any{"removed": wid})
						result = string(out)
						return nil

					default:
						return fmt.Errorf("unknown worker_pool action %q", a.Action)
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
