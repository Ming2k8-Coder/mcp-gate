package tools

import (
	"regexp"
	"strconv"
	"strings"
)

// GeminiQuota holds parsed quota values from https://gemini.google.com/usage.
type GeminiQuota struct {
	CurrentPercent int    `json:"currentPercent"`
	WeeklyPercent  int    `json:"weeklyPercent"`
	CurrentReset   string `json:"currentReset,omitempty"`
	WeeklyReset    string `json:"weeklyReset,omitempty"`
	Exhausted      bool   `json:"exhausted"`
}

var (
	viPctRe     = regexp.MustCompile(`(?i)đã sử dụng\s+(\d{1,3})\s*%`)
	enPctRe     = regexp.MustCompile(`(?i)(\d{1,3})\s*%\s*used`)
	viResetAtRe = regexp.MustCompile(`(?i)đặt lại\s+(?:lúc|vào)\s+([^\n]+)`)
)

// parseGeminiUsageText extracts 5h rolling and weekly usage percentages and
// reset labels from the rendered text of https://gemini.google.com/usage.
func parseGeminiUsageText(text string) (GeminiQuota, bool) {
	var q GeminiQuota
	if strings.TrimSpace(text) == "" {
		return q, false
	}

	pctMatches := viPctRe.FindAllStringSubmatch(text, -1)
	if len(pctMatches) == 0 {
		pctMatches = enPctRe.FindAllStringSubmatch(text, -1)
	}
	if len(pctMatches) == 0 {
		return q, false
	}

	if v, err := strconv.Atoi(pctMatches[0][1]); err == nil {
		q.CurrentPercent = v
	}
	if len(pctMatches) >= 2 {
		if v, err := strconv.Atoi(pctMatches[1][1]); err == nil {
			q.WeeklyPercent = v
		}
	}

	resets := viResetAtRe.FindAllStringSubmatch(text, -1)
	if len(resets) >= 1 {
		q.CurrentReset = strings.TrimSpace(resets[0][1])
	}
	if len(resets) >= 2 {
		q.WeeklyReset = strings.TrimSpace(resets[1][1])
	}

	low := strings.ToLower(text)
	q.Exhausted = q.CurrentPercent >= 100 || strings.Contains(low, "đạt đến hạn mức sử dụng") || strings.Contains(low, "reached your usage limit")
	return q, true
}
