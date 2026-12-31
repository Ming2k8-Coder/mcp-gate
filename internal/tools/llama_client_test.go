package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLlamaClientHealthSlotsEraseAndDispatch(t *testing.T) {
	var erasedPath string
	var gotChatReq LlamaChatRequest
	var gotAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		case r.Method == http.MethodGet && r.URL.Path == "/slots":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 0, "is_processing": true, "n_ctx": 4096},
				{"id": 1, "is_processing": false, "n_ctx": 4096},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/slots/0":
			erasedPath = r.URL.RequestURI()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&gotChatReq)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":    "chatcmpl-1",
				"model": "qwen2.5-coder",
				"choices": []map[string]any{
					{
						"index":         0,
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{
								{
									"id":   "call_1",
									"type": "function",
									"function": map[string]any{
										"name":      "board",
										"arguments": `{"action":"status"}`,
									},
								},
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewLlamaClient(srv.URL, "local-key", nil)

	health, err := c.Health(context.Background())
	if err != nil || !health.Ready {
		t.Fatalf("Health = %+v, err = %v", health, err)
	}
	if gotAuth != "Bearer local-key" {
		t.Fatalf("Authorization = %q, want Bearer local-key", gotAuth)
	}

	if err := c.EraseSlot(context.Background(), 0); err != nil {
		t.Fatalf("EraseSlot: %v", err)
	}
	if erasedPath != "/slots/0?action=erase" {
		t.Fatalf("erasedPath = %q, want /slots/0?action=erase", erasedPath)
	}

	resp, slotID, err := c.Dispatch(context.Background(), LlamaChatRequest{
		Messages: []LlamaMessage{{Role: "user", Content: "check board"}},
		Tools: []LlamaToolDef{{
			Type: "function",
			Function: LlamaFunctionDef{
				Name:       "board",
				Parameters: map[string]any{"type": "object"},
			},
		}},
		ResponseFormat: &LlamaResponseFormat{
			Type: "json_schema",
			JSONSchema: &LlamaJSONSchema{
				Name:   "reply",
				Strict: true,
				Schema: map[string]any{"type": "object"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if slotID != 1 || gotChatReq.IDSlot == nil || *gotChatReq.IDSlot != 1 {
		t.Fatalf("expected dispatch to idle slot 1, got slotID=%d req.IDSlot=%v", slotID, gotChatReq.IDSlot)
	}
	if len(resp.Choices) != 1 || len(resp.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("unexpected tool_calls response: %+v", resp)
	}
	if resp.Choices[0].Message.ToolCalls[0].Function.Name != "board" {
		t.Fatalf("unexpected tool name: %s", resp.Choices[0].Message.ToolCalls[0].Function.Name)
	}
}

func TestLlamaClientDispatchReturnsErrNoIdleSlot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slots" {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 0, "is_processing": true},
				{"id": 1, "is_processing": true},
			})
			return
		}
		t.Fatalf("unexpected call to %s when no slot idle", r.URL.Path)
	}))
	defer srv.Close()

	c := NewLlamaClient(srv.URL, "", nil)
	_, _, err := c.Dispatch(context.Background(), LlamaChatRequest{
		Messages: []LlamaMessage{{Role: "user", Content: "hi"}},
	})
	if !errors.Is(err, ErrNoIdleSlot) {
		t.Fatalf("expected ErrNoIdleSlot, got %v", err)
	}
}
