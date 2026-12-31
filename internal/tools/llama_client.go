package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"swarm-gate/internal/security"
)

// ErrNoIdleSlot is returned when all llama-server slots are currently processing.
var ErrNoIdleSlot = errors.New("llama-server: no idle slot available")

// LlamaClient is a zero-dependency pure-Go HTTP client for llama.cpp's llama-server.
type LlamaClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// NewLlamaClient creates a LlamaClient targeting baseURL (defaults to http://127.0.0.1:8080).
func NewLlamaClient(baseURL, apiKey string, httpClient *http.Client) *LlamaClient {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	trimmedKey := strings.TrimSpace(apiKey)
	if httpClient == nil {
		upstreamAuth := ""
		if trimmedKey != "" {
			upstreamAuth = "Bearer " + trimmedKey
		}
		httpClient = &http.Client{
			Timeout:   30 * time.Second,
			Transport: &security.CredentialBrokerTransport{UpstreamAuth: upstreamAuth},
		}
	}
	return &LlamaClient{
		BaseURL: base,
		APIKey:  trimmedKey,
		HTTP:    httpClient,
	}
}

// LlamaHealth represents the response of GET /health.
type LlamaHealth struct {
	Status string `json:"status"`
	Ready  bool   `json:"ready"`
}

// LlamaSlot represents a slot returned by GET /slots.
type LlamaSlot struct {
	ID           int    `json:"id"`
	IDTask       int    `json:"id_task,omitempty"`
	State        int    `json:"state,omitempty"`
	IsProcessing bool   `json:"is_processing"`
	NCTX         int    `json:"n_ctx,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
}

// LlamaToolDef describes an OpenAI-compatible function tool (for --jinja).
type LlamaToolDef struct {
	Type     string           `json:"type"` // "function"
	Function LlamaFunctionDef `json:"function"`
}

// LlamaFunctionDef describes a callable function schema.
type LlamaFunctionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// LlamaToolCall represents a tool call emitted by the model.
type LlamaToolCall struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// LlamaMessage represents a chat message in /v1/chat/completions.
type LlamaMessage struct {
	Role       string          `json:"role"`
	Content    string          `json:"content,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  []LlamaToolCall `json:"tool_calls,omitempty"`
}

// LlamaResponseFormat configures structured output (json_schema / GBNF).
type LlamaResponseFormat struct {
	Type       string           `json:"type"` // "json_schema" | "json_object"
	JSONSchema *LlamaJSONSchema `json:"json_schema,omitempty"`
}

// LlamaJSONSchema wraps a JSON Schema payload for llama-server GBNF enforcement.
type LlamaJSONSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict,omitempty"`
	Schema map[string]any `json:"schema"`
}

// LlamaChatRequest is the request payload for POST /v1/chat/completions.
type LlamaChatRequest struct {
	Model          string               `json:"model,omitempty"`
	Messages       []LlamaMessage       `json:"messages"`
	Tools          []LlamaToolDef       `json:"tools,omitempty"`
	ToolChoice     any                  `json:"tool_choice,omitempty"`
	ResponseFormat *LlamaResponseFormat `json:"response_format,omitempty"`
	Temperature    *float64             `json:"temperature,omitempty"`
	MaxTokens      int                  `json:"max_tokens,omitempty"`
	IDSlot         *int                 `json:"id_slot,omitempty"`
	Stream         bool                 `json:"stream,omitempty"`
}

// LlamaChatResponse is the subset of POST /v1/chat/completions response.
type LlamaChatResponse struct {
	ID      string `json:"id,omitempty"`
	Model   string `json:"model,omitempty"`
	Choices []struct {
		Index        int          `json:"index"`
		FinishReason string       `json:"finish_reason,omitempty"`
		Message      LlamaMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage,omitempty"`
}

func (c *LlamaClient) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	return req, nil
}

// Health calls GET /health and reports whether llama-server is ready.
func (c *LlamaClient) Health(ctx context.Context) (LlamaHealth, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return LlamaHealth{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return LlamaHealth{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out LlamaHealth
	_ = json.Unmarshal(raw, &out)
	out.Ready = resp.StatusCode == http.StatusOK && (out.Status == "" || strings.EqualFold(out.Status, "ok"))
	if resp.StatusCode >= 500 {
		return out, fmt.Errorf("llama-server health %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return out, nil
}

// Slots calls GET /slots and returns all configured slots.
func (c *LlamaClient) Slots(ctx context.Context) ([]LlamaSlot, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/slots", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("llama-server slots %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var slots []LlamaSlot
	if err := json.Unmarshal(raw, &slots); err != nil {
		return nil, fmt.Errorf("decode slots: %w", err)
	}
	return slots, nil
}

// FindIdleSlot inspects GET /slots and returns the first idle slot.
func (c *LlamaClient) FindIdleSlot(ctx context.Context) (LlamaSlot, error) {
	slots, err := c.Slots(ctx)
	if err != nil {
		return LlamaSlot{}, err
	}
	for _, s := range slots {
		if !s.IsProcessing {
			return s, nil
		}
	}
	return LlamaSlot{}, ErrNoIdleSlot
}

// EraseSlot calls POST /slots/{id}?action=erase to reset a stuck slot.
func (c *LlamaClient) EraseSlot(ctx context.Context, slotID int) error {
	if slotID < 0 {
		return fmt.Errorf("invalid slot id %d", slotID)
	}
	path := fmt.Sprintf("/slots/%d?action=erase", slotID)
	req, err := c.newRequest(ctx, http.MethodPost, path, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("llama-server erase slot %d status %d: %s", slotID, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// ChatCompletions calls POST /v1/chat/completions supporting tools/tool_calls and json_schema.
func (c *LlamaClient) ChatCompletions(ctx context.Context, reqBody LlamaChatRequest) (LlamaChatResponse, error) {
	var out LlamaChatResponse
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return out, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return out, err
	}
	if resp.StatusCode >= 300 {
		return out, fmt.Errorf("llama-server chat %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("decode chat response: %w", err)
	}
	return out, nil
}

// Dispatch detects an idle slot first via FindIdleSlot, pins req.IDSlot to it,
// and dispatches POST /v1/chat/completions.
func (c *LlamaClient) Dispatch(ctx context.Context, reqBody LlamaChatRequest) (LlamaChatResponse, int, error) {
	slot, err := c.FindIdleSlot(ctx)
	if err != nil {
		return LlamaChatResponse{}, -1, err
	}
	id := slot.ID
	reqBody.IDSlot = &id
	resp, err := c.ChatCompletions(ctx, reqBody)
	return resp, id, err
}
