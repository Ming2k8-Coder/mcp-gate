package tools

import (
	"encoding/json"
	"strings"
)

// GeminiStreamResult holds the final extracted fields from a StreamGenerate response.
type GeminiStreamResult struct {
	ConvID     string `json:"convId,omitempty"`
	ResponseID string `json:"responseId,omitempty"`
	ChoiceID   string `json:"choiceId,omitempty"`
	Text       string `json:"text,omitempty"`
	Chunks     int    `json:"chunks"`
}

// ParseGeminiStreamGenerate parses Gemini Web's `)]}'` length-prefixed multi-chunk
// StreamGenerate response body and returns the latest convId, responseId, choiceId, and text.
func ParseGeminiStreamGenerate(raw []byte) GeminiStreamResult {
	s := strings.TrimPrefix(string(raw), ")]}'")
	s = strings.TrimLeft(s, "\r\n ")

	var res GeminiStreamResult
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		var outer []json.RawMessage
		if err := json.Unmarshal([]byte(line), &outer); err != nil {
			continue
		}
		for _, itemRaw := range outer {
			var frame []json.RawMessage
			if err := json.Unmarshal(itemRaw, &frame); err != nil || len(frame) < 3 {
				continue
			}
			var kind string
			if err := json.Unmarshal(frame[0], &kind); err != nil || kind != "wrb.fr" {
				continue
			}
			var payloadStr string
			if err := json.Unmarshal(frame[2], &payloadStr); err != nil || payloadStr == "" {
				continue
			}
			res.Chunks++
			var inner []json.RawMessage
			if err := json.Unmarshal([]byte(payloadStr), &inner); err != nil {
				continue
			}
			// Typical Gemini StreamGenerate layout:
			// inner[1] = [convId, responseId, ...]
			// inner[4] = [[choiceId, [text, ...], ...], ...]
			if len(inner) > 1 {
				var ids []string
				if err := json.Unmarshal(inner[1], &ids); err == nil {
					if len(ids) > 0 && ids[0] != "" {
						res.ConvID = ids[0]
					}
					if len(ids) > 1 && ids[1] != "" {
						res.ResponseID = ids[1]
					}
				}
			}
			if len(inner) > 4 {
				var choices []json.RawMessage
				if err := json.Unmarshal(inner[4], &choices); err == nil && len(choices) > 0 {
					var choice []json.RawMessage
					if err := json.Unmarshal(choices[0], &choice); err == nil && len(choice) > 1 {
						var cid string
						if err := json.Unmarshal(choice[0], &cid); err == nil && cid != "" {
							res.ChoiceID = cid
						}
						var texts []string
						if err := json.Unmarshal(choice[1], &texts); err == nil && len(texts) > 0 {
							res.Text = strings.Join(texts, "")
						}
					}
				}
			}
		}
	}
	return res
}
