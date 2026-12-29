package tools

import (
	"path/filepath"
	"testing"
)

func TestGeminiChatRegistryLifecycle(t *testing.T) {
	reg := NewGeminiChatRegistry(filepath.Join(t.TempDir(), "gemini_chats.json"))

	slot, err := reg.Upsert(GeminiChatSlot{
		AgentID: "fe-1",
		ConvID:  "c_abc123",
		Role:    "fe",
		Pinned:  true,
	})
	if err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	if slot.EndpointID != "gem-1" {
		t.Fatalf("expected default endpointId gem-1, got %q", slot.EndpointID)
	}

	if err := reg.UpdateTurn("fe-1", "c_abc123", "r_001", "rc_001"); err != nil {
		t.Fatalf("UpdateTurn failed: %v", err)
	}
	got, ok, err := reg.Get("fe-1")
	if err != nil || !ok {
		t.Fatalf("Get failed: ok=%v err=%v", ok, err)
	}
	if got.ResponseID != "r_001" || got.ChoiceID != "rc_001" || !got.Pinned {
		t.Fatalf("unexpected slot state: %+v", got)
	}

	all, err := reg.List()
	if err != nil || len(all) != 1 {
		t.Fatalf("expected 1 slot, got %d err=%v", len(all), err)
	}
}
