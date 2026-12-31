package tui

import (
	"strings"
	"testing"
)

func TestSlashRouterDispatchAndDefaultCommands(t *testing.T) {
	r := NewSlashRouter()
	for _, cmd := range DefaultSlashCommands {
		c := cmd
		r.Register(c, func(args []string) (string, error) {
			return c + ":" + strings.Join(args, ","), nil
		})
	}

	if got, err := r.Dispatch("  /BOARD pending ui  "); err != nil || got != "/board:pending,ui" {
		t.Fatalf("unexpected /board output: got=%q err=%v", got, err)
	}
	if got, err := r.Dispatch("/reap"); err != nil || got != "/reap:" {
		t.Fatalf("unexpected /reap output: got=%q err=%v", got, err)
	}
	if _, err := r.Dispatch("/unknown"); err == nil || !strings.Contains(err.Error(), "/accounts") {
		t.Fatalf("expected unknown command error listing available commands, got %v", err)
	}
	if _, err := r.Dispatch("hello"); err == nil {
		t.Fatal("expected error for non-slash input")
	}
	if len(r.Commands()) != len(DefaultSlashCommands) {
		t.Fatalf("expected %d registered commands, got %d", len(DefaultSlashCommands), len(r.Commands()))
	}
}
