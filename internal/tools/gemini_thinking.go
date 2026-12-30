package tools

import "strings"

// GeminiThinkingStep represents a single THOUGHT or TOOL_CALL ticker item
// observed from Gemini Web ([data-testid="spark-thinking-step"]).
type GeminiThinkingStep struct {
	StepType string `json:"stepType"` // "THOUGHT" or "TOOL_CALL"
	Text     string `json:"text"`
	ToolName string `json:"toolName,omitempty"`
}

// ParseGeminiThinkingStep normalizes a raw step type and text snippet,
// extracting custom MCP tool names when formatted as custom_mcp__<hash>:<tool>.
func ParseGeminiThinkingStep(stepType, text string) GeminiThinkingStep {
	st := strings.ToUpper(strings.TrimSpace(stepType))
	if st == "" {
		st = "UNKNOWN"
	}
	clean := strings.TrimSpace(text)
	step := GeminiThinkingStep{
		StepType: st,
		Text:     clean,
	}
	if st == "TOOL_CALL" && strings.Contains(clean, "custom_mcp__") {
		if idx := strings.Index(clean, "custom_mcp__"); idx >= 0 {
			tok := clean[idx:]
			if sp := strings.IndexAny(tok, " \t\r\n"); sp > 0 {
				tok = tok[:sp]
			}
			step.ToolName = tok
		}
	}
	return step
}
