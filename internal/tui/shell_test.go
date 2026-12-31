package tui

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestShellRunHelpExecErrorAndQuit(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader("/help\nhello\nboom\n/quit\n")
	sh := NewShell(ShellConfig{
		NoColor: true,
		Exec: func(_ context.Context, line string) (string, error) {
			if line == "boom" {
				return "", errors.New("kaboom")
			}
			return "ok:" + line, nil
		},
	})
	if err := sh.Run(context.Background(), in, &out); err != nil {
		t.Fatalf("Shell.Run failed: %v", err)
	}
	got := out.String()
	for _, want := range []string{"swarm-gate interactive shell", "Commands: /board", "ok:hello", "error: kaboom", "bye"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
}

func TestShellANSIEnabledByDefault(t *testing.T) {
	var out bytes.Buffer
	sh := NewShell(ShellConfig{})
	if err := sh.Run(context.Background(), strings.NewReader("/exit\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when NoColor=false, got %q", out.String())
	}
}
