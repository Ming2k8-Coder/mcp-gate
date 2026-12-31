package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client communicates with the core swarm-gate HTTP/JSON and SSE endpoints.
// It intentionally avoids importing any internal package from the root module.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// SwarmSnapshot holds parsed data returned by GET /api/swarm.
type SwarmSnapshot struct {
	Board     BoardSnapshot  `json:"board"`
	Worker    map[string]any `json:"worker"`
	FetchedAt time.Time      `json:"-"`
}

// BoardSnapshot mirrors the subset of board status displayed in the TUI.
type BoardSnapshot struct {
	Counts map[string]int `json:"counts"`
	Tasks  []BoardTask    `json:"tasks"`
	Who    []BoardWorker  `json:"who"`
	Inbox  []BoardEvent   `json:"inbox"`
}

// BoardTask represents a task entry in the board queue.
type BoardTask struct {
	Task     string `json:"task"`
	Area     string `json:"area"`
	Status   string `json:"status"`
	Agent    string `json:"agent"`
	Priority int    `json:"priority"`
	Note     string `json:"note"`
}

// BoardWorker represents an active worker on the board.
type BoardWorker struct {
	Agent  string `json:"agent"`
	Area   string `json:"area"`
	Task   string `json:"task"`
	Branch string `json:"branch"`
	AgeMin int    `json:"ageMin"`
}

// BoardEvent represents a recent inbox event on the board.
type BoardEvent struct {
	TS    string `json:"ts"`
	Agent string `json:"agent"`
	Room  string `json:"room"`
	Tag   string `json:"tag"`
	Msg   string `json:"msg"`
}

// StatusSnapshot holds a minimal subset of GET /api/status.
type StatusSnapshot struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Project string `json:"project"`
}

// NewClient creates a Client with sensible defaults.
func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   strings.TrimSpace(token),
		HTTP: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return req, nil
}

// FetchStatus queries GET /api/status.
func (c *Client) FetchStatus(ctx context.Context) (StatusSnapshot, error) {
	var out StatusSnapshot
	req, err := c.newRequest(ctx, http.MethodGet, "/api/status", nil)
	if err != nil {
		return out, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return out, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	return out, nil
}

// FetchSwarm queries GET /api/swarm.
func (c *Client) FetchSwarm(ctx context.Context) (SwarmSnapshot, error) {
	var out SwarmSnapshot
	req, err := c.newRequest(ctx, http.MethodGet, "/api/swarm", nil)
	if err != nil {
		return out, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return out, fmt.Errorf("swarm %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	out.FetchedAt = time.Now()
	return out, nil
}

// PostSwarmAction calls POST /api/swarm/action with the given target ("board" or "worker_pool").
func (c *Client) PostSwarmAction(ctx context.Context, target string, payload map[string]any) (string, error) {
	body, err := json.Marshal(map[string]any{
		"target":  target,
		"payload": payload,
	})
	if err != nil {
		return "", err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/api/swarm/action", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("action %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return strings.TrimSpace(string(raw)), nil
}

// StreamSSE connects to an SSE endpoint (for example /api/events or /mcp) and
// forwards each "data:" payload line to onEvent until ctx is cancelled or EOF.
func (c *Client) StreamSSE(ctx context.Context, path string, onEvent func(string)) error {
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	// Use a client without a short request timeout for long-lived streams.
	streamClient := &http.Client{}
	resp, err := streamClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("sse %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			trimmed := strings.TrimSpace(data)
			if trimmed != "" && onEvent != nil {
				onEvent(trimmed)
			}
		}
	}
	return scanner.Err()
}
