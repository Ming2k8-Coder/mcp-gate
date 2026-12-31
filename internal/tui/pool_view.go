package tui

import (
	"fmt"
	"strings"
	"time"
)

// PoolEntry represents a worker or Gemini account profile in the TUI Pool view.
type PoolEntry struct {
	ID           string
	Role         string
	Status       string
	CurrentTask  string
	Calls        int
	Errors       int
	RemainingPct float64
	ResetAt      time.Time
}

// PoolAction describes a keyboard-triggered control action on a worker/account.
type PoolAction struct {
	Kind string // "pause", "resume", "cooldown"
	ID   string
}

// FormatCountdown formats the remaining time until resetAt as a compact string.
func FormatCountdown(resetAt, now time.Time) string {
	if resetAt.IsZero() {
		return "-"
	}
	rem := resetAt.Sub(now)
	if rem <= 0 {
		return "ready"
	}
	sec := int((rem + time.Second - 1) / time.Second)
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// PoolView manages cursor navigation, Pause/Resume/Cooldown keybindings, and
// live VxUbXb countdown rendering for workers and Gemini account profiles.
type PoolView struct {
	entries []PoolEntry
	cursor  int
}

// NewPoolView constructs a PoolView from entries.
func NewPoolView(entries []PoolEntry) *PoolView {
	v := &PoolView{}
	v.SetEntries(entries)
	return v
}

// SetEntries replaces the displayed pool entries and clamps the cursor.
func (v *PoolView) SetEntries(entries []PoolEntry) {
	v.entries = append([]PoolEntry(nil), entries...)
	if len(v.entries) == 0 {
		v.cursor = 0
		return
	}
	if v.cursor < 0 {
		v.cursor = 0
	} else if v.cursor >= len(v.entries) {
		v.cursor = len(v.entries) - 1
	}
}

// Selected returns the currently selected entry, if any.
func (v *PoolView) Selected() (PoolEntry, bool) {
	if len(v.entries) == 0 || v.cursor < 0 || v.cursor >= len(v.entries) {
		return PoolEntry{}, false
	}
	return v.entries[v.cursor], true
}

// HandleKey processes navigation and Pause/Resume/Cooldown keys.
func (v *PoolView) HandleKey(key string) (PoolAction, bool) {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "j", "down":
		if v.cursor < len(v.entries)-1 {
			v.cursor++
		}
		return PoolAction{}, false
	case "k", "up":
		if v.cursor > 0 {
			v.cursor--
		}
		return PoolAction{}, false
	case "p":
		if sel, ok := v.Selected(); ok {
			return PoolAction{Kind: "pause", ID: sel.ID}, true
		}
	case "u", "r":
		if sel, ok := v.Selected(); ok {
			return PoolAction{Kind: "resume", ID: sel.ID}, true
		}
	case "c":
		if sel, ok := v.Selected(); ok {
			return PoolAction{Kind: "cooldown", ID: sel.ID}, true
		}
	}
	return PoolAction{}, false
}

// Render formats the pool table with live VxUbXb refill countdowns as of now.
func (v *PoolView) Render(now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Worker & Account Pool [count=%d]\n", len(v.entries))
	b.WriteString("  ID         ROLE       STATUS     QUOTA   REFILL     CALL/ERR\n")
	if len(v.entries) == 0 {
		b.WriteString("  (no workers or accounts)\n")
	} else {
		for i, e := range v.entries {
			mark := " "
			if i == v.cursor {
				mark = ">"
			}
			cd := FormatCountdown(e.ResetAt, now)
			fmt.Fprintf(&b, "%s %-10s %-10s %-10s %5.0f%%  %-10s %d/%d\n",
				mark, clipCell(e.ID, 10), clipCell(e.Role, 10), clipCell(e.Status, 10),
				e.RemainingPct, cd, e.Calls, e.Errors)
		}
	}
	b.WriteString("[j/k] move  [p] pause  [u/r] resume  [c] cooldown\n")
	return b.String()
}

func clipCell(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 1 {
		return s[:max]
	}
	return s[:max-1] + "~"
}
