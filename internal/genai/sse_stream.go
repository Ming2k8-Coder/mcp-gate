package genai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// UsageMetadata captures incremental or final token counts reported by a GenAI stream.
type UsageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount,omitempty"`
	CandidatesTokenCount int `json:"candidatesTokenCount,omitempty"`
	TotalTokenCount      int `json:"totalTokenCount,omitempty"`
}

// StreamChunk represents one parsed SSE data frame from a GenAI stream.
type StreamChunk struct {
	Text         string         `json:"text,omitempty"`
	FinishReason string         `json:"finishReason,omitempty"`
	Usage        *UsageMetadata `json:"usageMetadata,omitempty"`
	Raw          []byte         `json:"-"`
}

// StreamSummary aggregates the full output of a parsed SSE stream.
type StreamSummary struct {
	Text         string         `json:"text"`
	FinishReason string         `json:"finishReason,omitempty"`
	Usage        *UsageMetadata `json:"usageMetadata,omitempty"`
	Chunks       int            `json:"chunks"`
}

// ParseSSEStream reads Server-Sent Events from r, parses each JSON data frame,
// invokes onChunk (when non-nil) incrementally, and returns the combined summary.
func ParseSSEStream(r io.Reader, onChunk func(StreamChunk) error) (StreamSummary, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var summary StreamSummary
	var fullText strings.Builder
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		payload := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = dataLines[:0]
		if payload == "" || payload == "[DONE]" {
			return nil
		}
		chunk, err := parseStreamChunk([]byte(payload))
		if err != nil {
			return err
		}
		summary.Chunks++
		if chunk.Text != "" {
			fullText.WriteString(chunk.Text)
		}
		if chunk.FinishReason != "" {
			summary.FinishReason = chunk.FinishReason
		}
		if chunk.Usage != nil {
			u := *chunk.Usage
			summary.Usage = &u
		}
		if onChunk != nil {
			if err := onChunk(chunk); err != nil {
				return err
			}
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return summary, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			dataLines = append(dataLines, strings.TrimPrefix(after, " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return summary, fmt.Errorf("read sse stream: %w", err)
	}
	if err := flush(); err != nil {
		return summary, err
	}
	summary.Text = fullText.String()
	return summary, nil
}

func parseStreamChunk(raw []byte) (StreamChunk, error) {
	var env struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		UsageMetadata *UsageMetadata `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return StreamChunk{}, fmt.Errorf("decode sse chunk: %w", err)
	}
	var text strings.Builder
	var finishReason string
	if len(env.Candidates) > 0 {
		cand := env.Candidates[0]
		finishReason = cand.FinishReason
		for _, p := range cand.Content.Parts {
			text.WriteString(p.Text)
		}
	}
	return StreamChunk{
		Text:         text.String(),
		FinishReason: finishReason,
		Usage:        env.UsageMetadata,
		Raw:          append([]byte(nil), raw...),
	}, nil
}
