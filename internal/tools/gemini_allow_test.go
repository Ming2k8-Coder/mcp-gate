package tools

import (
	"strings"
	"testing"
)

func TestDetectGeminiBlocker(t *testing.T) {
	tool, blocked := DetectGeminiBlocker("Cho phép Gemini sử dụng execute command? keyboard_arrow_down")
	if !blocked || tool != "execute command" {
		t.Fatalf("expected (execute command, true), got (%q, %v)", tool, blocked)
	}

	toolEn, blockedEn := DetectGeminiBlocker("Allow Gemini to use read_file?")
	if !blockedEn || toolEn != "read_file" {
		t.Fatalf("expected (read_file, true), got (%q, %v)", toolEn, blockedEn)
	}

	if _, b := DetectGeminiBlocker("Normal chat message"); b {
		t.Fatal("expected blocked=false for normal message")
	}

	if !strings.Contains(GeminiAutoAllowJS, "luôn cho phép") {
		t.Fatal("expected GeminiAutoAllowJS to match 'luôn cho phép'")
	}
}
