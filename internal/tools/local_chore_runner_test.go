package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateBoardMutation(t *testing.T) {
	valid := []BoardMutation{
		{Action: "enqueue", Task: "gh-72", Area: "local-llm", Priority: 1, Note: "chore runner"},
		{Action: "post", Note: "diff summary"},
		{Action: "reap", StaleMin: 30},
	}
	for _, m := range valid {
		if err := ValidateBoardMutation(m); err != nil {
			t.Fatalf("expected valid %+v, got err: %v", m, err)
		}
	}

	invalid := []BoardMutation{
		{Action: "drop_all"},
		{Action: "enqueue", Task: "", Area: "local-llm"},
		{Action: "enqueue", Task: "gh-1", Area: "unknown-area"},
		{Action: "enqueue", Task: "gh-1", Priority: 9},
		{Action: "post", Note: ""},
		{Action: "reap", StaleMin: 0},
		{Action: "post", Note: strings.Repeat("a", 2001)},
	}
	for _, m := range invalid {
		if err := ValidateBoardMutation(m); err == nil {
			t.Fatalf("expected error for invalid %+v, got nil", m)
		}
	}
}

func TestLocalChoreRunnerDryRunDefaultAndApply(t *testing.T) {
	var seenFormat map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenFormat, _ = body["response_format"].(map[string]any)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"content": `{"task":"gh-72","area":"local-llm","priority":1,"rationale":"background chore worker"}`,
				}},
			},
		})
	}))
	defer srv.Close()

	appliedCount := 0
	runner := NewLocalChoreRunner(LocalChoreConfig{
		BaseURL: srv.URL,
		Apply: func(ctx context.Context, mut BoardMutation) (string, error) {
			appliedCount++
			return "applied:" + mut.Task, nil
		},
	})

	// Default dry_run must be true and not call Apply.
	res, err := runner.ClassifyTask(context.Background(), "gh-72", "add chore runner", nil)
	if err != nil {
		t.Fatalf("ClassifyTask dry_run: %v", err)
	}
	if !res.DryRun || !res.Valid || res.Applied || appliedCount != 0 {
		t.Fatalf("unexpected dry_run result: %+v appliedCount=%d", res, appliedCount)
	}
	if seenFormat["type"] != "json_schema" {
		t.Fatalf("expected response_format.type=json_schema, got %v", seenFormat)
	}

	// Explicit dry_run=false applies the validated mutation.
	f := false
	res2, err := runner.ClassifyTask(context.Background(), "gh-72", "add chore runner", &f)
	if err != nil {
		t.Fatalf("ClassifyTask apply: %v", err)
	}
	if res2.DryRun || !res2.Applied || appliedCount != 1 || res2.ApplyRes != "applied:gh-72" {
		t.Fatalf("unexpected apply result: %+v appliedCount=%d", res2, appliedCount)
	}
}

func TestLocalChoreRunnerRejectsUnknownJSONFieldsAndInvalidArea(t *testing.T) {
	srvBadField := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"content": `{"task":"gh-72","area":"local-llm","priority":1,"rationale":"ok","extra":"boom"}`,
				}},
			},
		})
	}))
	defer srvBadField.Close()

	runner := NewLocalChoreRunner(LocalChoreConfig{BaseURL: srvBadField.URL})
	if _, err := runner.ClassifyTask(context.Background(), "gh-72", "test", nil); err == nil {
		t.Fatalf("expected error for unknown JSON field")
	}

	srvBadArea := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"content": `{"task":"gh-72","area":"nope","priority":1,"rationale":"bad"}`,
				}},
			},
		})
	}))
	defer srvBadArea.Close()

	runner2 := NewLocalChoreRunner(LocalChoreConfig{BaseURL: srvBadArea.URL})
	if _, err := runner2.ClassifyTask(context.Background(), "gh-72", "test", nil); err == nil {
		t.Fatalf("expected error for invalid area")
	}
}

func TestLocalChoreRunnerDiffSummaryAndReap(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		content := `{"ref":"PR-12","summary":"Added chore runner","risks":["none"]}`
		if calls == 2 {
			content = `{"stale_min":30,"candidates":["gh-99"],"rationale":"heartbeat expired"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": content}},
			},
		})
	}))
	defer srv.Close()

	runner := NewLocalChoreRunner(LocalChoreConfig{BaseURL: srv.URL})
	dres, err := runner.SummarizeDiff(context.Background(), "PR-12", "+foo", nil)
	if err != nil {
		t.Fatalf("SummarizeDiff: %v", err)
	}
	if !dres.Valid || !dres.DryRun || dres.Mutation.Tag != "diff-summary" {
		t.Fatalf("unexpected diff result: %+v", dres)
	}

	rres, err := runner.SuggestReap(context.Background(), []StaleWorkerCandidate{{Agent: "w9", Task: "gh-99", AgeMin: 45}}, 30, nil)
	if err != nil {
		t.Fatalf("SuggestReap: %v", err)
	}
	if !rres.Valid || !rres.DryRun || rres.Mutation.Action != "reap" || rres.Mutation.StaleMin != 30 {
		t.Fatalf("unexpected reap result: %+v", rres)
	}
}
