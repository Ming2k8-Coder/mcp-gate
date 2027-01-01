package adapters

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WizardClient identifies a supported AI coding client for auto-setup.
type WizardClient struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	RelPath string `json:"relPath"`
}

// SupportedWizardClients lists the 5 clients configured by the auto-setup wizard.
func SupportedWizardClients() []WizardClient {
	return []WizardClient{
		{ID: "claude-code", Label: "Claude Code", RelPath: ".mcp.json"},
		{ID: "cursor", Label: "Cursor", RelPath: filepath.Join(".cursor", "mcp.json")},
		{ID: "codex", Label: "Codex CLI", RelPath: filepath.Join(".codex", "mcp.json")},
		{ID: "gemini", Label: "Gemini CLI", RelPath: filepath.Join(".gemini", "settings.json")},
		{ID: "windsurf", Label: "Windsurf", RelPath: filepath.Join(".windsurf", "mcp.json")},
	}
}

// WizardResult summarizes what SetupAllClients wrote or skipped.
type WizardResult struct {
	Client  string `json:"client"`
	Path    string `json:"path"`
	Written bool   `json:"written"`
	Skipped bool   `json:"skipped"`
}

// RenderClientMCPConfig returns the formatted MCP JSON configuration for binary/profile.
func RenderClientMCPConfig(binary, profile string) ([]byte, error) {
	bin := strings.TrimSpace(binary)
	if bin == "" {
		bin = "swarm-gate"
	}
	prof := strings.TrimSpace(profile)
	if prof == "" {
		prof = "fast"
	}
	payload := map[string]any{
		"mcpServers": map[string]any{
			"swarm-gate": map[string]any{
				"command": bin,
				"args":    []string{"stdio", "--profile", prof},
			},
		},
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// SetupAllClients writes MCP config files for all supported clients under projectDir.
// Existing files are skipped unless force is true.
func SetupAllClients(projectDir, binary, profile string, force bool) ([]WizardResult, error) {
	if strings.TrimSpace(projectDir) == "" {
		return nil, fmt.Errorf("projectDir is required")
	}
	data, err := RenderClientMCPConfig(binary, profile)
	if err != nil {
		return nil, err
	}
	clients := SupportedWizardClients()
	results := make([]WizardResult, 0, len(clients))
	for _, c := range clients {
		dst := filepath.Join(projectDir, c.RelPath)
		res := WizardResult{Client: c.ID, Path: dst}
		if !force {
			if _, err := os.Stat(dst); err == nil {
				res.Skipped = true
				results = append(results, res)
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return results, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return results, err
		}
		res.Written = true
		results = append(results, res)
	}
	return results, nil
}
