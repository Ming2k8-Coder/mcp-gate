package genai

import (
	"testing"

	"swarm-gate/internal/tools"
)

func TestConvertToolMetaToFunctionDeclaration(t *testing.T) {
	meta := tools.ToolMeta{
		Name:        "read_file",
		Description: "Read a file from the workspace",
		InputSchema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Relative file path",
				},
				"mode": map[string]any{
					"type": []any{"string", "null"},
					"enum": []any{"full", "head"},
				},
				"lines": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "integer"},
				},
			},
			"required": []any{"path"},
		},
	}

	fd, err := ConvertToolMetaToFunctionDeclaration(meta)
	if err != nil {
		t.Fatalf("ConvertToolMetaToFunctionDeclaration failed: %v", err)
	}
	if fd.Name != "read_file" || fd.Parameters == nil || fd.Parameters.Type != "object" {
		t.Fatalf("unexpected declaration: %+v", fd)
	}
	if len(fd.Parameters.Required) != 1 || fd.Parameters.Required[0] != "path" {
		t.Fatalf("unexpected required: %+v", fd.Parameters.Required)
	}
	mode := fd.Parameters.Properties["mode"]
	if mode == nil || mode.Type != "string" || len(mode.Enum) != 2 {
		t.Fatalf("unexpected mode property: %+v", mode)
	}
	lines := fd.Parameters.Properties["lines"]
	if lines == nil || lines.Type != "array" || lines.Items == nil || lines.Items.Type != "integer" {
		t.Fatalf("unexpected lines property: %+v", lines)
	}

	if _, err := ConvertToolMetaToFunctionDeclaration(tools.ToolMeta{}); err == nil {
		t.Fatal("expected error for empty tool name")
	}

	// Empty schema defaults to object.
	emptyFD, err := ConvertToolMetaToFunctionDeclaration(tools.ToolMeta{Name: "ping"})
	if err != nil || emptyFD.Parameters == nil || emptyFD.Parameters.Type != "object" {
		t.Fatalf("expected default object schema, got fd=%+v err=%v", emptyFD, err)
	}

	batch, err := ConvertToolMetasToFunctionDeclarations([]tools.ToolMeta{meta, {Name: "ping"}})
	if err != nil || len(batch) != 2 {
		t.Fatalf("expected 2 converted declarations, got len=%d err=%v", len(batch), err)
	}
}
