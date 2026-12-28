package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ghAgentHTMLRe   = regexp.MustCompile(`(?s)<!--\s*mcp-gate-agent:(\{.*?\})\s*-->|<!--\s*alolite-agent:(\{.*?\})\s*-->`)
	ghAgentPrefixRe = regexp.MustCompile(`(?i)^\s*\*\*\[agent:([A-Za-z0-9_.-]+)\s*\|\s*([A-Za-z0-9_.-]+)\s*\|\s*([A-Za-z0-9_.-]+)\]\*\*\s*`)
)

// ParsedGHComment classifies a GitHub issue/PR comment by trust tier so agents
// sharing one GitHub account can still distinguish peers, the owner, and others.
type ParsedGHComment struct {
	ID     int64  `json:"id,omitempty"`
	TS     string `json:"ts,omitempty"`
	Author string `json:"author"`
	Kind   string `json:"kind"`  // AGENT | OWNER_DRIVER | EXTERNAL_HUMAN
	Trust  string `json:"trust"` // peer | authoritative | reference
	Agent  string `json:"agent,omitempty"`
	Role   string `json:"role"`
	Tag    string `json:"tag"`
	Body   string `json:"body"`
	URL    string `json:"url,omitempty"`
}

// formatGHComment wraps a comment body with a visible agent header and hidden
// JSON metadata marker compatible with alolite-board conventions.
func formatGHComment(agent, tag, msg string) string {
	role := inferBoardRole(agent).Role
	meta := map[string]string{
		"agent": agent,
		"role":  role,
		"tag":   tag,
		"ts":    time.Now().UTC().Format(time.RFC3339),
	}
	metaJSON, _ := json.Marshal(meta)
	header := fmt.Sprintf("**[agent:%s | %s | %s]**", agent, role, tag)
	footer := fmt.Sprintf("<!-- mcp-gate-agent:%s -->", string(metaJSON))
	return fmt.Sprintf("%s\n\n%s\n\n%s", header, strings.TrimSpace(msg), footer)
}

// parseGHComment extracts agent metadata from either the hidden HTML marker or
// visible header prefix and assigns a trust tier relative to ownerLogin.
func parseGHComment(id int64, author, createdAt, body, htmlURL, ownerLogin string) ParsedGHComment {
	var meta map[string]string
	if m := ghAgentHTMLRe.FindStringSubmatch(body); len(m) >= 3 {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	if len(meta) == 0 {
		if m := ghAgentPrefixRe.FindStringSubmatch(body); len(m) == 4 {
			meta = map[string]string{"agent": m[1], "role": m[2], "tag": m[3]}
		}
	}

	clean := ghAgentHTMLRe.ReplaceAllString(body, "")
	clean = strings.TrimSpace(ghAgentPrefixRe.ReplaceAllString(clean, ""))

	if len(meta) > 0 {
		ts := meta["ts"]
		if ts == "" {
			ts = createdAt
		}
		ag := meta["agent"]
		if ag == "" {
			ag = "unknown"
		}
		role := meta["role"]
		if role == "" {
			role = "worker"
		}
		tag := meta["tag"]
		if tag == "" {
			tag = "info"
		}
		return ParsedGHComment{
			ID: id, TS: ts, Author: author, Kind: "AGENT", Trust: "peer",
			Agent: ag, Role: role, Tag: tag, Body: clean, URL: htmlURL,
		}
	}

	if ownerLogin != "" && strings.EqualFold(author, ownerLogin) {
		return ParsedGHComment{
			ID: id, TS: createdAt, Author: author, Kind: "OWNER_DRIVER", Trust: "authoritative",
			Role: "owner", Tag: "driver", Body: clean, URL: htmlURL,
		}
	}

	return ParsedGHComment{
		ID: id, TS: createdAt, Author: author, Kind: "EXTERNAL_HUMAN", Trust: "reference",
		Role: "external", Tag: "ref", Body: clean, URL: htmlURL,
	}
}
