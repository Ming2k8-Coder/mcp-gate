package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestFormatAndParseGHComment(t *testing.T) {
	formatted := formatGHComment("fe-1", "handoff", "PR ready for review")
	if !strings.Contains(formatted, "**[agent:fe-1 | fe | handoff]**") {
		t.Fatalf("missing header in: %s", formatted)
	}
	parsed := parseGHComment(101, "Ming2k8-Coder", "2026-12-29T00:00:00Z", formatted, "https://example/101", "Ming2k8-Coder")
	if parsed.Kind != "AGENT" || parsed.Trust != "peer" || parsed.Agent != "fe-1" || parsed.Role != "fe" || parsed.Tag != "handoff" {
		t.Fatalf("unexpected parsed agent comment: %+v", parsed)
	}
	if parsed.Body != "PR ready for review" {
		t.Fatalf("unexpected clean body: %q", parsed.Body)
	}

	// Owner comment (no agent tag).
	owner := parseGHComment(102, "Ming2k8-Coder", "2026-12-29T00:01:00Z", "Ship it", "", "Ming2k8-Coder")
	if owner.Kind != "OWNER_DRIVER" || owner.Trust != "authoritative" {
		t.Fatalf("unexpected owner comment: %+v", owner)
	}

	// External human comment.
	ext := parseGHComment(103, "someone-else", "2026-12-29T00:02:00Z", "Nice PR!", "", "Ming2k8-Coder")
	if ext.Kind != "EXTERNAL_HUMAN" || ext.Trust != "reference" {
		t.Fatalf("unexpected external comment: %+v", ext)
	}

	// Backward compatibility with legacy alolite-agent and mcp-gate-agent markers.
	legacy := parseGHComment(104, "bot", "2026-12-29T00:03:00Z", "Done\n<!-- alolite-agent:{\"agent\":\"be-1\",\"role\":\"be\",\"tag\":\"done\"} -->", "", "owner")
	if legacy.Kind != "AGENT" || legacy.Agent != "be-1" || legacy.Body != "Done" {
		t.Fatalf("unexpected legacy alolite comment: %+v", legacy)
	}
	legacy2 := parseGHComment(105, "bot", "2026-12-29T00:04:00Z", "Ack\n<!-- mcp-gate-agent:{\"agent\":\"qa-1\",\"role\":\"qa\",\"tag\":\"ci\"} -->", "", "owner")
	if legacy2.Kind != "AGENT" || legacy2.Agent != "qa-1" || legacy2.Body != "Ack" {
		t.Fatalf("unexpected legacy mcp-gate comment: %+v", legacy2)
	}
}

func TestGHPRCommentAndCommentsActions(t *testing.T) {
	orig := ghExecFunc
	defer func() { ghExecFunc = orig }()

	var lastArgs []string
	var lastStdin string
	ghExecFunc = func(_ context.Context, _ string, _ []string, args []string, stdin string) (int, string, error) {
		lastArgs = args
		lastStdin = stdin
		if len(args) >= 2 && args[1] == "comment" {
			return 0, "https://example/pr/7#issuecomment-1", nil
		}
		return 0, `{"author":{"login":"Ming2k8-Coder"},"comments":[{"id":"c1","createdAt":"2026-12-29T00:00:00Z","body":"Looks good","url":"u1","author":{"login":"Ming2k8-Coder"}},{"id":"c2","createdAt":"2026-12-29T00:01:00Z","body":"Checks passed\n<!-- swarm-gate-agent:{\"agent\":\"qa-1\",\"role\":\"qa\",\"tag\":\"ci\"} -->","url":"u2","author":{"login":"Ming2k8-Coder"}}]}`, nil
	}

	reg, _, _ := newTestRegistry(t)
	rawComment, _ := json.Marshal(map[string]any{"action": "comment", "number": 7, "title": "handoff", "body": "Ready for review"})
	out, err := reg.Call(context.Background(), "gh_pr", rawComment)
	if err != nil {
		t.Fatalf("gh_pr comment failed: %v", err)
	}
	if !strings.Contains(out, "issuecomment-1") || !strings.Contains(lastStdin, "swarm-gate-agent:") || len(lastArgs) < 3 || lastArgs[1] != "comment" {
		t.Fatalf("unexpected comment dispatch: args=%v out=%q stdin=%q", lastArgs, out, lastStdin)
	}

	rawList, _ := json.Marshal(map[string]any{"action": "comments", "number": 7})
	listed, err := reg.Call(context.Background(), "gh_pr", rawList)
	if err != nil {
		t.Fatalf("gh_pr comments failed: %v", err)
	}
	if !strings.Contains(listed, `"kind": "OWNER_DRIVER"`) || !strings.Contains(listed, `"kind": "AGENT"`) || !strings.Contains(listed, `"qa-1"`) {
		t.Fatalf("unexpected parsed comments output:\n%s", listed)
	}
}
