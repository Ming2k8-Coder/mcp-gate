package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

var defaultRolePrompts = map[string]string{
	"leader": "You are {agent} (leader) on workspace {workspace}. Use swarm-gate board(health/status/enqueue) to coordinate workers, resolve blockers, verify CI, and never duplicate active branches.",
	"fe":     "You are {agent} (fe/ui) on workspace {workspace}. Call board(next) for ui tasks, work in an isolated git_worktree, run frontend checks/tests/build, open one PR, report via board(done).",
	"be":     "You are {agent} (be/backend) on workspace {workspace}. Call board(next) for backend tasks, work in an isolated git_worktree, respect crate/module boundaries, run vet/clippy/tests, report via board(done).",
	"qa":     "You are {agent} (qa/ci) on workspace {workspace}. Check failing CI/review findings, fix only targeted regressions in an isolated worktree, post concise verdicts in #ci, report via board(done).",
	"rev":    "You are {agent} (rev/read-only) on workspace {workspace}. Audit PR diffs against repo standards and security rules without pushing code. Post concise checklists in #ci.",
	"feat":   "You are {agent} (feat) on workspace {workspace}. Deliver atomic feature PRs linked to issues, with tests and clear verification evidence. Report via board(done).",
	"perf":   "You are {agent} (perf) on workspace {workspace}. Run reproducible benchmarks before/after changes and post measured results on the PR.",
	"ops":    "You are {agent} (ops) on workspace {workspace}. Run board(health/reap), check disk headroom, clean orphan worktrees, and keep docs/status accurate.",
	"worker": "You are {agent} on workspace {workspace}. Call board(next), work in an isolated git_worktree, verify changes, and report via board(done).",
}

// DefaultRolePromptTemplates returns a copy of built-in role onboarding templates.
func DefaultRolePromptTemplates() map[string]string {
	out := make(map[string]string, len(defaultRolePrompts))
	for k, v := range defaultRolePrompts {
		out[k] = v
	}
	return out
}

// LoadRolePromptOverrides reads an optional JSON map of role -> template overrides.
func LoadRolePromptOverrides(path string) (map[string]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ov map[string]string
	if err := json.Unmarshal(data, &ov); err != nil {
		return nil, fmt.Errorf("parse role prompt overrides: %w", err)
	}
	return ov, nil
}

// RenderRoleOnboardPrompt renders a compact role-aware onboarding prompt for a spawned Gemini chat.
func RenderRoleOnboardPrompt(role, agentID, workspace string, overrides map[string]string) string {
	key := strings.ToLower(strings.TrimSpace(role))
	if key == "" {
		key = "worker"
	}
	tpl := ""
	if overrides != nil {
		tpl = strings.TrimSpace(overrides[key])
	}
	if tpl == "" {
		tpl = defaultRolePrompts[key]
	}
	if tpl == "" {
		tpl = defaultRolePrompts["worker"]
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = key + "-1"
	}
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		workspace = "default"
	}
	r := strings.NewReplacer(
		"{agent}", agentID,
		"{workspace}", workspace,
		"{role}", key,
	)
	return r.Replace(tpl)
}
