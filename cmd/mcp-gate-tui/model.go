package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type focusPane int

const (
	paneTable focusPane = iota
	paneViewport
	paneInput
)

type activeTab int

const (
	tabTasks activeTab = iota
	tabWorkers
	tabEvents
)

type tickMsg time.Time

type swarmDataMsg struct {
	snapshot SwarmSnapshot
	err      error
}

type actionResultMsg struct {
	resp string
	err  error
}

type sseEventMsg struct {
	data string
}

// Model is the Bubble Tea state machine for mcp-gate-tui.
type Model struct {
	client   *Client
	interval time.Duration
	width    int
	height   int

	focus   focusPane
	tab     activeTab
	loading bool
	errMsg  string
	lastMsg string

	snapshot SwarmSnapshot
	sseLogs  []string

	spinner  spinner.Model
	table    table.Model
	viewport viewport.Model
	input    textarea.Model
}

var (
	styleHeader = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#F8FAFC")).
			Background(lipgloss.Color("#1E293B")).
			Padding(0, 1)

	styleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#38BDF8")).
			Padding(0, 1)

	styleTabInactive = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#94A3B8")).
				Padding(0, 1)

	stylePane = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#334155")).
			Padding(0, 1)

	stylePaneFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("#38BDF8")).
				Padding(0, 1)

	styleStatusBar = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#CBD5E1")).
			Background(lipgloss.Color("#0F172A")).
			Padding(0, 1)

	styleErr = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171"))
)

// NewModel initializes Bubble Tea components (table, viewport, textarea, spinner).
func NewModel(client *Client, interval time.Duration) Model {
	if interval <= 0 {
		interval = 3 * time.Second
	}

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8"))

	cols := []table.Column{
		{Title: "ID", Width: 10},
		{Title: "Status", Width: 10},
		{Title: "Agent", Width: 12},
		{Title: "Prio", Width: 4},
		{Title: "Note", Width: 42},
	}
	tbl := table.New(
		table.WithColumns(cols),
		table.WithRows(nil),
		table.WithFocused(true),
		table.WithHeight(10),
	)
	ts := table.DefaultStyles()
	ts.Header = ts.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("#334155")).
		BorderBottom(true).
		Bold(true)
	ts.Selected = ts.Selected.
		Foreground(lipgloss.Color("#0F172A")).
		Background(lipgloss.Color("#38BDF8")).
		Bold(true)
	tbl.SetStyles(ts)

	vp := viewport.New(76, 8)
	vp.SetContent("Waiting for data from swarm-gate...")

	ta := textarea.New()
	ta.Placeholder = "Post a message to the board (Enter with Ctrl+S to send, Esc to unfocus)..."
	ta.SetHeight(3)
	ta.SetWidth(76)
	ta.CharLimit = 512

	return Model{
		client:   client,
		interval: interval,
		width:    96,
		height:   28,
		focus:    paneTable,
		tab:      tabTasks,
		loading:  true,
		spinner:  sp,
		table:    tbl,
		viewport: vp,
		input:    ta,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		m.fetchSwarmCmd(),
		m.tickCmd(),
	)
}

