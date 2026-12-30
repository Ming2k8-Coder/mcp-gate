package genai

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildStructuredAndFunctionCallingRequests(t *testing.T) {
	schema := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"status": {Type: "string", Enum: []string{"ok", "fail"}},
			"count":  {Type: "integer"},
		},
		Required: []string{"status"},
	}

	req, err := BuildStructuredRequest("summarize task", schema)
	if err != nil {
		t.Fatalf("BuildStructuredRequest failed: %v", err)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, `"responseMimeType":"application/json"`) || !strings.Contains(s, `"responseSchema"`) {
		t.Fatalf("missing structured output fields in JSON: %s", s)
	}

	fcReq, err := BuildFunctionCallingRequest("check tests", []FunctionDeclaration{
		{
			Name:        "run_checks",
			Description: "Run verification commands",
			Parameters: &Schema{
				Type:       "object",
				Properties: map[string]*Schema{"command": {Type: "string"}},
				Required:   []string{"command"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildFunctionCallingRequest failed: %v", err)
	}
	fcRaw, err := json.Marshal(fcReq)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fcRaw), `"functionDeclarations"`) || !strings.Contains(string(fcRaw), `"run_checks"`) {
		t.Fatalf("missing functionDeclarations in JSON: %s", string(fcRaw))
	}
}

func TestParseFunctionCalls(t *testing.T) {
	body := []byte(`{
		"candidates": [{
			"content": {
				"role": "model",
				"parts": [
					{"text": "Running checks now."},
					{"functionCall": {"name": "run_checks", "args": {"command": "go test ./..."}}},
					{"functionCall": {"name": "board", "args": {"action": "status"}}}
				]
			}
		}]
	}`)
	calls, err := ParseFunctionCalls(body)
	if err != nil {
		t.Fatalf("ParseFunctionCalls failed: %v", err)
	}
	if len(calls) != 2 || calls[0].Name != "run_checks" || calls[1].Name != "board" {
		t.Fatalf("unexpected calls: %+v", calls)
	}
	if calls[0].Args["command"] != "go test ./..." {
		t.Fatalf("unexpected args: %+v", calls[0].Args)
	}
}

func TestValidateStructuredOutput(t *testing.T) {
	schema := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"status": {Type: "string", Enum: []string{"ok", "fail"}},
			"count":  {Type: "integer"},
			"items": {
				Type:  "array",
				Items: &Schema{Type: "string"},
			},
		},
		Required: []string{"status", "count"},
	}

	if err := ValidateStructuredOutput([]byte(`{"status":"ok","count":3,"items":["a","b"]}`), schema); err != nil {
		t.Fatalf("expected valid output, got: %v", err)
	}
	if err := ValidateStructuredOutput([]byte(`{"status":"ok"}`), schema); err == nil {
		t.Fatal("expected error for missing required field")
	}
	if err := ValidateStructuredOutput([]byte(`{"status":"unknown","count":1}`), schema); err == nil {
		t.Fatal("expected error for invalid enum")
	}
	if err := ValidateStructuredOutput([]byte(`{"status":"ok","count":1.5}`), schema); err == nil {
		t.Fatal("expected error for non-integer count")
	}
	if err := ValidateStructuredOutput([]byte(`{"status":"ok","count":1,"items":[123]}`), schema); err == nil {
		t.Fatal("expected error for wrong array item type")
	}
}
