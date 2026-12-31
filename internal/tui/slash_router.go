package tui

import (
	"fmt"
	"sort"
	"strings"
)

// DefaultSlashCommands lists the core TUI slash commands supported by swarm-gate.
var DefaultSlashCommands = []string{
	"/board",
	"/workers",
	"/accounts",
	"/spawn",
	"/pause",
	"/reap",
	"/local",
	"/cost",
}

// SlashHandler executes a parsed slash command and returns display output.
type SlashHandler func(args []string) (string, error)

// SlashRouter parses and dispatches TUI slash commands (/board, /workers, etc.).
type SlashRouter struct {
	handlers map[string]SlashHandler
}

// NewSlashRouter constructs an empty SlashRouter.
func NewSlashRouter() *SlashRouter {
	return &SlashRouter{handlers: make(map[string]SlashHandler)}
}

// Register binds cmd (with or without leading "/") to fn.
func (r *SlashRouter) Register(cmd string, fn SlashHandler) {
	norm := normalizeSlashCmd(cmd)
	if norm == "" || fn == nil {
		return
	}
	r.handlers[norm] = fn
}

// Commands returns the sorted list of registered slash commands.
func (r *SlashRouter) Commands() []string {
	out := make([]string, 0, len(r.handlers))
	for cmd := range r.handlers {
		out = append(out, cmd)
	}
	sort.Strings(out)
	return out
}

// Dispatch parses input and invokes the registered handler for the leading slash command.
func (r *SlashRouter) Dispatch(input string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(input))
	if len(fields) == 0 {
		return "", fmt.Errorf("empty command")
	}
	rawCmd := fields[0]
	if !strings.HasPrefix(rawCmd, "/") {
		return "", fmt.Errorf("expected slash command (got %q)", rawCmd)
	}
	cmd := normalizeSlashCmd(rawCmd)
	fn, ok := r.handlers[cmd]
	if !ok {
		return "", fmt.Errorf("unknown command %q (available: %s)", cmd, strings.Join(r.Commands(), ", "))
	}
	return fn(fields[1:])
}

func normalizeSlashCmd(cmd string) string {
	c := strings.ToLower(strings.TrimSpace(cmd))
	if c == "" {
		return ""
	}
	if !strings.HasPrefix(c, "/") {
		c = "/" + c
	}
	return c
}
