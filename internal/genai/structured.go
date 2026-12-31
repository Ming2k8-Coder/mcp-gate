package genai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Schema describes a subset of the Gemini responseSchema / function parameter
// OpenAPI 3.0 schema used by workers for Structured Outputs and Function Calling.
type Schema struct {
	Type        string             `json:"type"`
	Description string             `json:"description,omitempty"`
	Properties  map[string]*Schema `json:"properties,omitempty"`
	Items       *Schema            `json:"items,omitempty"`
	Required    []string           `json:"required,omitempty"`
	Enum        []string           `json:"enum,omitempty"`
}

// FunctionDeclaration describes a callable tool exposed to a GenAI worker.
type FunctionDeclaration struct {
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Parameters  *Schema `json:"parameters,omitempty"`
}

// ToolSpec wraps function declarations in the Gemini generateContent payload shape.
type ToolSpec struct {
	FunctionDeclarations []FunctionDeclaration `json:"functionDeclarations,omitempty"`
}

// FunctionCall represents a tool invocation returned by the model.
type FunctionCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

// FunctionResponse carries the result of executing a FunctionCall back to the model.
type FunctionResponse struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

// Part is one content part inside a Content message.
type Part struct {
	Text             string            `json:"text,omitempty"`
	FunctionCall     *FunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *FunctionResponse `json:"functionResponse,omitempty"`
}

// Content represents a single role turn in a Gemini generateContent request/response.
type Content struct {
	Role  string `json:"role,omitempty"`
	Parts []Part `json:"parts"`
}

// GenerationConfig configures structured output and sampling options.
type GenerationConfig struct {
	ResponseMIMEType string   `json:"responseMimeType,omitempty"`
	ResponseSchema   *Schema  `json:"responseSchema,omitempty"`
	Temperature      *float64 `json:"temperature,omitempty"`
	MaxOutputTokens  int      `json:"maxOutputTokens,omitempty"`
}

// Request models a Gemini generateContent request body.
type Request struct {
	Contents         []Content         `json:"contents"`
	Tools            []ToolSpec        `json:"tools,omitempty"`
	GenerationConfig *GenerationConfig `json:"generationConfig,omitempty"`
}

// BuildStructuredRequest creates a generateContent request configured to return
// JSON conforming to schema.
func BuildStructuredRequest(prompt string, schema *Schema) (Request, error) {
	if schema == nil {
		return Request{}, errors.New("response schema is required")
	}
	if strings.TrimSpace(schema.Type) == "" {
		return Request{}, errors.New("response schema type is required")
	}
	return Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: prompt}}},
		},
		GenerationConfig: &GenerationConfig{
			ResponseMIMEType: "application/json",
			ResponseSchema:   schema,
		},
	}, nil
}

// BuildFunctionCallingRequest creates a generateContent request exposing decls
// as callable functions for the worker model.
func BuildFunctionCallingRequest(prompt string, decls []FunctionDeclaration) (Request, error) {
	if len(decls) == 0 {
		return Request{}, errors.New("at least one function declaration is required")
	}
	for _, d := range decls {
		if strings.TrimSpace(d.Name) == "" {
			return Request{}, errors.New("function declaration name is required")
		}
	}
	return Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: prompt}}},
		},
		Tools: []ToolSpec{
			{FunctionDeclarations: slices.Clone(decls)},
		},
	}, nil
}

// ParseFunctionCalls extracts all functionCall parts from a Gemini
// generateContent JSON response.
func ParseFunctionCalls(respBody []byte) ([]FunctionCall, error) {
	var env struct {
		Candidates []struct {
			Content Content `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("decode genai response: %w", err)
	}
	var calls []FunctionCall
	for _, cand := range env.Candidates {
		for _, p := range cand.Content.Parts {
			if p.FunctionCall != nil && p.FunctionCall.Name != "" {
				calls = append(calls, *p.FunctionCall)
			}
		}
	}
	return calls, nil
}

// ValidateStructuredOutput verifies that raw JSON conforms to schema.
func ValidateStructuredOutput(raw []byte, schema *Schema) error {
	if schema == nil {
		return errors.New("schema is required")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return fmt.Errorf("invalid JSON output: %w", err)
	}
	return validateValue("$", val, schema)
}

func validateValue(path string, val any, schema *Schema) error {
	if schema == nil {
		return nil
	}
	t := strings.ToLower(strings.TrimSpace(schema.Type))
	switch t {
	case "object":
		m, ok := val.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected object, got %T", path, val)
		}
		for _, req := range schema.Required {
			if _, exists := m[req]; !exists {
				return fmt.Errorf("%s.%s: missing required field", path, req)
			}
		}
		for k, propSchema := range schema.Properties {
			if propVal, exists := m[k]; exists {
				if err := validateValue(path+"."+k, propVal, propSchema); err != nil {
					return err
				}
			}
		}
	case "array":
		arr, ok := val.([]any)
		if !ok {
			return fmt.Errorf("%s: expected array, got %T", path, val)
		}
		if schema.Items != nil {
			for i, item := range arr {
				if err := validateValue(fmt.Sprintf("%s[%d]", path, i), item, schema.Items); err != nil {
					return err
				}
			}
		}
	case "string":
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("%s: expected string, got %T", path, val)
		}
		if len(schema.Enum) > 0 && !slices.Contains(schema.Enum, s) {
			return fmt.Errorf("%s: value %q not in enum %v", path, s, schema.Enum)
		}
	case "boolean":
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("%s: expected boolean, got %T", path, val)
		}
	case "number":
		if _, ok := val.(json.Number); !ok {
			return fmt.Errorf("%s: expected number, got %T", path, val)
		}
	case "integer":
		n, ok := val.(json.Number)
		if !ok {
			return fmt.Errorf("%s: expected integer, got %T", path, val)
		}
		if _, err := n.Int64(); err != nil {
			return fmt.Errorf("%s: expected integer, got %s", path, n.String())
		}
	default:
		return fmt.Errorf("%s: unsupported schema type %q", path, schema.Type)
	}
	return nil
}