func (m Model) fetchSwarmCmd() tea.Cmd {
	c := m.client
	return func() tea.Msg {
		if c == nil {
			return swarmDataMsg{err: fmt.Errorf("client not configured")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		snap, err := c.FetchSwarm(ctx)
		return swarmDataMsg{snapshot: snap, err: err}
	}
}

func (m Model) tickCmd() tea.Cmd {
	return tea.Tick(m.interval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) postNoteCmd(msg string) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		if c == nil {
			return actionResultMsg{err: fmt.Errorf("client not configured")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		resp, err := c.PostSwarmAction(ctx, "board", map[string]any{
			"action": "post",
			"agent":  "tui",
			"room":   "general",
			"tag":    "note",
			"note":   msg,
		})
		return actionResultMsg{resp: resp, err: err}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeComponents()

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)

	case tickMsg:
		m.loading = true
		cmds = append(cmds, m.fetchSwarmCmd(), m.tickCmd())

	case swarmDataMsg:
		m.loading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.errMsg = ""
			m.snapshot = msg.snapshot
			m.syncTable()
			m.syncViewport()
		}

	case sseEventMsg:
		m.sseLogs = append(m.sseLogs, msg.data)
		if len(m.sseLogs) > 200 {
			m.sseLogs = m.sseLogs[len(m.sseLogs)-200:]
		}
		m.syncViewport()

	case actionResultMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.errMsg = ""
			m.lastMsg = "Posted note to board"
			m.input.Reset()
			cmds = append(cmds, m.fetchSwarmCmd())
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			if m.focus != paneInput {
				return m, tea.Quit
			}
		case "tab":
			m.cycleFocus()
		case "1":
			if m.focus != paneInput {
				m.tab = tabTasks
				m.syncTable()
				m.syncViewport()
			}
		case "2":
			if m.focus != paneInput {
				m.tab = tabWorkers
				m.syncTable()
				m.syncViewport()
			}
		case "3":
			if m.focus != paneInput {
				m.tab = tabEvents
				m.syncTable()
				m.syncViewport()
			}
		case "r":
			if m.focus != paneInput {
				m.loading = true
				cmds = append(cmds, m.fetchSwarmCmd())
			}
		case "esc":
			if m.focus == paneInput {
				m.focus = paneTable
				m.input.Blur()
				m.table.Focus()
			}
		case "ctrl+s":
			text := strings.TrimSpace(m.input.Value())
			if text != "" {
				cmds = append(cmds, m.postNoteCmd(text))
			}
		}
	}

	switch m.focus {
	case paneTable:
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		cmds = append(cmds, cmd)
	case paneViewport:
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		cmds = append(cmds, cmd)
	case paneInput:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *Model) cycleFocus() {
	m.table.Blur()
	m.input.Blur()
	switch m.focus {
	case paneTable:
		m.focus = paneViewport
	case paneViewport:
		m.focus = paneInput
		m.input.Focus()
	default:
		m.focus = paneTable
		m.table.Focus()
	}
}

func (m *Model) resizeComponents() {
	innerW := m.width - 4
	if innerW < 40 {
		innerW = 40
	}
	tableH := m.height/3 + 2
	if tableH < 5 {
		tableH = 5
	}
	vpH := m.height - tableH - 12
	if vpH < 4 {
		vpH = 4
	}
	m.table.SetHeight(tableH)
	m.viewport.Width = innerW - 2
	m.viewport.Height = vpH
	m.input.SetWidth(innerW - 2)
}

func (m *Model) syncTable() {
	switch m.tab {
	case tabTasks:
		m.table.SetColumns([]table.Column{
			{Title: "ID", Width: 10},
			{Title: "Status", Width: 10},
			{Title: "Agent", Width: 12},
			{Title: "Prio", Width: 4},
			{Title: "Note", Width: 44},
		})
		rows := make([]table.Row, 0, len(m.snapshot.Board.Tasks))
		for _, t := range m.snapshot.Board.Tasks {
			rows = append(rows, table.Row{
				t.Task,
				t.Status,
				t.Agent,
				fmt.Sprintf("%d", t.Priority),
				truncate(t.Note, 44),
			})
		}
		m.table.SetRows(rows)
	case tabWorkers:
		m.table.SetColumns([]table.Column{
			{Title: "Agent", Width: 14},
			{Title: "Area", Width: 10},
			{Title: "Task", Width: 10},
			{Title: "Age(m)", Width: 7},
			{Title: "Branch", Width: 39},
		})
		rows := make([]table.Row, 0, len(m.snapshot.Board.Who))
		for _, w := range m.snapshot.Board.Who {
			rows = append(rows, table.Row{
				w.Agent,
				w.Area,
				w.Task,
				fmt.Sprintf("%d", w.AgeMin),
				truncate(w.Branch, 39),
			})
		}
		m.table.SetRows(rows)
	case tabEvents:
		m.table.SetColumns([]table.Column{
			{Title: "Time", Width: 20},
			{Title: "Agent", Width: 12},
			{Title: "Tag", Width: 10},
			{Title: "Message", Width: 38},
		})
		rows := make([]table.Row, 0, len(m.snapshot.Board.Inbox))
		for _, ev := range m.snapshot.Board.Inbox {
			rows = append(rows, table.Row{
				ev.TS,
				ev.Agent,
				ev.Tag,
				truncate(ev.Msg, 38),
			})
		}
		m.table.SetRows(rows)
	}
}

func (m *Model) syncViewport() {
	var b strings.Builder
	counts := m.snapshot.Board.Counts
	if len(counts) > 0 {
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
		}
		fmt.Fprintf(&b, "Counts: %s\n", strings.Join(parts, "  "))
	}
	if !m.snapshot.FetchedAt.IsZero() {
		fmt.Fprintf(&b, "Last sync: %s\n", m.snapshot.FetchedAt.Format(time.RFC3339))
	}
	if sel := m.table.SelectedRow(); len(sel) > 0 {
		fmt.Fprintf(&b, "Selected: %s\n", strings.Join(sel, " | "))
	}
	if len(m.sseLogs) > 0 {
		b.WriteString("\nSSE Events:\n")
		for _, line := range m.sseLogs {
			b.WriteString("  " + line + "\n")
		}
	}
	m.viewport.SetContent(b.String())
}

func (m Model) View() string {
	spin := ""
	if m.loading {
		spin = m.spinner.View() + " "
	}
	header := styleHeader.Width(m.width).Render(
		fmt.Sprintf("%sswarm-gate TUI  •  %s", spin, m.client.BaseURL),
	)

	tabs := lipgloss.JoinHorizontal(
		lipgloss.Top,
		renderTab("1 Tasks", m.tab == tabTasks),
		renderTab("2 Workers", m.tab == tabWorkers),
		renderTab("3 Events", m.tab == tabEvents),
	)

	tableStyle := stylePane
	if m.focus == paneTable {
		tableStyle = stylePaneFocused
	}
	vpStyle := stylePane
	if m.focus == paneViewport {
		vpStyle = stylePaneFocused
	}
	inputStyle := stylePane
	if m.focus == paneInput {
		inputStyle = stylePaneFocused
	}

	status := "tab: focus  1/2/3: view  r: refresh  ctrl+s: send note  q: quit"
	if m.errMsg != "" {
		status = styleErr.Render("err: "+m.errMsg) + "  |  " + status
	} else if m.lastMsg != "" {
		status = m.lastMsg + "  |  " + status
	}

	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		tabs,
		tableStyle.Render(m.table.View()),
		vpStyle.Render(m.viewport.View()),
		inputStyle.Render(m.input.View()),
		styleStatusBar.Width(m.width).Render(status),
	)
}

func renderTab(label string, active bool) string {
	if active {
		return styleTabActive.Render(label)
	}
	return styleTabInactive.Render(label)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
