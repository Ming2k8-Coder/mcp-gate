package tools

import (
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
}
