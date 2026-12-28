package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"mcp-gate/internal/config"
)

type ToolMeta struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

type ToolDef struct {
	Name        string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
	Write       bool
	Shell       bool
	OpenWorld   bool
	Run         func(ctx context.Context, raw json.RawMessage) (string, error)
}

type CallRecord struct {
	TS     string `json:"ts"`
	Tool   string `json:"tool"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"ms"`
	Detail string `json:"detail,omitempty"`
}

type StatsSnapshot struct {
	TotalCalls  int64        `json:"totalCalls"`
	TotalErrors int64        `json:"totalErrors"`
	RecentCalls []CallRecord `json:"recentCalls"`
}

type Registry struct {
	cfg   *config.State
	tools []ToolDef
	byKey map[string]ToolDef

	mu          sync.Mutex
	totalCalls  int64
	totalErrors int64
	recentCalls []CallRecord

	jobsMu sync.Mutex
	jobs   map[string]*Job
	jobSeq int
}

func NewRegistry(cfg *config.State) *Registry {
	r := &Registry{
		cfg:   cfg,
		byKey: make(map[string]ToolDef),
		jobs:  make(map[string]*Job),
	}
	r.registerAll()
	for _, t := range r.tools {
		r.byKey[t.Name] = t
	}
	return r
}

func (r *Registry) registerAll() {
	r.tools = append(r.tools, r.fileTools()...)
	r.tools = append(r.tools, r.searchTools()...)
	r.tools = append(r.tools, r.outlineTools()...)
	r.tools = append(r.tools, r.gitTools()...)
	r.tools = append(r.tools, r.shellTools()...)
	r.tools = append(r.tools, r.networkTools()...)
	r.tools = append(r.tools, r.miscTools()...)
}

func (r *Registry) List() []ToolMeta {
	snap := r.cfg.Snapshot()
	out := make([]ToolMeta, 0, len(r.tools))
	for _, t := range r.tools {
		if t.Name == "set_project" && !snap.SkipJail {
			continue
		}
		out = append(out, ToolMeta{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			Annotations: map[string]any{
				"readOnlyHint":    t.ReadOnly,
				"destructiveHint": !t.ReadOnly,
				"openWorldHint":   t.OpenWorld,
			},
		})
	}
	return out
}

func (r *Registry) Count() int {
	return len(r.tools)
}

func (r *Registry) Names() []string {
	out := make([]string, len(r.tools))
	for i, t := range r.tools {
		out[i] = t.Name
	}
	return out
}

func (r *Registry) Call(ctx context.Context, name string, rawArgs json.RawMessage) (string, error) {
	tool, ok := r.byKey[name]
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	snap := r.cfg.Snapshot()
	if name == "set_project" && !snap.SkipJail {
		return "", errors.New("set_project is disabled while folder jail is on; switch projects in the mcp-gate dashboard")
	}
	if tool.Write && snap.ReadOnly {
		return "", errors.New("server is in read-only mode")
	}
	if tool.Shell && !snap.ShellEnabled {
		return "", errors.New("shell is disabled (default). Ask the user to turn on Enable Shell in the mcp-gate dashboard")
	}

	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage(`{}`)
	}
	t0 := time.Now()
	res, err := tool.Run(ctx, rawArgs)
	ms := time.Since(t0).Milliseconds()
	detail := ""
	if err != nil {
		detail = truncateRunes(err.Error(), 160)
	}
	r.record(name, err == nil, ms, detail)
	return res, err
}

func (r *Registry) record(tool string, ok bool, ms int64, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.totalCalls++
	if !ok {
		r.totalErrors++
	}
	rec := CallRecord{
		TS:     time.Now().UTC().Format(time.RFC3339),
		Tool:   tool,
		OK:     ok,
		MS:     ms,
		Detail: detail,
	}
	r.recentCalls = append([]CallRecord{rec}, r.recentCalls...)
	if len(r.recentCalls) > 100 {
		r.recentCalls = r.recentCalls[:100]
	}
}

func (r *Registry) Stats() StatsSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make([]CallRecord, len(r.recentCalls))
	copy(cp, r.recentCalls)
	return StatsSnapshot{
		TotalCalls:  r.totalCalls,
		TotalErrors: r.totalErrors,
		RecentCalls: cp,
	}
}

func decodeArgs[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("invalid arguments: %w", err)
	}
	return v, nil
}

func truncateRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func truncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "\n... [truncated]"
}

func (r *Registry) StopAllJobs() {
	r.jobsMu.Lock()
	list := make([]*Job, 0, len(r.jobs))
	for _, j := range r.jobs {
		list = append(list, j)
	}
	r.jobsMu.Unlock()
	for _, j := range list {
		j.Stop()
	}
}

func (r *Registry) miscTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "get_current_project",
			Description: "Return the current project workspace folder.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			ReadOnly:    true,
			Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
				return r.cfg.GetProjectRoot(), nil
			},
		},
		{
			Name:        "set_project",
			Description: "Switch the active project folder (only available when folder jail is disabled).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
			Write: false,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Path string `json:"path"`
				}](raw)
				if err != nil {
					return "", err
				}
				p, err := r.cfg.SetProject(a.Path)
				if err != nil {
					return "", err
				}
				return "Project folder: " + p, nil
			},
		},
	}
}
