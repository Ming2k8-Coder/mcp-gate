package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// GeminiModelEntry describes one model returned by the otAQ7b catalog RPC.
type GeminiModelEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Tier        string `json:"tier,omitempty"`
	Description string `json:"description,omitempty"`
	Available   bool   `json:"available"`
}

// GeminiCapabilities summarizes ESY5D per-account feature flags and extensions.
type GeminiCapabilities struct {
	Flags      map[string]bool `json:"flags,omitempty"`
	Extensions []string        `json:"extensions,omitempty"`
}

// GeminiGemEntry describes one custom Gem returned by the CNgdBe RPC.
type GeminiGemEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	SystemHint  string `json:"systemHint,omitempty"`
}

// GeminiAccountProbe holds lightweight health and tier status from L5adhe.
type GeminiAccountProbe struct {
	Healthy      bool      `json:"healthy"`
	Tier         string    `json:"tier,omitempty"`
	StatusCode   int       `json:"statusCode"`
	PayloadBytes int       `json:"payloadBytes"`
	ProbedAt     time.Time `json:"probedAt"`
	Reason       string    `json:"reason,omitempty"`
}

// GeminiGraphQLProbeResult captures minimal metadata from an executeQuery probe.
// Raw response bodies and credentials are never logged or returned.
type GeminiGraphQLProbeResult struct {
	Reachable    bool   `json:"reachable"`
	StatusCode   int    `json:"statusCode"`
	PayloadBytes int    `json:"payloadBytes"`
	Truncated    bool   `json:"truncated,omitempty"`
	HasData      bool   `json:"hasData"`
	HasErrors    bool   `json:"hasErrors"`
	ErrorSummary string `json:"errorSummary,omitempty"`
}

var (
	batchexecuteLineRe = regexp.MustCompile(`\[\["wrb\.fr","([A-Za-z0-9_]+)","((?:\\.|[^"\\])*)`)
	knownGeminiModels  = []struct {
		id   string
		name string
		tier string
	}{
		{"auto", "Auto", "standard"},
		{"helium", "Helium", "fast"},
		{"neon", "Neon", "pro"},
	}
)

// extractBatchexecutePayload extracts and unescapes the JSON payload string for rpcID
// from a Gemini Web batchexecute response body.
func extractBatchexecutePayload(raw, rpcID string) (string, bool) {
	matches := batchexecuteLineRe.FindAllStringSubmatch(raw, -1)
	for _, m := range matches {
		if len(m) >= 3 && m[1] == rpcID {
			var unescaped string
			if err := json.Unmarshal([]byte(`"`+m[2]+`"`), &unescaped); err == nil {
				return unescaped, true
			}
			return m[2], true
		}
	}
	// Accept raw JSON payload directly for unit tests or pre-unwrapped responses.
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		return trimmed, true
	}
	return "", false
}

