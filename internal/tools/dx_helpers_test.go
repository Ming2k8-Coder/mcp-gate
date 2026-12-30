package tools

import (
	"runtime"
	"testing"
)

func TestCollectBuildInfo(t *testing.T) {
	info := CollectBuildInfo("1.2.3", "abc1234")
	if info.Version != "1.2.3" || info.Commit != "abc1234" || info.GoVersion != runtime.Version() {
		t.Fatalf("unexpected build info: %+v", info)
	}
	if _, ok := info.OptionalTools["git"]; !ok {
		t.Fatalf("expected git entry in OptionalTools: %+v", info.OptionalTools)
	}
}

func TestDedupeAndRankHits(t *testing.T) {
	hits := []SearchHit{
		{File: "cmd/other/main.go", Line: 10, Text: "far"},
		{File: "internal/tools/board.go", Line: 5, Text: "same dir"},
		{File: "internal/tools/board.go", Line: 5, Text: "duplicate"},
		{File: "internal/server/server.go", Line: 12, Text: "sibling dir"},
	}
	got := DedupeAndRankHits(hits, "internal/tools/workers.go")
	if len(got) != 3 {
		t.Fatalf("expected 3 deduplicated hits, got %d: %+v", len(got), got)
	}
	if got[0].File != "internal/tools/board.go" {
		t.Fatalf("expected same-dir file ranked first, got %+v", got)
	}
	if got[1].File != "internal/server/server.go" {
		t.Fatalf("expected sibling-dir file ranked second, got %+v", got)
	}
	if got[2].File != "cmd/other/main.go" {
		t.Fatalf("expected distant file ranked last, got %+v", got)
	}
}
