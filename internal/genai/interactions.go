package genai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultInteractionsBaseURL is the default endpoint prefix for the Gemini Interactions API.
const DefaultInteractionsBaseURL = "https://generativelanguage.googleapis.com"

// DefaultDeepResearchAgent is the default agent identifier for Deep Research routing.
const DefaultDeepResearchAgent = "deep-research-pro-preview-12-2025"

// InteractionRequest models a request to the Gemini Interactions API with optional
// Deep Research agent routing and server-side state chaining.
type InteractionRequest struct {
	Model                 string `json:"model,omitempty"`
	Agent                 string `json:"agent,omitempty"`
	Input                 string `json:"input"`
	PreviousInteractionID string `json:"previous_interaction_id,omitempty"`
	Store                 bool   `json:"store,omitempty"`
	Background            bool   `json:"background,omitempty"`
}

// InteractionResponse models a response returned by the Gemini Interactions API.
type InteractionResponse struct {
	ID     string `json:"id"`
	Status string `json:"status,omitempty"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// InteractionsClient calls the Gemini Interactions API using Go's standard HTTP client.
type InteractionsClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewInteractionsClient constructs a client for the Gemini Interactions API.
func NewInteractionsClient(baseURL, apiKey string, client *http.Client) *InteractionsClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultInteractionsBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &InteractionsClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		client:  client,
	}
}

// Create submits a new interaction (model or agent) to POST /v1beta/interactions.
func (c *InteractionsClient) Create(ctx context.Context, req InteractionRequest) (InteractionResponse, error) {
	if strings.TrimSpace(req.Input) == "" {
		return InteractionResponse{}, errors.New("interaction input is required")
	}
	if strings.TrimSpace(req.Model) == "" && strings.TrimSpace(req.Agent) == "" {
		return InteractionResponse{}, errors.New("either model or agent is required")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return InteractionResponse{}, err
	}
	return c.do(ctx, http.MethodPost, "/v1beta/interactions", bytes.NewReader(body))
}

// CreateDeepResearch routes prompt to the Deep Research agent with server-side state enabled.
func (c *InteractionsClient) CreateDeepResearch(ctx context.Context, prompt, previousID string) (InteractionResponse, error) {
	return c.Create(ctx, InteractionRequest{
		Agent:                 DefaultDeepResearchAgent,
		Input:                 prompt,
		PreviousInteractionID: strings.TrimSpace(previousID),
		Store:                 true,
		Background:            true,
	})
}

// Get fetches the status/output of an existing interaction via GET /v1beta/interactions/{id}.
func (c *InteractionsClient) Get(ctx context.Context, id string) (InteractionResponse, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return InteractionResponse{}, errors.New("interaction id is required")
	}
	return c.do(ctx, http.MethodGet, "/v1beta/interactions/"+url.PathEscape(id), http.NoBody)
}

func (c *InteractionsClient) do(ctx context.Context, method, path string, body io.Reader) (InteractionResponse, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return InteractionResponse{}, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("x-goog-api-key", c.apiKey)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return InteractionResponse{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return InteractionResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return InteractionResponse{}, fmt.Errorf("interactions API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out InteractionResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return InteractionResponse{}, fmt.Errorf("decode interaction response: %w", err)
	}
	return out, nil
}
