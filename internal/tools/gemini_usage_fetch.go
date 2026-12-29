package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type rawCookieEntry struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain"`
}

var wizSNlM0eRe = regexp.MustCompile(`"SNlM0e":"([^"]+)"`)

// loadCookieHeader reads a JSON cookie file (either array of {name,value,domain}
// or flat {name:value} map) and formats a Cookie HTTP header value.
func loadCookieHeader(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", fmt.Errorf("cookie file is empty")
	}

	var pairs []string
	if strings.HasPrefix(trimmed, "[") {
		var entries []rawCookieEntry
		if err := json.Unmarshal(data, &entries); err != nil {
			return "", fmt.Errorf("parse cookie array: %w", err)
		}
		picked := make(map[string]string, len(entries))
		isGeminiHost := make(map[string]bool, len(entries))
		for _, e := range entries {
			if e.Name == "" || e.Value == "" {
				continue
			}
			dom := strings.ToLower(strings.TrimSpace(e.Domain))
			if dom != "" && dom != ".google.com" && dom != "google.com" && dom != "gemini.google.com" {
				continue
			}
			gem := dom == "gemini.google.com"
			if _, exists := picked[e.Name]; !exists || (gem && !isGeminiHost[e.Name]) {
				picked[e.Name] = e.Value
				isGeminiHost[e.Name] = gem
			}
		}
		for k, v := range picked {
			pairs = append(pairs, k+"="+v)
		}
	} else {
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			return "", fmt.Errorf("parse cookie map: %w", err)
		}
		for k, v := range m {
			if k != "" && v != "" {
				pairs = append(pairs, k+"="+v)
			}
		}
	}
	if len(pairs) == 0 {
		return "", fmt.Errorf("no valid google.com cookies found in file")
	}
	return strings.Join(pairs, "; "), nil
}

// fetchGeminiUsageViaCookies queries baseURL/usage (to obtain the SNlM0e `at` token)
// and POSTs to /_/BardChatUi/data/batchexecute?rpcids=VxUbXb using the full cookie jar.
// Never includes cookie values or tokens in returned errors.
func fetchGeminiUsageViaCookies(ctx context.Context, client *http.Client, baseURL, cookiePath string) (string, error) {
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

	// Step 1: GET /usage to extract the SNlM0e (`at`) XSRF token.
	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/usage", nil)
	if err != nil {
		return "", err
	}
	getReq.Header.Set("Cookie", cookieHeader)
	getReq.Header.Set("Referer", baseURL+"/app")
	getReq.Header.Set("User-Agent", "Mozilla/5.0")

	getResp, err := client.Do(getReq)
	if err != nil {
		return "", fmt.Errorf("fetch /usage failed: %w", err)
	}
	defer getResp.Body.Close()
	htmlBytes, err := io.ReadAll(io.LimitReader(getResp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read /usage body: %w", err)
	}
	if getResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET /usage returned HTTP %d", getResp.StatusCode)
	}

	var atToken string
	if m := wizSNlM0eRe.FindSubmatch(htmlBytes); len(m) == 2 {
		atToken = string(m[1])
	}

	// Step 2: POST batchexecute?rpcids=VxUbXb
	form := url.Values{}
	form.Set("f.req", `[[["VxUbXb","[]",null,"generic"]]]`)
	if atToken != "" {
		form.Set("at", atToken)
	}
	rpcURL := baseURL + "/_/BardChatUi/data/batchexecute?rpcids=VxUbXb"
	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, rpcURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	postReq.Header.Set("Cookie", cookieHeader)
	postReq.Header.Set("Origin", baseURL)
	postReq.Header.Set("Referer", baseURL+"/usage")
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	postReq.Header.Set("X-Same-Domain", "1")
	postReq.Header.Set("User-Agent", "Mozilla/5.0")

	postResp, err := client.Do(postReq)
	if err != nil {
		return "", fmt.Errorf("batchexecute VxUbXb failed: %w", err)
	}
	defer postResp.Body.Close()
	rpcBody, err := io.ReadAll(io.LimitReader(postResp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read VxUbXb body: %w", err)
	}
	if postResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("batchexecute VxUbXb returned HTTP %d", postResp.StatusCode)
	}
	return string(rpcBody), nil
}

// FetchAndReportGeminiQuota fetches VxUbXb usage for endpointID and updates pool.
// Never logs or returns cookie values.
func FetchAndReportGeminiQuota(ctx context.Context, client *http.Client, baseURL string, pool *AccountPool, endpointID, cookiePath string, now time.Time) (int64, bool, error) {
	body, err := fetchGeminiUsageViaCookies(ctx, client, baseURL, cookiePath)
	if err != nil {
		if pool != nil {
			pool.ReportFailure(endpointID, 2*time.Minute, err.Error(), now)
		}
		return 0, false, err
	}
	refillUnix, exhausted := parseVxUbXbRefill(body)
	if pool != nil {
		if exhausted {
			pool.ReportQuota(endpointID, 0, time.Unix(refillUnix, 0).UTC(), now)
		} else {
			pool.ReportQuota(endpointID, 100, time.Time{}, now)
		}
	}
	return refillUnix, exhausted, nil
}
