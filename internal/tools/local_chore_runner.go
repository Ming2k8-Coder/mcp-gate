package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// ChoreKind identifies a lightweight background chore handled by a local llama.cpp worker.
type ChoreKind string

const (
	ChoreClassify    ChoreKind = "classify"
	ChoreDiffSummary ChoreKind = "diff_summary"
	ChoreReapSuggest ChoreKind = "reap_suggest"
	ChoreBoardUpdate ChoreKind = "board_update"
)

// BoardMutation is a strictly validated board mutation proposed by the local chore runner.
type BoardMutation struct {
	Action   string `json:"action"`
	Task     string `json:"task,omitempty"`
	Area     string `json:"area,omitempty"`
	Priority int    `json:"priority,omitempty"`
	Room     string `json:"room,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Note     string `json:"note,omitempty"`
	StaleMin int    `json:"stale_min,omitempty"`
	Agent    string `json:"agent,omitempty"`
}

var allowedChoreAreas = map[string]bool{
	"general":   true,
	"backend":   true,
	"frontend":  true,
	"tui":       true,
	"docs":      true,
	"security":  true,
	"k8s":       true,
	"local-llm": true,
	"genai":     true,
	"harness":   true,
	"board":     true,
	"infra":     true,
}

var allowedBoardMutationActions = map[string]bool{
	"enqueue": true,
	"post":    true,
	"reap":    true,
	"note":    true,
	"update":  true,
}

// ValidateBoardMutation strictly validates a board mutation against the chore JSON schema
// contract before any mutation may be applied to the board.
func ValidateBoardMutation(m BoardMutation) error {
	action := strings.TrimSpace(m.Action)
	if !allowedBoardMutationActions[action] {
		return fmt.Errorf("invalid board mutation action %q", m.Action)
	}
	if utf8.RuneCountInString(m.Note) > 2000 {
		return fmt.Errorf("board mutation note exceeds 2000 characters")
	}
	if m.Area != "" && !allowedChoreAreas[strings.TrimSpace(m.Area)] {
		return fmt.Errorf("invalid board mutation area %q", m.Area)
	}
	if m.Priority < 0 || m.Priority > 5 {
		return fmt.Errorf("board mutation priority %d out of range [0,5]", m.Priority)
	}
	switch action {
	case "enqueue", "update", "note":
		if strings.TrimSpace(m.Task) == "" {
			return fmt.Errorf("board mutation action %q requires task", action)
		}
	case "post":
		if strings.TrimSpace(m.Note) == "" {
			return fmt.Errorf("board mutation action \"post\" requires note")
		}
	case "reap":
		if m.StaleMin < 1 {
			return fmt.Errorf("board mutation action \"reap\" requires stale_min >= 1")
		}
	}
	return nil
}

// TaskClassification is the structured output of ChoreClassify.
type TaskClassification struct {
	Task      string `json:"task"`
	Area      string `json:"area"`
	Priority  int    `json:"priority"`
	Rationale string `json:"rationale"`
}

// DiffSummary is the structured output of ChoreDiffSummary.
type DiffSummary struct {
	Ref     string   `json:"ref"`
	Summary string   `json:"summary"`
	Risks   []string `json:"risks"`
}

// StaleWorkerCandidate describes a potentially stale worker lock.
type StaleWorkerCandidate struct {
	Agent  string `json:"agent"`
	Task   string `json:"task"`
	AgeMin int    `json:"age_min"`
}

// ReapSuggestion is the structured output of ChoreReapSuggest.
type ReapSuggestion struct {
	StaleMin   int      `json:"stale_min"`
	Candidates []string `json:"candidates"`
	Rationale  string   `json:"rationale"`
}

// ChoreResult reports validation and execution status for a local chore run.
type ChoreResult struct {
	Kind     ChoreKind      `json:"kind"`
	DryRun   bool           `json:"dry_run"`
	Valid    bool           `json:"valid"`
	Applied  bool           `json:"applied"`
	Mutation *BoardMutation `json:"mutation,omitempty"`
	Output   any            `json:"output,omitempty"`
	ApplyRes string         `json:"apply_result,omitempty"`
}

// ApplyBoardFunc applies a validated BoardMutation to the real board state.
type ApplyBoardFunc func(ctx context.Context, mut BoardMutation) (string, error)

// LocalChoreRunner executes lightweight swarm chores via a local llama.cpp server
// using strict JSON schema responses and dry_run=true by default.
type LocalChoreRunner struct {
	baseURL       string
	model         string
	agent         string
	client        *http.Client
	defaultDryRun bool
	apply         ApplyBoardFunc
}

// LocalChoreConfig configures a LocalChoreRunner.
type LocalChoreConfig struct {
	BaseURL       string
	Model         string
	Agent         string
	HTTPClient    *http.Client
	DefaultDryRun *bool // defaults to true when nil
	Apply         ApplyBoardFunc
}

// NewLocalChoreRunner constructs a LocalChoreRunner targeting a llama.cpp endpoint
// (e.g. http://127.0.0.1:8080). DefaultDryRun defaults to true.
func NewLocalChoreRunner(cfg LocalChoreConfig) *LocalChoreRunner {
	dryRun := true
	if cfg.DefaultDryRun != nil {
		dryRun = *cfg.DefaultDryRun
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	agent := strings.TrimSpace(cfg.Agent)
	if agent == "" {
		agent = "local-chore"
	}
	return &LocalChoreRunner{
		baseURL:       strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		model:         strings.TrimSpace(cfg.Model),
		agent:         agent,
		client:        client,
		defaultDryRun: dryRun,
		apply:         cfg.Apply,
	}
}

func (r *LocalChoreRunner) resolveDryRun(override *bool) bool {
	if override != nil {
		return *override
	}
	return r.defaultDryRun
}

// ExecuteMutation strictly validates mut against the schema and applies it only
// when dryRun resolves to false.
func (r *LocalChoreRunner) ExecuteMutation(ctx context.Context, kind ChoreKind, mut BoardMutation, dryRun *bool) (ChoreResult, error) {
	if strings.TrimSpace(mut.Agent) == "" {
		mut.Agent = r.agent
	}
	isDry := r.resolveDryRun(dryRun)
	res := ChoreResult{
		Kind:     kind,
		DryRun:   isDry,
		Mutation: &mut,
	}
	if err := ValidateBoardMutation(mut); err != nil {
		return res, err
	}
	res.Valid = true
	if isDry {
		return res, nil
	}
	if r.apply == nil {
		return res, fmt.Errorf("board apply callback not configured")
	}
	out, err := r.apply(ctx, mut)
	if err != nil {
		return res, err
	}
	res.Applied = true
	res.ApplyRes = out
	return res, nil
}

func (r *LocalChoreRunner) completeJSON(ctx context.Context, systemPrompt, userPrompt, schemaName string, schema map[string]any, dst any) error {
	if r.baseURL == "" {
		return fmt.Errorf("llama.cpp baseURL is required")
	}
	reqBody := map[string]any{
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0,
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   schemaName,
				"strict": true,
				"schema": schema,
			},
		},
	}
	if r.model != "" {
		reqBody["model"] = r.model
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("llama.cpp status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil {
		return fmt.Errorf("decode completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return fmt.Errorf("llama.cpp returned empty choices")
	}
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	dec := json.NewDecoder(strings.NewReader(content))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid json_schema response: %w", err)
	}
	return nil
}

// ClassifyTask asks the local LLM to classify area and priority, validates the
// resulting BoardMutation, and optionally applies it (default dry_run=true).
func (r *LocalChoreRunner) ClassifyTask(ctx context.Context, taskID, note string, dryRun *bool) (ChoreResult, error) {
	var out TaskClassification
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"task", "area", "priority", "rationale"},
		"properties": map[string]any{
			"task":      map[string]any{"type": "string"},
			"area":      map[string]any{"type": "string"},
			"priority":  map[string]any{"type": "integer", "minimum": 0, "maximum": 5},
			"rationale": map[string]any{"type": "string"},
		},
	}
	err := r.completeJSON(
		ctx,
		"Classify swarm-gate tasks into an allowed area and priority 1-5 as strict JSON.",
		fmt.Sprintf("Task: %s\nNote: %s", taskID, note),
		"task_classification",
		schema,
		&out,
	)
	if err != nil {
		return ChoreResult{Kind: ChoreClassify, DryRun: r.resolveDryRun(dryRun)}, err
	}
	if strings.TrimSpace(out.Task) == "" {
		out.Task = taskID
	}
	mut := BoardMutation{
		Action:   "update",
		Task:     out.Task,
		Area:     out.Area,
		Priority: out.Priority,
		Note:     out.Rationale,
		Agent:    r.agent,
	}
	res, err := r.ExecuteMutation(ctx, ChoreClassify, mut, dryRun)
	res.Output = out
	return res, err
}

// SummarizeDiff asks the local LLM to summarize a git diff/PR and optionally
// posts the summary to the board (default dry_run=true).
func (r *LocalChoreRunner) SummarizeDiff(ctx context.Context, ref, diff string, dryRun *bool) (ChoreResult, error) {
	var out DiffSummary
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"ref", "summary", "risks"},
		"properties": map[string]any{
			"ref":     map[string]any{"type": "string"},
			"summary": map[string]any{"type": "string"},
			"risks":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
	}
	err := r.completeJSON(
		ctx,
		"Summarize the provided git diff concisely with risks as strict JSON.",
		fmt.Sprintf("Ref: %s\nDiff:\n%s", ref, diff),
		"diff_summary",
		schema,
		&out,
	)
	if err != nil {
		return ChoreResult{Kind: ChoreDiffSummary, DryRun: r.resolveDryRun(dryRun)}, err
	}
	if strings.TrimSpace(out.Ref) == "" {
		out.Ref = ref
	}
	mut := BoardMutation{
		Action: "post",
		Room:   "general",
		Tag:    "diff-summary",
		Note:   fmt.Sprintf("[%s] %s", out.Ref, out.Summary),
		Agent:  r.agent,
	}
	res, err := r.ExecuteMutation(ctx, ChoreDiffSummary, mut, dryRun)
	res.Output = out
	return res, err
}

// SuggestReap analyzes active worker heartbeats and proposes a validated reap mutation
// (default dry_run=true).
func (r *LocalChoreRunner) SuggestReap(ctx context.Context, workers []StaleWorkerCandidate, staleMin int, dryRun *bool) (ChoreResult, error) {
	if staleMin < 1 {
		staleMin = 30
	}
	var out ReapSuggestion
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"stale_min", "candidates", "rationale"},
		"properties": map[string]any{
			"stale_min":  map[string]any{"type": "integer", "minimum": 1},
			"candidates": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"rationale":  map[string]any{"type": "string"},
		},
	}
	rawWorkers, _ := json.Marshal(workers)
	err := r.completeJSON(
		ctx,
		"Identify stale board locks exceeding stale_min and propose a reap action as strict JSON.",
		fmt.Sprintf("stale_min=%d\nworkers=%s", staleMin, string(rawWorkers)),
		"reap_suggestion",
		schema,
		&out,
	)
	if err != nil {
		return ChoreResult{Kind: ChoreReapSuggest, DryRun: r.resolveDryRun(dryRun)}, err
	}
	if out.StaleMin < 1 {
		out.StaleMin = staleMin
	}
	mut := BoardMutation{
		Action:   "reap",
		StaleMin: out.StaleMin,
		Note:     out.Rationale,
		Agent:    r.agent,
	}
	res, err := r.ExecuteMutation(ctx, ChoreReapSuggest, mut, dryRun)
	res.Output = out
	return res, err
}
