package genai

import (
	"errors"
	"fmt"
	"strings"

	"swarm-gate/internal/tools"
)

// ConvertToolMetaToFunctionDeclaration converts an mcp-gate ToolMeta into a
// Gemini FunctionDeclaration suitable for generateContent tool calling.
func ConvertToolMetaToFunctionDeclaration(meta tools.ToolMeta) (FunctionDeclaration, error) {
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		return FunctionDeclaration{}, errors.New("tool meta name is required")
	}
	return FunctionDeclaration{
		Name:        name,
		Description: strings.TrimSpace(meta.Description),
		Parameters:  ConvertInputSchema(meta.InputSchema),
	}, nil
}

// ConvertToolMetasToFunctionDeclarations converts a slice of ToolMeta entries
// into Gemini FunctionDeclarations.
func ConvertToolMetasToFunctionDeclarations(metas []tools.ToolMeta) ([]FunctionDeclaration, error) {
	out := make([]FunctionDeclaration, 0, len(metas))
	for i, m := range metas {
		fd, err := ConvertToolMetaToFunctionDeclaration(m)
		if err != nil {
			return nil, fmt.Errorf("tool[%d]: %w", i, err)
		}
		out = append(out, fd)
	}
	return out, nil
}

// ConvertInputSchema recursively converts an MCP JSON Schema map into a Gemini
// Schema, keeping only supported OpenAPI 3.0 subset fields.
func ConvertInputSchema(raw map[string]any) *Schema {
	if len(raw) == 0 {
		return &Schema{Type: "object"}
	}
	s := &Schema{
		Type: extractSchemaType(raw["type"]),
	}
	if desc, ok := raw["description"].(string); ok {
		s.Description = desc
	}
	if props, ok := raw["properties"].(map[string]any); ok && len(props) > 0 {
		s.Properties = make(map[string]*Schema, len(props))
		for k, v := range props {
			if pm, ok := v.(map[string]any); ok {
				s.Properties[k] = ConvertInputSchema(pm)
			}
		}
		if s.Type == "" {
			s.Type = "object"
		}
	}
	if items, ok := raw["items"].(map[string]any); ok {
		s.Items = ConvertInputSchema(items)
		if s.Type == "" {
			s.Type = "array"
		}
	}
	s.Required = extractStringSlice(raw["required"])
	s.Enum = extractStringSlice(raw["enum"])
	if s.Type == "" {
		s.Type = "object"
	}
	return s
}

func extractSchemaType(v any) string {
	switch t := v.(type) {
	case string:
		return strings.ToLower(strings.TrimSpace(t))
	case []any:
		for _, elem := range t {
			if s, ok := elem.(string); ok {
				norm := strings.ToLower(strings.TrimSpace(s))
				if norm != "" && norm != "null" {
					return norm
				}
			}
		}
	case []string:
		for _, s := range t {
			norm := strings.ToLower(strings.TrimSpace(s))
			if norm != "" && norm != "null" {
				return norm
			}
		}
	}
	return ""
}

func extractStringSlice(v any) []string {
	switch arr := v.(type) {
	case []string:
		if len(arr) == 0 {
			return nil
		}
		out := make([]string, len(arr))
		copy(out, arr)
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			if s, ok := elem.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return nil
}
