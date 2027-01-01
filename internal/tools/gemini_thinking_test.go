package tools

import "testing"

func TestParseGeminiThinkingStepFixtures(t *testing.T) {
	tests := []struct {
		name     string
		stepType string
		text     string
		wantType string
		wantTool string
		wantText string
	}{
		{
			name:     "VER=8 THOUGHT frame",
			stepType: "  thought ",
			text:     "  Planning next board action  ",
			wantType: "THOUGHT",
			wantText: "Planning next board action",
		},
		{
			name:     "VER=8 TOOL_CALL with custom_mcp tool",
			stepType: "TOOL_CALL",
			text:     "Invoking custom_mcp__d16b0de6:board for next task",
			wantType: "TOOL_CALL",
			wantTool: "custom_mcp__d16b0de6:board",
			wantText: "Invoking custom_mcp__d16b0de6:board for next task",
		},
		{
			name:     "VER=8 TOOL_CALL at end of line",
			stepType: "tool_call",
			text:     "custom_mcp__abc123:run_checks",
			wantType: "TOOL_CALL",
			wantTool: "custom_mcp__abc123:run_checks",
			wantText: "custom_mcp__abc123:run_checks",
		},
		{
			name:     "VER=8 FAILED frame",
			stepType: "FAILED",
			text:     "timeout waiting for upstream",
			wantType: "FAILED",
			wantText: "timeout waiting for upstream",
		},
		{
			name:     "blank stepType defaults to UNKNOWN",
			stepType: "   ",
			text:     "heartbeat",
			wantType: "UNKNOWN",
			wantText: "heartbeat",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseGeminiThinkingStep(tc.stepType, tc.text)
			if got.StepType != tc.wantType || got.ToolName != tc.wantTool || got.Text != tc.wantText {
				t.Fatalf("ParseGeminiThinkingStep(%q, %q) = %+v, want type=%q tool=%q text=%q",
					tc.stepType, tc.text, got, tc.wantType, tc.wantTool, tc.wantText)
			}
		})
	}
}
