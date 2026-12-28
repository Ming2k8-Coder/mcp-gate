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
)

func checkpointDir(wsName string) (string, error) {
	bp, err := boardFilePath(wsName)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(bp), "checkpoints", sanitizeBoardName(wsName)), nil
}

func (r *Registry) sandboxPatchTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "patch_rollback",
			Description: "Git diff checkpoints & rollback.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":  map[string]any{"type": "string", "enum": []string{"snapshot", "list", "rollback"}},
					"id":      map[string]any{"type": "string"},
					"dry_run": map[string]any{"type": "boolean"},
				},
				"required": []string{"action"},
			},
			Write: true,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := decodeArgs[struct {
					Action string `json:"action"`
					ID     string `json:"id"`
					DryRun bool   `json:"dry_run"`
				}](raw)
				if err != nil {
					return "", err
				}
				ws, err := r.workspaceOf(ctx)
				if err != nil {
					return "", err
				}
				dir, err := checkpointDir(ws.Name)
				if err != nil {
					return "", err
				}
				switch strings.ToLower(strings.TrimSpace(a.Action)) {
				case "snapshot":
					code, diff, err := r.runGit(ctx, []string{"diff", "--no-ext-diff", "HEAD"}, 20*time.Second)
					if err != nil {
						return "", err
					}
					if code != 0 {
						return "", fmt.Errorf("git diff HEAD failed (exit %d): %s", code, diff)
					}
					if strings.TrimSpace(diff) == "" {
						out, _ := json.Marshal(map[string]any{"status": "clean", "message": "no uncommitted tracked changes"})
						return string(out), nil
					}
					id := sanitizeBoardName(a.ID)
					if strings.TrimSpace(a.ID) == "" {
						id = time.Now().UTC().Format("20060102-150405")
					}
					if err := os.MkdirAll(dir, 0o755); err != nil {
						return "", err
					}
					patchPath := filepath.Join(dir, id+".patch")
					if !strings.HasSuffix(diff, "\n") {
						diff += "\n"
					}
					if err := os.WriteFile(patchPath, []byte(diff), 0o644); err != nil {
						return "", err
					}
					out, _ := json.MarshalIndent(map[string]any{
						"status": "saved",
						"id":     id,
						"bytes":  len(diff),
						"path":   patchPath,
					}, "", "  ")
					return string(out), nil

				case "list":
					entries, err := os.ReadDir(dir)
					if err != nil {
						if os.IsNotExist(err) {
							return `{"checkpoints":[]}`, nil
						}
						return "", err
					}
					var items []map[string]any
					for _, e := range entries {
						if e.IsDir() || !strings.HasSuffix(e.Name(), ".patch") {
							continue
						}
						info, err := e.Info()
						if err != nil {
							continue
						}
						items = append(items, map[string]any{
							"id":      strings.TrimSuffix(e.Name(), ".patch"),
							"bytes":   info.Size(),
							"modTime": info.ModTime().UTC().Format(time.RFC3339),
						})
					}
					sort.Slice(items, func(i, j int) bool {
						return items[i]["id"].(string) > items[j]["id"].(string)
					})
					out, _ := json.MarshalIndent(map[string]any{"checkpoints": items}, "", "  ")
					return string(out), nil

				case "rollback":
					id := sanitizeBoardName(a.ID)
					if strings.TrimSpace(a.ID) == "" {
						return "", fmt.Errorf("id is required for rollback")
					}
					patchPath := filepath.Join(dir, id+".patch")
					if _, err := os.Stat(patchPath); err != nil {
						return "", fmt.Errorf("checkpoint %q not found", id)
					}
					args := []string{"apply", "-R", "--check", patchPath}
					code, checkOut, err := r.runGit(ctx, args, 20*time.Second)
					if err != nil {
						return "", err
					}
					if code != 0 {
						return "", fmt.Errorf("rollback check failed (exit %d): %s", code, checkOut)
					}
					if a.DryRun {
						out, _ := json.Marshal(map[string]any{"status": "check_ok", "id": id, "dry_run": true})
						return string(out), nil
					}
					code, applyOut, err := r.runGit(ctx, []string{"apply", "-R", patchPath}, 20*time.Second)
					if err != nil {
						return "", err
					}
					if code != 0 {
						return "", fmt.Errorf("rollback apply failed (exit %d): %s", code, applyOut)
					}
					out, _ := json.Marshal(map[string]any{"status": "rolled_back", "id": id})
					return string(out), nil

				default:
					return "", fmt.Errorf("unknown patch_rollback action %q", a.Action)
				}
			},
		},
	}
}
