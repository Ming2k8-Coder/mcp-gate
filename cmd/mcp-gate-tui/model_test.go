package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestClientFetchSwarmAndPostAction(t *testing.T) {
	var gotAuth string
	var gotAction map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/swarm":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"board": map[string]any{
					"counts": map[string]int{"pending": 2, "claimed": 1},
					"tasks": []map[string]any{
						{"task": "gh-83", "area": "tui", "status": "claimed", "agent": "worker-3", "priority": 1, "note": "bubbletea tui"},
					},
					"who": []map[string]any{
						{"agent": "worker-3", "area": "tui", "task": "gh-83", "branch": "feat/gh-83-tui-bubbletea", "ageMin": 1},
					},
					"inbox": []map[string]any{
						{"ts": "2026-12-31T05:00:00Z", "agent": "worker-3", "tag": "claim", "msg": "claimed gh-83"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/swarm/action":
			_ = json.NewDecoder(r.Body).Decode(&gotAction)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "secret-token")
	snap, err := c.FetchSwarm(context.Background())
	if err != nil {
		t.Fatalf("FetchSwarm: %v", err)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("Authorization = %q, want Bearer secret-token", gotAuth)
	}
	if len(snap.Board.Tasks) != 1 || snap.Board.Tasks[0].Task != "gh-83" {
		t.Fatalf("unexpected tasks: %+v", snap.Board.Tasks)
	}
	if _, err := c.PostSwarmAction(context.Background(), "board", map[string]any{"action": "post", "note": "hi"}); err != nil {
		t.Fatalf("PostSwarmAction: %v", err)
	}
	if gotAction["target"] != "board" {
		t.Fatalf("action target = %v, want board", gotAction["target"])
	}
}

func TestClientStreamSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: ping\ndata: {\"ok\":true}\n\ndata: hello-sse\n\n"))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "")
	var events []string
	if err := c.StreamSSE(context.Background(), "/api/events", func(data string) {
		events = append(events, data)
	}); err != nil {
		t.Fatalf("StreamSSE: %v", err)
	}
	if len(events) != 2 || events[1] != "hello-sse" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestModelUpdateAndView(t *testing.T) {
	c := NewClient("http://127.0.0.1:8787", "")
	m := NewModel(c, 5*time.Second)

	snap := SwarmSnapshot{
		FetchedAt: time.Now(),
		Board: BoardSnapshot{
			Counts: map[string]int{"pending": 3, "claimed": 1},
			Tasks: []BoardTask{
				{Task: "gh-83", Status: "claimed", Agent: "worker-3", Priority: 1, Note: "Integrate Bubble Tea"},
			},
			Who: []BoardWorker{
				{Agent: "worker-3", Area: "tui", Task: "gh-83", Branch: "feat/gh-83-tui-bubbletea", AgeMin: 2},
			},
			Inbox: []BoardEvent{
				{TS: "2026-12-31T05:00:00Z", Agent: "worker-3", Tag: "claim", Msg: "Pulled gh-83"},
			},
		},
	}

	next, _ := m.Update(swarmDataMsg{snapshot: snap})
	m = next.(Model)
	if m.loading {
		t.Fatalf("expected loading=false after swarmDataMsg")
	}
	view := m.View()
	if !strings.Contains(view, "gh-83") || !strings.Contains(view, "worker-3") {
		t.Fatalf("view missing task data:\n%s", view)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = next.(Model)
	if m.tab != tabWorkers {
		t.Fatalf("expected tabWorkers, got %v", m.tab)
	}
	if !strings.Contains(m.View(), "feat/gh-83-tui-bubbletea") {
		t.Fatalf("workers view missing branch")
	}

	next, _ = m.Update(sseEventMsg{data: "event-1"})
	m = next.(Model)
	if !strings.Contains(m.View(), "event-1") {
		t.Fatalf("viewport missing SSE event")
	}
}
