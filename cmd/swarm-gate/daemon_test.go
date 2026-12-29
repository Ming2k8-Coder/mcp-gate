package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDaemonSubcommandDetectionAndUsage(t *testing.T) {
	for _, cmd := range []string{"start", "stop", "restart", "status", "logs"} {
		if !isDaemonSubcommand(cmd) {
			t.Fatalf("expected %q to be recognized as daemon subcommand", cmd)
		}
	}
	for _, other := range []string{"./proj", "--help", "run"} {
		if isDaemonSubcommand(other) {
			t.Fatalf("did not expect %q to be recognized as daemon subcommand", other)
		}
	}
	var buf bytes.Buffer
	printUsage(&buf)
	out := buf.String()
	for _, want := range []string{"Commands:", "start", "stop", "restart", "status", "logs"} {
		if !strings.Contains(out, want) {
			t.Fatalf("usage missing %q:\n%s", want, out)
		}
	}
}

func TestLastNLinesAndTailLogFile(t *testing.T) {
	data := []byte("line1\nline2\nline3\nline4\n")
	if got := lastNLines(data, 2); got != "line3\nline4\n" {
		t.Fatalf("unexpected lastNLines: %q", got)
	}
	if got := lastNLines(data, 10); got != string(data) {
		t.Fatalf("unexpected lastNLines(10): %q", got)
	}
	if got := lastNLines(nil, 5); got != "" {
		t.Fatalf("expected empty output for nil data, got %q", got)
	}

	dir := t.TempDir()
	logPath := filepath.Join(dir, "swarm-gate.log")
	var out, errBuf bytes.Buffer
	if code := tailLogFile(logPath, 10, false, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "No log file yet") {
		t.Fatalf("expected exit 1 for missing log, got code=%d err=%q", code, errBuf.String())
	}

	if err := os.WriteFile(logPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := tailLogFile(logPath, 2, false, &out, &errBuf); code != 0 || out.String() != "line3\nline4\n" {
		t.Fatalf("unexpected tail output: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}