// ParseOtAQ7bModels parses the otAQ7b model catalog payload (Auto, Helium, Neon,
// plus any structured model tuples) in pure Go.
func ParseOtAQ7bModels(raw string) ([]GeminiModelEntry, error) {
	payload, ok := extractBatchexecutePayload(raw, "otAQ7b")
	if !ok {
		return nil, errors.New("otAQ7b payload not found")
	}

	seen := map[string]GeminiModelEntry{}
	var root any
	if err := json.Unmarshal([]byte(payload), &root); err == nil {
		walkForModels(root, seen)
	}

	// Fallback keyword detection only when structured tuple walk found nothing,
	// so descriptions like "Automatic routing" never invent models absent from the list.
	if len(seen) == 0 {
		low := strings.ToLower(payload)
		for _, km := range knownGeminiModels {
			if strings.Contains(low, km.id) {
				seen[km.id] = GeminiModelEntry{
					ID:        km.id,
					Name:      km.name,
					Tier:      km.tier,
					Available: true,
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil, errors.New("no models found in otAQ7b payload")
	}
	out := make([]GeminiModelEntry, 0, len(seen))
	for _, entry := range seen {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func walkForModels(v any, seen map[string]GeminiModelEntry) {
	switch x := v.(type) {
	case []any:
		if len(x) >= 2 {
			id, ok1 := x[0].(string)
			name, ok2 := x[1].(string)
			lowID := strings.ToLower(strings.TrimSpace(id))
			if ok1 && ok2 && (lowID == "auto" || lowID == "helium" || lowID == "neon" || strings.HasPrefix(lowID, "gemini-")) {
				entry := GeminiModelEntry{ID: lowID, Name: strings.TrimSpace(name), Available: true}
				if len(x) >= 3 {
					if desc, ok := x[2].(string); ok {
						entry.Description = strings.TrimSpace(desc)
					}
				}
				seen[entry.ID] = entry
				return
			}
		}
		for _, item := range x {
			walkForModels(item, seen)
		}
	case map[string]any:
		for _, item := range x {
			walkForModels(item, seen)
		}
	}
}

// ParseESY5DCapabilities parses ESY5D feature flags and extension capabilities per account.
func ParseESY5DCapabilities(raw string) (GeminiCapabilities, error) {
	payload, ok := extractBatchexecutePayload(raw, "ESY5D")
	if !ok {
		return GeminiCapabilities{}, errors.New("ESY5D payload not found")
	}
	var root any
	if err := json.Unmarshal([]byte(payload), &root); err != nil {
		return GeminiCapabilities{}, fmt.Errorf("parse ESY5D JSON: %w", err)
	}
	flags := map[string]bool{}
	extSet := map[string]bool{}
	walkCapabilities(root, flags, extSet)

	exts := make([]string, 0, len(extSet))
	for e := range extSet {
		exts = append(exts, e)
	}
	sort.Strings(exts)
	return GeminiCapabilities{Flags: flags, Extensions: exts}, nil
}

func walkCapabilities(v any, flags map[string]bool, exts map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := x[k]
			switch tv := val.(type) {
			case bool:
				flags[k] = tv
			case string:
				if strings.HasPrefix(strings.ToLower(k), "ext") && strings.TrimSpace(tv) != "" {
					exts[strings.TrimSpace(tv)] = true
				}
			default:
				if strings.EqualFold(k, "extensions") {
					if arr, ok := val.([]any); ok {
						for _, item := range arr {
							if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
								exts[strings.TrimSpace(s)] = true
							}
						}
						continue
					}
				}
				walkCapabilities(val, flags, exts)
			}
		}
	case []any:
		if len(x) == 2 {
			if k, ok := x[0].(string); ok {
				if b, okB := x[1].(bool); okB {
					flags[k] = b
					return
				}
			}
		}
		for _, item := range x {
			walkCapabilities(item, flags, exts)
		}
	}
}

// ParseCNgdBeGems parses custom Gems catalog entries from a CNgdBe RPC payload.
func ParseCNgdBeGems(raw string) ([]GeminiGemEntry, error) {
	payload, ok := extractBatchexecutePayload(raw, "CNgdBe")
	if !ok {
		return nil, errors.New("CNgdBe payload not found")
	}
	var root any
	if err := json.Unmarshal([]byte(payload), &root); err != nil {
		return nil, fmt.Errorf("parse CNgdBe JSON: %w", err)
	}
	seen := map[string]GeminiGemEntry{}
	walkGems(root, seen)
	if len(seen) == 0 {
		return nil, nil
	}
	out := make([]GeminiGemEntry, 0, len(seen))
	for _, g := range seen {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func walkGems(v any, seen map[string]GeminiGemEntry) {
	switch x := v.(type) {
	case map[string]any:
		id, _ := x["id"].(string)
		name, _ := x["name"].(string)
		if id != "" && name != "" {
			desc, _ := x["description"].(string)
			hint, _ := x["systemHint"].(string)
			seen[id] = GeminiGemEntry{ID: id, Name: name, Description: desc, SystemHint: hint}
			return
		}
		for _, val := range x {
			walkGems(val, seen)
		}
	case []any:
		if len(x) >= 2 {
			id, ok1 := x[0].(string)
			name, ok2 := x[1].(string)
			if ok1 && ok2 && strings.HasPrefix(id, "gem_") {
				g := GeminiGemEntry{ID: id, Name: name}
				if len(x) >= 3 {
					g.Description, _ = x[2].(string)
				}
				seen[id] = g
				return
			}
		}
		for _, item := range x {
			walkGems(item, seen)
		}
	}
}

// ParseL5adheHealth interprets an L5adhe lightweight account health/tier probe response.
func ParseL5adheHealth(statusCode int, raw string, now time.Time) GeminiAccountProbe {
	rep := GeminiAccountProbe{
		StatusCode:   statusCode,
		PayloadBytes: len(raw),
		ProbedAt:     now.UTC(),
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		rep.Healthy = false
		rep.Reason = "auth_expired"
		return rep
	}
	if statusCode == http.StatusTooManyRequests {
		rep.Healthy = false
		rep.Reason = "rate_limited"
		return rep
	}
	if statusCode < 200 || statusCode >= 300 {
		rep.Healthy = false
		rep.Reason = fmt.Sprintf("http_%d", statusCode)
		return rep
	}
	payload, ok := extractBatchexecutePayload(raw, "L5adhe")
	if !ok {
		rep.Healthy = false
		rep.Reason = "missing_L5adhe_payload"
		return rep
	}
	rep.Tier = detectL5adheTier(payload)
	rep.Healthy = true
	return rep
}

func detectL5adheTier(payload string) string {
	var root any
	if err := json.Unmarshal([]byte(payload), &root); err == nil {
		if tier := walkTierToken(root); tier != "" {
			return tier
		}
	}
	return "free"
}

func walkTierToken(v any) string {
	switch x := v.(type) {
	case string:
		tok := strings.ToLower(strings.TrimSpace(x))
		switch tok {
		case "ultra", "ultra_tier":
			return "ultra"
		case "pro", "pro_tier", "advanced", "advanced_tier":
			return "pro"
		case "free", "free_tier":
			return "free"
		}
	case []any:
		for _, item := range x {
			if t := walkTierToken(item); t != "" {
				return t
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if t := walkTierToken(x[k]); t != "" {
				return t
			}
		}
	}
	return ""
}

// ProbeGeminiGraphQLEndpoint issues a minimal GraphQL executeQuery probe against endpointURL
// and returns reachability and envelope flags without logging sensitive body contents.
func ProbeGeminiGraphQLEndpoint(ctx context.Context, client *http.Client, endpointURL, query string, cookieHeader string) (GeminiGraphQLProbeResult, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(endpointURL) == "" {
		return GeminiGraphQLProbeResult{}, errors.New("endpointURL is required")
	}
	if strings.TrimSpace(query) == "" {
		query = "query { __typename }"
	}
	bodyBytes, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return GeminiGraphQLProbeResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return GeminiGraphQLProbeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cookieHeader != "" {
		req.Header.Set("Cookie", cookieHeader)
	}
	resp, err := client.Do(req)
	if err != nil {
		return GeminiGraphQLProbeResult{}, err
	}
	defer resp.Body.Close()

	const maxProbeBytes = 256 * 1024
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProbeBytes+1))
	if err != nil {
		return GeminiGraphQLProbeResult{}, err
	}
	truncated := len(raw) > maxProbeBytes
	if truncated {
		raw = raw[:maxProbeBytes]
	}
	res := GeminiGraphQLProbeResult{
		Reachable:    resp.StatusCode >= 200 && resp.StatusCode < 300,
		StatusCode:   resp.StatusCode,
		PayloadBytes: len(raw),
		Truncated:    truncated,
	}
	if truncated {
		return res, fmt.Errorf("graphql probe response exceeded %d bytes", maxProbeBytes)
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &env); err == nil {
		res.HasData = len(env.Data) > 0 && string(env.Data) != "null"
		res.HasErrors = len(env.Errors) > 0
		if res.HasErrors {
			res.ErrorSummary = strings.TrimSpace(env.Errors[0].Message)
		}
	}
	return res, nil
}
