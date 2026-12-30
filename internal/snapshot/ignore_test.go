package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIgnoreMatcher(t *testing.T) {
	dir := t.TempDir()
	content := "# generated artifacts\nvendor/\ndist/\n*.pb.go\ncoverage.out\n"
	if err := os.WriteFile(filepath.Join(dir, ".mcpgateignore"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m := LoadIgnoreFile(dir)

	cases := []struct {
		path string
		want bool
	}{
		{"vendor/foo/bar.go", true},
		{"apps/web/dist/bundle.js", true},
		{"api/v1/service.pb.go", true},
		{"coverage.out", true},
		{"internal/tools/board.go", false},
		{"README.md", false},
	}
	for _, tc := range cases {
		if got := m.Match(tc.path); got != tc.want {
			t.Errorf("Match(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
