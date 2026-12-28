package tools

import (
	"fmt"
	"strings"
	"testing"
)

func TestCompactCommandOutput(t *testing.T) {
	raw := "\x1b[32mPASS\x1b[0m ok\r\n\n\n\nretry\nretry\nretry\nretry\nprogress 10%\rprogress 100%\n"
	got := compactCommandOutput(raw, 0)
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("expected ANSI codes stripped, got %q", got)
	}
	if !strings.Contains(got, "PASS ok") {
		t.Fatalf("expected PASS ok, got %q", got)
	}
	if !strings.Contains(got, "retry (x4)") {
		t.Fatalf("expected collapsed retry (x4), got %q", got)
	}
	if strings.Contains(got, "progress 10%") || !strings.Contains(got, "progress 100%") {
		t.Fatalf("expected only final CR frame, got %q", got)
	}

	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, fmt.Sprintf("line-%02d", i))
	}
	folded := compactCommandOutput(strings.Join(many, "\n"), 10)
	if !strings.Contains(folded, "[30 lines omitted]") {
		t.Fatalf("expected head-tail fold marker, got:\n%s", folded)
	}
	if !strings.Contains(folded, "line-00") || !strings.Contains(folded, "line-39") {
		t.Fatalf("expected head and tail preserved, got:\n%s", folded)
	}
}
