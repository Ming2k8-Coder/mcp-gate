package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (r *Registry) worktreeTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "git_worktree",
			Description: "List, create, or remove git worktrees with safe symlink handling (e.g. node_modules).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type": "string",
						"enum": []string{"list", "create", "remove"},
					},
					"path":         map[string]any{"type": "string"},
					"branch":       map[string]any{"type": "string"},
					"base":         map[string]any{"type": "string"},
					"symlink_dirs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"force":        map[string]any{"type": "boolean"},
				},
				"required": []string{"action"},
			},
			Write: true,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Action      string   `json:"action"`
					Path        string   `json:"path"`
					Branch      string   `json:"branch"`
					Base        string   `json:"base"`
					SymlinkDirs []string `json:"symlink_dirs"`
					Force       bool     `json:"force"`
				}](raw)
				if err != nil {
					return "", err
				}
				ws, err := r.workspaceOf(ctx)
				if err != nil {
					return "", err
				}
				switch strings.ToLower(strings.TrimSpace(a.Action)) {
				case "list":
					_, out, err := r.runGit(ctx, []string{"worktree", "list", "--porcelain"}, 15*time.Second)
					if err != nil {
						return "", err
					}
					return out, nil

				case "create":
					if strings.TrimSpace(a.Path) == "" {
						return "", fmt.Errorf("path is required for create")
					}
					branch := strings.TrimSpace(a.Branch)
					if branch == "" {
						return "", fmt.Errorf("branch is required for create")
					}
					if strings.HasPrefix(branch, "-") {
						return "", fmt.Errorf("invalid branch name %q: must not start with '-'", branch)
					}
					base := strings.TrimSpace(a.Base)
					if base == "" {
						base = "HEAD"
					}
					if strings.HasPrefix(base, "-") {
						return "", fmt.Errorf("invalid base ref %q: must not start with '-'", base)
					}
					wtPath := a.Path
					if !filepath.IsAbs(wtPath) {
						wtPath = filepath.Join(ws.Path, wtPath)
					}
					wtPath = filepath.Clean(wtPath)
					args := []string{"worktree", "add", "-b", branch, wtPath, base}
					code, out, err := r.runGit(ctx, args, 30*time.Second)
					if err != nil {
						return "", err
					}
					if code != 0 {
						return "", fmt.Errorf("git worktree add failed (exit %d): %s", code, out)
					}
					var linked []string
					for _, rel := range a.SymlinkDirs {
						rel = strings.TrimSpace(rel)
						if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
							continue
						}
						src := filepath.Join(ws.Path, rel)
						dst := filepath.Join(wtPath, rel)
						if _, err := os.Stat(src); err != nil {
							continue
						}
						if _, err := os.Lstat(dst); err == nil {
							continue
						}
						if err := os.Symlink(src, dst); err == nil {
							linked = append(linked, rel)
						}
					}
					res, _ := json.MarshalIndent(map[string]any{
						"action":   "create",
						"path":     wtPath,
						"branch":   a.Branch,
						"base":     base,
						"symlinks": linked,
					}, "", "  ")
					return string(res), nil

				case "remove":
					if strings.TrimSpace(a.Path) == "" {
						return "", fmt.Errorf("path is required for remove")
					}
					wtPath := a.Path
					if !filepath.IsAbs(wtPath) {
						wtPath = filepath.Join(ws.Path, wtPath)
					}
					removedLinks := unlinkTopLevelSymlinks(wtPath, a.SymlinkDirs)
					args := []string{"worktree", "remove"}
					if a.Force {
						args = append(args, "--force")
					}
					args = append(args, wtPath)
					code, out, err := r.runGit(ctx, args, 30*time.Second)
					if err != nil {
						return "", err
					}
					if code != 0 {
						return "", fmt.Errorf("git worktree remove failed (exit %d): %s", code, out)
					}
					res, _ := json.MarshalIndent(map[string]any{
						"action":           "remove",
						"path":             wtPath,
						"removed_symlinks": removedLinks,
					}, "", "  ")
					return string(res), nil

				default:
					return "", fmt.Errorf("unknown action %q (expected list, create, or remove)", a.Action)
				}
			},
		},
	}
}

// unlinkTopLevelSymlinks removes only symlinks (never real files/dirs) so git worktree remove
// succeeds cleanly when node_modules or similar caches were symlinked into the worktree.
func unlinkTopLevelSymlinks(wtPath string, targets []string) []string {
	if len(targets) == 0 {
		targets = []string{"node_modules"}
	}
	var removed []string
	for _, rel := range targets {
		rel = strings.TrimSpace(rel)
		if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
			continue
		}
		p := filepath.Join(wtPath, rel)
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(p); err == nil {
				removed = append(removed, rel)
			}
		}
	}
	return removed
}
