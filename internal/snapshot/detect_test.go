package snapshot

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetectStack(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"go.mod", "Cargo.toml", "tsconfig.json", "bun.lock", "pyproject.toml", "board.kicad_pcb"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := DetectStack(dir)
	wantLangs := []string{"go", "kicad", "python", "rust", "typescript"}
	wantFws := []string{"bun", "cargo", "eda"}
	if !reflect.DeepEqual(got.Languages, wantLangs) {
		t.Fatalf("languages=%v, want %v", got.Languages, wantLangs)
	}
	if !reflect.DeepEqual(got.Frameworks, wantFws) {
		t.Fatalf("frameworks=%v, want %v", got.Frameworks, wantFws)
	}
}
