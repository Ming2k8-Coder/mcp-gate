package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// FetchGeminiBatchRPC calls a read-only Gemini Web batchexecute RPC (such as
// "VxUbXb" for quota/refill timestamps or "MaZiqc" for unpinned chat lists)
// using scoped cookies and SNlM0e. Requires no BotGuard token.
// Never includes cookie values or tokens in returned errors.
func FetchGeminiBatchRPC(ctx context.Context, client *http.Client, baseURL, cookiePath, rpcID, payloadJSON string) (string, error) {
	if strings.TrimSpace(rpcID) == "" {
		return "", fmt.Errorf("rpcID is required")
	}
	if payloadJSON == "" {
		payloadJSON = "[]"
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	if baseURL == "" {
		baseURL = "https://gemini.google.com"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	cookieHeader, err := loadCookieHeader(cookiePath)
	if err != nil {
		return "", err
	}

	// Step 1: GET /app to obtain SNlM0e (at) XSRF token.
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

	// Step 2: POST batchexecute?rpcids=<rpcID>.
	fReq, err := json.Marshal([]any{[]any{[]any{rpcID, payloadJSON, nil, "generic"}}})
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("f.req", string(fReq))
	if atToken != "" {
		form.Set("at", atToken)
	}
	q := url.Values{}
	q.Set("rpcids", rpcID)
	q.Set("rt", "c")
	if blParam != "" {
		q.Set("bl", blParam)
	}
	endpoint := baseURL + "/_/BardChatUi/data/batchexecute?" + q.Encode()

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
		return "", fmt.Errorf("batchexecute %s failed: %w", rpcID, err)
	}
	defer postResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(postResp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read batchexecute %s body: %w", rpcID, err)
	}
	if postResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("batchexecute %s returned HTTP %d", rpcID, postResp.StatusCode)
	}
	return string(body), nil
}

// FetchGeminiChatList calls read-only MaZiqc to retrieve recent unpinned chats
// without requiring BotGuard or a browser.
func FetchGeminiChatList(ctx context.Context, client *http.Client, baseURL, cookiePath string, limit int) (string, error) {
	if limit <= 0 {
		limit = 30
	}
	payload := fmt.Sprintf("[%d,null,[0,null,1]]", limit)
	return FetchGeminiBatchRPC(ctx, client, baseURL, cookiePath, "MaZiqc", payload)
}

// FetchGeminiQuotaRaw calls read-only VxUbXb to retrieve quota/refill state
// without requiring BotGuard or a browser.
func FetchGeminiQuotaRaw(ctx context.Context, client *http.Client, baseURL, cookiePath string) (string, error) {
	return FetchGeminiBatchRPC(ctx, client, baseURL, cookiePath, "VxUbXb", "[]")
}
