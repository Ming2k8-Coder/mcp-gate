package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func extractWizField(html []byte, key string) string {
	re := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `":"([^"]+)"`)
	if m := re.FindSubmatch(html); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

func normalizeConvID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "c_") {
		return id
	}
	return "c_" + id
}

// SendGeminiMessage is the exported wrapper around sendGeminiMessage starting at
// the root of convID (empty responseID/choiceID). Use SendGeminiTurn to
// continue an existing conversation turn with full context.
func SendGeminiMessage(ctx context.Context, client *http.Client, baseURL, cookiePath, convID, prompt string) (string, error) {
	return sendGeminiTurn(ctx, client, baseURL, cookiePath, convID, "", "", prompt)
}

// SendGeminiTurn posts a prompt continuing from (convID, responseID, choiceID)
// so Gemini Web preserves conversation history and active context.
func SendGeminiTurn(ctx context.Context, client *http.Client, baseURL, cookiePath, convID, responseID, choiceID, prompt string) (string, error) {
	return sendGeminiTurn(ctx, client, baseURL, cookiePath, convID, responseID, choiceID, prompt)
}

func sendGeminiMessage(ctx context.Context, client *http.Client, baseURL, cookiePath, convID, prompt string) (string, error) {
	return sendGeminiTurn(ctx, client, baseURL, cookiePath, convID, "", "", prompt)
}

// sendGeminiTurn posts a prompt directly into a Gemini Web conversation via
// StreamGenerate using the scoped cookie jar from loadCookieHeader.
// Cookie values and XSRF tokens are never included in returned errors.
func sendGeminiTurn(ctx context.Context, client *http.Client, baseURL, cookiePath, convID, responseID, choiceID, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("prompt is required")
	}
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	if baseURL == "" {
		baseURL = "https://gemini.google.com"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	cookieHeader, err := loadCookieHeader(cookiePath)
	if err != nil {
		return "", err
	}

	// Step 1: GET /app to grab SNlM0e (at) and cfb2h (bl).
	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/app", nil)
	if err != nil {
		return "", err
	}
	getReq.Header.Set("Cookie", cookieHeader)
	getReq.Header.Set("User-Agent", "Mozilla/5.0")

	getResp, err := client.Do(getReq)
	if err != nil {
		return "", fmt.Errorf("GET /app failed: %w", err)
	}
	defer getResp.Body.Close()
	htmlBytes, err := io.ReadAll(io.LimitReader(getResp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read /app body: %w", err)
	}
	if getResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET /app returned HTTP %d", getResp.StatusCode)
	}

	atToken := extractWizField(htmlBytes, "SNlM0e")
	blParam := extractWizField(htmlBytes, "cfb2h")

	// Step 2: Build f.req targeting (convID, responseID, choiceID).
	cid := normalizeConvID(convID)
	rid := strings.TrimSpace(responseID)
	chid := strings.TrimSpace(choiceID)
	inner := []any{
		[]any{prompt, 0, nil, nil, nil, nil, 0},
		[]any{"en"},
		[]any{cid, rid, chid},
	}
	innerJSON, err := json.Marshal(inner)
	if err != nil {
		return "", err
	}
	outerJSON, err := json.Marshal([]any{nil, string(innerJSON)})
	if err != nil {
		return "", err
	}

	form := url.Values{}
	form.Set("f.req", string(outerJSON))
	if atToken != "" {
		form.Set("at", atToken)
	}

	q := url.Values{}
	q.Set("rt", "c")
	if blParam != "" {
		q.Set("bl", blParam)
	}
	endpoint := baseURL + "/_/BardChatUi/data/assistant.lamda.BardFrontendService/StreamGenerate?" + q.Encode()

	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	postReq.Header.Set("Cookie", cookieHeader)
	postReq.Header.Set("Origin", baseURL)
	postReq.Header.Set("Referer", baseURL+"/app")
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	postReq.Header.Set("X-Same-Domain", "1")
	postReq.Header.Set("User-Agent", "Mozilla/5.0")

	postResp, err := client.Do(postReq)
	if err != nil {
		return "", fmt.Errorf("StreamGenerate failed: %w", err)
	}
	defer postResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(postResp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read StreamGenerate body: %w", err)
	}
	if postResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("StreamGenerate returned HTTP %d", postResp.StatusCode)
	}
	return string(body), nil
}

// spawnGeminiAgent starts a new Gemini Web conversation (convID="") seeded with
// the role-specific onboarding prompt inferred from agentID.
func spawnGeminiAgent(ctx context.Context, client *http.Client, baseURL, cookiePath, agentID, taskNote string) (string, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return "", fmt.Errorf("agentID is required")
	}
	role := inferBoardRole(agentID)
	var b strings.Builder
	fmt.Fprintf(&b, "You are %s (role: %s). %s\n", agentID, role.Role, role.Summary)
	fmt.Fprintf(&b, "Use board { action: \"join\", agent: %q } then board { action: \"next\", agent: %q }.\n", agentID, agentID)
	if note := strings.TrimSpace(taskNote); note != "" {
		fmt.Fprintf(&b, "Task context: %s\n", note)
	}
	return sendGeminiTurn(ctx, client, baseURL, cookiePath, "", "", "", b.String())
}
