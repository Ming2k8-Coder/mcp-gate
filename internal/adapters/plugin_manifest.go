package adapters

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// PluginTool declares a single custom tool exposed by a stdio or HTTP sidecar plugin.
type PluginTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// PluginManifest describes a declarative sidecar plugin loaded from JSON.
type PluginManifest struct {
	Name      string       `json:"name"`
	Version   string       `json:"version,omitempty"`
	Transport string       `json:"transport"` // "stdio" or "http"
	Command   string       `json:"command,omitempty"`
	Args      []string     `json:"args,omitempty"`
	URL       string       `json:"url,omitempty"`
	Tools     []PluginTool `json:"tools"`
}

// LoadPluginManifest reads, parses, and validates a PluginManifest JSON file.
func LoadPluginManifest(path string) (PluginManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return PluginManifest{}, fmt.Errorf("read plugin manifest: %w", err)
	}
	return ParsePluginManifest(raw)
}

// ParsePluginManifest decodes and strictly validates a declarative plugin manifest.
func ParsePluginManifest(raw []byte) (PluginManifest, error) {
	var m PluginManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return PluginManifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return PluginManifest{}, err
	}
	return m, nil
}

// Validate enforces required metadata, transport rules, and unique tool names.
func (m PluginManifest) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("plugin manifest name is required")
	}
	switch strings.ToLower(strings.TrimSpace(m.Transport)) {
	case "stdio":
		if strings.TrimSpace(m.Command) == "" {
			return errors.New("stdio plugin requires non-empty command")
		}
	case "http":
		u, err := url.Parse(strings.TrimSpace(m.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("http plugin requires valid http/https URL (got %q)", m.URL)
		}
	default:
		return fmt.Errorf("unsupported plugin transport %q (expected stdio or http)", m.Transport)
	}
	if len(m.Tools) == 0 {
		return errors.New("plugin manifest must declare at least one tool")
	}
	seen := make(map[string]struct{}, len(m.Tools))
	for _, t := range m.Tools {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			return errors.New("plugin tool name is required")
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("duplicate plugin tool name %q", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}
