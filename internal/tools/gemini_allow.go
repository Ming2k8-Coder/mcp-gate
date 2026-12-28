package tools

import (
	"regexp"
	"strings"
)

var (
	viBlockerRe = regexp.MustCompile(`(?i)cho phép gemini sử dụng\s+([^?\n]+)\??`)
	enBlockerRe = regexp.MustCompile(`(?i)allow gemini to use\s+([^?\n]+)\??`)
)

// DetectGeminiBlocker checks rendered Gemini Web text for a pending MCP tool
// permission prompt and returns the tool name if blocked.
func DetectGeminiBlocker(text string) (toolName string, blocked bool) {
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	if m := viBlockerRe.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1]), true
	}
	if m := enBlockerRe.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1]), true
	}
	return "", false
}

// GeminiAutoAllowJS detects a pending "Cho phép Gemini sử dụng..." /
// "Allow Gemini to use..." prompt and clicks the "Luôn cho phép" /
// "Always allow" button. Returns { clicked: bool, tool: string }.
const GeminiAutoAllowJS = `(() => {
  const header = (document.body && document.body.innerText) || '';
  const m = header.match(/cho phép gemini sử dụng\s+([^?\n]+)/i)
         || header.match(/allow gemini to use\s+([^?\n]+)/i);
  if (!m) return { clicked: false, tool: '' };
  const btns = [...document.querySelectorAll('button, [role="button"]')];
  const allow = btns.find(b => !b.disabled && /^(luôn cho phép|always allow)$/i.test((b.innerText || '').trim()));
  if (!allow) return { clicked: false, tool: m[1].trim() };
  allow.click();
  return { clicked: true, tool: m[1].trim() };
})()`
