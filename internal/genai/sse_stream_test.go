package genai

import (
	"errors"
	"strings"
	"testing"
)

func TestParseSSEStreamIncrementalAndFinishReason(t *testing.T) {
	sse := strings.Join([]string{
		": keepalive comment",
		`data: {"candidates":[{"content":{"parts":[{"text":"Hello "}]}}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6}}`,
		"",
		`data: {"candidates":[{"content":{"parts":[{"text":"world!"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")

	var got []StreamChunk
	summary, err := ParseSSEStream(strings.NewReader(sse), func(c StreamChunk) error {
		got = append(got, c)
		return nil
	})
	if err != nil {
		t.Fatalf("ParseSSEStream failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(got))
	}
	if summary.Text != "Hello world!" {
		t.Fatalf("unexpected text: %q", summary.Text)
	}
	if summary.FinishReason != "STOP" {
		t.Fatalf("expected finishReason STOP, got %q", summary.FinishReason)
	}
	if summary.Usage == nil || summary.Usage.TotalTokenCount != 8 {
		t.Fatalf("unexpected usage: %+v", summary.Usage)
	}
	if summary.Chunks != 2 {
		t.Fatalf("expected Chunks=2, got %d", summary.Chunks)
	}
}

func TestParseSSEStreamErrors(t *testing.T) {
	// Invalid JSON chunk returns error.
	if _, err := ParseSSEStream(strings.NewReader("data: {not-json}\n\n"), nil); err == nil {
		t.Fatal("expected error for invalid JSON SSE chunk")
	}

	// Callback error stops stream immediately.
	sentinel := errors.New("stop early")
	sse := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"a\"}]}}]}\n\ndata: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"b\"}]}}]}\n\n"
	calls := 0
	_, err := ParseSSEStream(strings.NewReader(sse), func(StreamChunk) error {
		calls++
		return sentinel
	})
	if !errors.Is(err, sentinel) || calls != 1 {
		t.Fatalf("expected sentinel after 1 call, got err=%v calls=%d", err, calls)
	}
}
