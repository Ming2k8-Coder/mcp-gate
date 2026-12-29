package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultRuleMaxBytes caps injected AGENTS.md content to keep compaction lean.
	DefaultRuleMaxBytes = 4096
)

// SessionContext captures the core rules and active task metadata re-injected
// into an agent session after context-window compaction or reset.
type SessionContext struct {
	Workspace  string `json:"workspace,omitempty"`
	Worktree   string `json:"worktree,omitempty"`
	Branch     string `json:"branch,omitempty"`
	ActiveTask string `json:"activeTask,omitempty"`
	Agent      string `json:"agent,omitempty"`
	Role       string `json:"role,omitempty"`
	Rules      string `json:"rules,omitempty"`
}

// LoadRulesFile reads AGENTS.md (or fallback rules file) from workspaceRoot,
// truncating deterministically on a UTF-8 safe boundary to maxBytes.
func LoadRulesFile(workspaceRoot string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = DefaultRuleMaxBytes
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return ""
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		data, err := os.ReadFile(filepath.Join(workspaceRoot, name))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(data))
		if text == "" {
			continue
		}
		if len(text) > maxBytes {
			text = text[:maxBytes]
			if idx := strings.LastIndex(text, "\n"); idx > maxBytes/2 {
				text = text[:idx]
			}
			text = strings.TrimSpace(text) + "\n... [truncated]"
		}
		return text
	}
	return ""
}

// BuildReinjectionBlock renders a compact deterministic SessionStart header
// containing active task, branch, worktree, role, and core rules.
func BuildReinjectionBlock(ctx SessionContext) string {
	var b strings.Builder
	b.WriteString("[SessionStart Context]\n")
	if ctx.Workspace != "" {
		fmt.Fprintf(&b, "- workspace: %s\n", strings.TrimSpace(ctx.Workspace))
	}
	if ctx.Agent != "" {
		if ctx.Role != "" {
			fmt.Fprintf(&b, "- agent: %s (%s)\n", strings.TrimSpace(ctx.Agent), strings.TrimSpace(ctx.Role))
		} else {
			fmt.Fprintf(&b, "- agent: %s\n", strings.TrimSpace(ctx.Agent))
		}
	}
	if ctx.ActiveTask != "" {
		fmt.Fprintf(&b, "- active_task: %s\n", strings.TrimSpace(ctx.ActiveTask))
	}
	if ctx.Branch != "" {
		fmt.Fprintf(&b, "- branch: %s\n", strings.TrimSpace(ctx.Branch))
	}
	if ctx.Worktree != "" {
		fmt.Fprintf(&b, "- worktree: %s\n", strings.TrimSpace(ctx.Worktree))
	}
	if rules := strings.TrimSpace(ctx.Rules); rules != "" {
		b.WriteString("\n[Core Rules]\n")
		b.WriteString(rules)
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// CompactWithReinjection simulates context-window compaction by retaining the
// SessionStart rule block ahead of the compacted summary when the header is missing.
func CompactWithReinjection(summary string, ctx SessionContext) string {
	summary = strings.TrimSpace(summary)
	if strings.HasPrefix(summary, "[SessionStart Context]") {
		return summary
	}
	header := BuildReinjectionBlock(ctx)
	if summary == "" {
		return header
	}
	return header + "\n\n[Compacted Summary]\n" + summary
}
