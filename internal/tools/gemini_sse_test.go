package tools

import (
	"encoding/json"
	"testing"
)

func TestParseGeminiStreamGenerate(t *testing.T) {
	makeChunk := func(convID, respID, choiceID, text string) string {
		inner := []any{
			nil,
			[]string{convID, respID},
			nil,
			nil,
			[]any{
				[]any{choiceID, []string{text}},
			},
		}
		innerJSON, _ := json.Marshal(inner)
		outer := []any{[]any{"wrb.fr", nil, string(innerJSON)}}
		b, _ := json.Marshal(outer)
		return string(b)
	}

	body := ")]}'\n\n" +
		"120\n" + makeChunk("c_1", "r_1", "rc_1", "Hello") + "\n" +
		"130\n" + makeChunk("c_1", "r_1", "rc_1", "Hello world!") + "\n"

	got := ParseGeminiStreamGenerate([]byte(body))
	if got.Chunks != 2 {
		t.Fatalf("expected 2 chunks, got %d", got.Chunks)
	}
	if got.ConvID != "c_1" || got.ResponseID != "r_1" || got.ChoiceID != "rc_1" {
		t.Fatalf("unexpected ids: %+v", got)
	}
	if got.Text != "Hello world!" {
		t.Fatalf("expected final text 'Hello world!', got %q", got.Text)
	}
}
