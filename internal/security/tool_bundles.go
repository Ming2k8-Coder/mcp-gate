package security

import (
	"fmt"
	"slices"
	"strings"
)

// DefaultToolBundles defines named tool capability bundles for deny-by-default
// scoping on per-agent tokens.
var DefaultToolBundles = map[string][]string{
	"read": {
		"read_file",
		"read_slices",
		"list_directory",
		"get_file_info",
		"batch_search",
		"quick_outline",
		"list_workspaces",
		"list_skills",
		"read_skill",
		"probe_tools",
	},
	"write": {
		"apply_edits",
		"move_file",
		"delete_file",
		"patch_rollback",
	},
	"git": {
		"git_status",
		"git_diff",
		"git_commit_context",
		"git_commit",
		"git_worktree",
		"gh_pr",
	},
	"shell": {
		"execute_command",
		"run_checks",
		"manage_job",
	},
	"board": {
		"board",
		"worker_pool",
	},
	"network": {
		"fetch_url",
	},
}

// IsToolAllowedInBundles enforces deny-by-default access against bundle names
// (or explicit tool names). An empty bundle slice denies all tools.
func IsToolAllowedInBundles(bundles []string, toolName string) bool {
	tool := strings.TrimSpace(toolName)
	if tool == "" || len(bundles) == 0 {
		return false
	}
	for _, raw := range bundles {
		b := strings.ToLower(strings.TrimSpace(raw))
		if b == "" {
			continue
		}
		if b == "*" || b == strings.ToLower(tool) {
			return true
		}
		if members, ok := DefaultToolBundles[b]; ok && slices.Contains(members, tool) {
			return true
		}
	}
	return false
}

// AssertToolAllowedForAgent enforces deny-by-default tool-bundle scoping for id.
func AssertToolAllowedForAgent(id AgentIdentity, toolName string) error {
	if IsToolAllowedInBundles(id.AllowedBundles, toolName) {
		return nil
	}
	return fmt.Errorf("agent %q is denied tool %q by bundle scope %v", id.ID, toolName, id.AllowedBundles)
}
