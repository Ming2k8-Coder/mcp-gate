package tui

import (
	"fmt"
	"strings"
)

// BoardRow represents a single task row displayed in the interactive TUI board table.
type BoardRow struct {
	Task     string
	Area     string
	Status   string
	Agent    string
	Branch   string
	Priority int
}

// BoardAction describes an action emitted by a keyboard shortcut on the board table.
type BoardAction struct {
	Kind string // "claim", "requeue", "done", "reap"
	Task string
}

var statusFilterOrder = []string{"all", "pending", "claimed", "done", "failed"}

// BoardTable manages filtering, cursor navigation, keybindings, and rendering
// for the interactive Board table without any external TUI dependencies.
type BoardTable struct {
	rows         []BoardRow
	areaFilter   string
	statusFilter string
	cursor       int
}

// NewBoardTable constructs a BoardTable with default "all" filters.
func NewBoardTable(rows []BoardRow) *BoardTable {
	t := &BoardTable{
		areaFilter:   "all",
		statusFilter: "all",
	}
	t.SetRows(rows)
	return t
}

// SetRows replaces the backing task rows and clamps the cursor.
func (t *BoardTable) SetRows(rows []BoardRow) {
	t.rows = append([]BoardRow(nil), rows...)
	t.clampCursor()
}

// SetAreaFilter filters rows by area ("" or "all" shows all areas).
func (t *BoardTable) SetAreaFilter(area string) {
	a := strings.ToLower(strings.TrimSpace(area))
	if a == "" {
		a = "all"
	}
	t.areaFilter = a
	t.clampCursor()
}

// SetStatusFilter filters rows by status ("" or "all" shows all statuses).
func (t *BoardTable) SetStatusFilter(status string) {
	s := strings.ToLower(strings.TrimSpace(status))
	if s == "" {
		s = "all"
	}
	t.statusFilter = s
	t.clampCursor()
}

// CycleStatusFilter advances the status filter through all -> pending -> claimed -> done -> failed.
func (t *BoardTable) CycleStatusFilter() string {
	idx := 0
	for i, s := range statusFilterOrder {
		if s == t.statusFilter {
			idx = i
			break
		}
	}
	t.statusFilter = statusFilterOrder[(idx+1)%len(statusFilterOrder)]
	t.clampCursor()
	return t.statusFilter
}

// Filtered returns rows matching the active area and status filters.
func (t *BoardTable) Filtered() []BoardRow {
	var out []BoardRow
	for _, r := range t.rows {
		if t.areaFilter != "all" && !strings.EqualFold(r.Area, t.areaFilter) {
			continue
		}
		if t.statusFilter != "all" && !strings.EqualFold(r.Status, t.statusFilter) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Selected returns the currently highlighted row, if any.
func (t *BoardTable) Selected() (BoardRow, bool) {
	rows := t.Filtered()
	if len(rows) == 0 || t.cursor < 0 || t.cursor >= len(rows) {
		return BoardRow{}, false
	}
	return rows[t.cursor], true
}

func (t *BoardTable) clampCursor() {
	n := len(t.Filtered())
	if n == 0 {
		t.cursor = 0
		return
	}
	if t.cursor < 0 {
		t.cursor = 0
	} else if t.cursor >= n {
		t.cursor = n - 1
	}
}

// HandleKey processes a navigation, filter, or task-action keypress.
func (t *BoardTable) HandleKey(key string) (BoardAction, bool) {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "j", "down":
		t.cursor++
		t.clampCursor()
		return BoardAction{}, false
	case "k", "up":
		t.cursor--
		t.clampCursor()
		return BoardAction{}, false
	case "s":
		t.CycleStatusFilter()
		return BoardAction{}, false
	case "c":
		if sel, ok := t.Selected(); ok {
			return BoardAction{Kind: "claim", Task: sel.Task}, true
		}
	case "r":
		if sel, ok := t.Selected(); ok {
			return BoardAction{Kind: "requeue", Task: sel.Task}, true
		}
	case "d":
		if sel, ok := t.Selected(); ok {
			return BoardAction{Kind: "done", Task: sel.Task}, true
		}
	case "x":
		return BoardAction{Kind: "reap"}, true
	}
	return BoardAction{}, false
}

// Render formats the filtered board table as plain terminal text.
func (t *BoardTable) Render() string {
	rows := t.Filtered()
	var b strings.Builder
	fmt.Fprintf(&b, "Board [area=%s | status=%s | rows=%d]\n", t.areaFilter, t.statusFilter, len(rows))
	b.WriteString("  TASK       AREA       STATUS     AGENT          PRI\n")
	if len(rows) == 0 {
		b.WriteString("  (no matching tasks)\n")
	} else {
		for i, r := range rows {
			mark := " "
			if i == t.cursor {
				mark = ">"
			}
			agent := r.Agent
			if agent == "" {
				agent = "-"
			}
			fmt.Fprintf(&b, "%s %-10s %-10s %-10s %-14s %d\n",
				mark, truncate(r.Task, 10), truncate(r.Area, 10), truncate(r.Status, 10), truncate(agent, 14), r.Priority)
		}
	}
	b.WriteString("[j/k] move  [s] status  [c] claim  [r] requeue  [d] done  [x] reap\n")
	return b.String()
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 1 {
		return s[:max]
	}
	return s[:max-1] + "~"
}
