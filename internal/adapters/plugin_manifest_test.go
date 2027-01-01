package adapters

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPluginManifestLoadAndValidation(t *testing.T) {
	// Valid stdio manifest loaded from disk.
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.json")
	raw := `{"name":"lint-sidecar","version":"1.0.0","transport":"stdio","command":"lint-mcp","args":["--stdio"],"tools":[{"name":"run_lint","description":"Run linter"}]}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadPluginManifest(path)
	if err != nil || m.Name != "lint-sidecar" || len(m.Tools) != 1 {
		t.Fatalf("unexpected manifest: m=%+v err=%v", m, err)
	}

	// Valid HTTP manifest.
	httpRaw := `{"name":"remote-qa","transport":"http","url":"https://qa.example.com/mcp","tools":[{"name":"check_ci"}]}`
	if _, err := ParsePluginManifest([]byte(httpRaw)); err != nil {
		t.Fatalf("expected valid http manifest, got %v", err)
	}

	// Invalid cases fail closed.
	invalid := []string{
		`{"transport":"stdio","command":"x","tools":[{"name":"t"}]}`,
		`{"name":"p","transport":"stdio","tools":[{"name":"t"}]}`,
		`{"name":"p","transport":"http","url":"ftp://bad","tools":[{"name":"t"}]}`,
		`{"name":"p","transport":"grpc","tools":[{"name":"t"}]}`,
		`{"name":"p","transport":"stdio","command":"x","tools":[{"name":"dup"},{"name":"dup"}]}`,
	}
	for _, tc := range invalid {
		if _, err := ParsePluginManifest([]byte(tc)); err == nil {
			t.Errorf("expected error for invalid manifest: %s", tc)
		}
	}
}
