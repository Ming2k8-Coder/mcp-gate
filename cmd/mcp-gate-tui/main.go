package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:8787", "swarm-gate HTTP base URL")
	token := flag.String("token", os.Getenv("SWARM_GATE_TOKEN"), "Bearer token for admin API (optional)")
	interval := flag.Duration("interval", 3*time.Second, "Polling interval for swarm status")
	flag.Parse()

	client := NewClient(*url, *token)
	m := NewModel(client, *interval)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "mcp-gate-tui: %v\n", err)
		os.Exit(1)
	}
}
