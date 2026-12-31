package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func (r *Registry) gateBoardTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "gate_board",
			Description: "Run gate-board CLI (task|finding|cov|status; --prio/--desc/--scope/--proof).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"args":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "CLI tokens (singular: task/finding)"},
					"agent": map[string]any{"type": "string", "description": "Required for writes"},
					"raw":   map[string]any{"type": "boolean"},
				},
				"required": []string{"args"},
			},
			Write: false,
			Run:   r.runGateBoard,
		},
	}
}

func buildGateBoardArgs(repoPath, agent string, raw bool, subArgs []string) ([]string, error) {
	if len(subArgs) == 0 {
		return nil, fmt.Errorf("args must not be empty")
	}
	for _, a := range subArgs {
		if strings.ContainsRune(a, 0) {
			return nil, fmt.Errorf("args must not contain NUL bytes")
		}
	}
	out := []string{"--repo", repoPath}
	if a := strings.TrimSpace(agent); a != "" {
		out = append(out, "--agent", a)
	}
	if !raw {
		out = append(out, "--json")
	}
	out = append(out, subArgs...)
	return out, nil
}

func (r *Registry) runGateBoard(ctx context.Context, raw json.RawMessage) (string, error) {
	ws, err := r.workspaceOf(ctx)
	if err != nil {
		return "", err
	}
	a, err := decodeArgs[struct {
		Args  []string `json:"args"`
		Agent string   `json:"agent"`
		Raw   bool     `json:"raw"`
	}](raw)
	if err != nil {
		return "", err
	}
	argv, err := buildGateBoardArgs(ws.Path, a.Agent, a.Raw, a.Args)
	if err != nil {
		return "", err
	}
	bin, err := exec.LookPath("gate-board")
	if err != nil {
		return "", fmt.Errorf("gate-board binary not found on PATH: %w", err)
	}

	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, argv...)
	cmd.Dir = ws.Path
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	out := strings.TrimSpace(stdout.String())
	errOut := strings.TrimSpace(stderr.String())
	if runErr != nil {
		return "", formatGateBoardError(runErr, a.Args, out, errOut)
	}
	if out == "" {
		return errOut, nil
	}
	return out, nil
}

func formatGateBoardError(runErr error, subArgs []string, out, errOut string) error {
	var parts []string
	if errOut != "" {
		parts = append(parts, errOut)
	}
	if out != "" && out != errOut {
		parts = append(parts, truncateRunes(out, 2000))
	}
	msg := strings.Join(parts, "\n")
	hint := gateBoardErrorHint(subArgs, msg)
	if msg != "" {
		return fmt.Errorf("gate-board failed: %w: %s%s", runErr, msg, hint)
	}
	return fmt.Errorf("gate-board failed: %w%s", runErr, hint)
}

func gateBoardErrorHint(subArgs []string, errMsg string) string {
	lower := strings.ToLower(errMsg)
	if strings.Contains(lower, "unknown task subcommand") && (strings.Contains(lower, `"done"`) || strings.Contains(lower, `"complete"`)) {
		return "\ntip: use [\"task\",\"close\",\"<task-id>\"] (or [\"task\",\"submit\",\"<task-id>\"] for audited tasks)"
	}
	if strings.Contains(lower, "gate_board_agent is required") || strings.Contains(lower, "--agent or gate_board_agent") {
		return "\ntip: pass \"agent\":\"<id>\" (e.g. \"agent\":\"coder-1\" or \"planner\") on mutating gate_board calls"
	}
	if strings.Contains(lower, "usage: task proof") || strings.Contains(lower, "run proof: exec:") {
		return "\ntip: task proof syntax is [\"task\",\"proof\",\"<task-id>\",\"--\",\"<cmd>\",\"<args...>\"]; do not pass task close/finish flags like --no-findings-verified to task proof"
	}
	if strings.Contains(lower, "executable proof required") {
		return "\ntip: pass --proof \"<cmd>\" when creating or record proof via [\"task\",\"proof\",\"<task-id>\",\"--\",\"<cmd>\",...] before closing"
	}
	if !strings.Contains(lower, "flag provided but not defined") && !strings.Contains(lower, "unknown command") {
		return ""
	}
	if len(subArgs) >= 2 && subArgs[0] == "task" && subArgs[1] == "create" {
		return "\ntip: task create flags are --kind, --prio (not --priority), --title, --desc (not --description), --scope, --dep, --proof, --no-audit"
	}
	if len(subArgs) >= 2 && subArgs[0] == "finding" && subArgs[1] == "resolve" {
		return "\ntip: finding resolve flags are --decision <confirm|reject|modify|defer>, --rationale <text>, [--as-human] <id>"
	}
	return "\ntip: valid commands are status, sync, task <create|split|lint|list|show|claim|release|proof|finish|link-finding|submit|close|archive|unarchive|block|unblock|hint>, finding <open|list|show|submit|resolve>, cov, review, rebuttal, review-pack, lease, serve, init"
}
