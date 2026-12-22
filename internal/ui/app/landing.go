package app

import (
	"fmt"
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Version is shown on the landing screen; main sets it.
var Version = "dev"

// landingMsg carries the MCP server names, read once off the UI goroutine.
type landingMsg struct{ mcp []string }

// loadLanding reads the configured MCP servers for the landing screen's columns.
func (m *Model) loadLanding() tea.Cmd {
	agent, cwd := m.agentDir, m.cwd
	if agent == "" {
		return nil
	}
	return func() tea.Msg {
		servers, _ := mcp.Load(settings.Load(agent, cwd), nil)
		var names []string
		for _, s := range servers {
			names = append(names, s.Name)
		}
		return landingMsg{mcp: names}
	}
}

// showLanding is true for a session that has nothing in it yet: no messages, no
// running turn, and the history has been read (so a resumed session never
// flashes it).
func (m *Model) showLanding() bool {
	if m.boot.on {
		return !m.boot.resuming
	}
	return m.be != nil && !m.rebuilding && m.list.Len() == 0 && !m.working && m.crash == nil
}

// landingActions are the quick actions and their keys; each key is bound
// globally, so they work from the prompt.
var landingActions = [][2]string{
	{"ctrl+s", "resume a session"},
	{"ctrl+p", "commands and worktrees"},
	{"F2", "settings"},
	{"/skills", "extensions, skills and MCP"},
	{"ctrl+/", "the keys of each place"},
}

// landingGap is the columns between the logo and the text beside it on the start screen.
const landingGap = 3

func (m *Model) landingView(r image.Rectangle) string {
	st := &m.styles
	w, h := r.Dx(), r.Dy()
	center := func(s string) string { return lipgloss.PlaceHorizontal(w, lipgloss.Center, s) }
	block := func(lines []string) []string { // a left-aligned block, centred as a whole
		return strings.Split(center(lipgloss.NewStyle().Align(lipgloss.Left).Render(strings.Join(lines, "\n"))), "\n")
	}

	// the blocks, from the one that goes first when room runs out to the one that never does
	const tagline = "a terminal front end for Pi"
	ver := "v" + strings.TrimPrefix(Version, "v")
	var header []string
	switch {
	case w >= logo.Width+landingGap+len(tagline): // the logo with the name, version and tagline beside it
		header = block(logo.Beside(m.logoLook(), [3]string{st.Base.Bold(true).Render("creampi"), st.Faint.Render(ver), st.Muted.Render(tagline)}, landingGap))
	case w >= len(tagline): // the tagline does not fit beside it: it goes under
		header = block(logo.Beside(m.logoLook(), [3]string{st.Base.Bold(true).Render("creampi"), st.Faint.Render(ver), ""}, landingGap))
		header = append(header, "", center(st.Muted.Render(tagline)))
	default:
		header = []string{center(theme.Gradient("creampi", st.T.Primary, st.T.Secondary, true) + st.Faint.Render("  "+ver)), center(st.Muted.Render(tagline))}
	}
	short := []string{center(theme.Gradient("creampi", st.T.Primary, st.T.Secondary, true) + st.Faint.Render("  "+ver))}

	where := m.cwd
	if home := m.homeDir(); home != "" && strings.HasPrefix(where, home) {
		where = "~" + strings.TrimPrefix(where, home)
	}
	if m.branch != "" {
		where += "  ⎇ " + m.branch
	}
	place := []string{center(st.Base.Render(ansi.Truncate(where, max(w-4, 10), "…")))}
	if m.profile != "" {
		place = append(place, center(st.Muted.Render("profile ")+st.Primary.Render(ansi.Truncate(m.profile, max(w-14, 6), "…"))))
	}
	if joined := m.statusJoined(); joined != "" { // there is no sidebar or header on this screen
		place = append(place, center(ansi.Truncate(joined, max(w-4, 10), "…")))
	}

	if name := modelText(m.promptLabelName(), max(w-14, 6)); name != "" { // the border no longer carries it
		line := st.Base.Render(name)
		if lvl := strings.TrimSpace(m.thinking); lvl != "" {
			line += st.Faint.Render("  ◇ " + lvl)
		}
		place = append(place, center(line))
	}

	if m.boot.on {
		place = append(place, center(m.clock.Spinner()+" "+st.Muted.Render("starting Pi…")))
	}

	var exts []string
	for _, e := range m.exts {
		exts = append(exts, e.Name)
	}
	cols := []landingCol{{"Extensions", exts}, {"MCP servers", m.landMCP}, {"Skills", m.skills}}
	var colBlocks [][]string // each is shown or dropped whole
	if w >= 84 {
		var parts []string
		for _, c := range cols {
			parts = append(parts, c.render(st, 26, 7))
		}
		colBlocks = [][]string{strings.Split(center(lipgloss.JoinHorizontal(lipgloss.Top, parts[0], "  ", parts[1], "  ", parts[2])), "\n")}
	} else {
		for _, c := range cols[:2] {
			colBlocks = append(colBlocks, strings.Split(center(c.render(st, min(w-4, 40), 3)), "\n"))
		}
	}

	var acts []string
	for _, a := range landingActions {
		acts = append(acts, st.Primary.Render(fmt.Sprintf("%-8s", a[0]))+" "+st.Muted.Render(a[1]))
	}
	actBlock := block(acts)

	// The notifications line takes its room first; the logo, columns and quick actions share
	// what is left, and whatever does not fit is dropped whole, the quick actions first.
	notes := m.landingNotices(w, min(max(h/2, 3), 8))
	var noteBlock []string
	if len(notes) > 0 {
		noteBlock = block(notes)
	}

	assemble := func(head []string, withCols int, withActs bool) []string {
		out := append([]string(nil), head...)
		out = append(out, "")
		out = append(out, place...)
		if withCols > 0 {
			out = append(out, "")
			for _, cb := range colBlocks[:withCols] {
				out = append(out, cb...)
			}
		}
		if withActs {
			out = append(out, "")
			out = append(out, actBlock...)
		}
		if len(noteBlock) > 0 {
			out = append(out, "")
			out = append(out, noteBlock...)
		}
		return out
	}
	var out []string
	for _, try := range []struct {
		head []string
		cols int
		acts bool
	}{
		{header, len(colBlocks), true}, {header, len(colBlocks), false}, {header, 1, false}, {header, 0, false},
		{short, 1, false}, {short, 0, false},
	} {
		out = assemble(try.head, try.cols, try.acts)
		if len(out) <= h {
			break
		}
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, strings.Join(out, "\n"))
}

// landingNotices is the start screen's line about notifications: how many arrived and how to read them.
func (m *Model) landingNotices(_, rows int) []string {
	b := m.notificationsBadge()
	if b == "" || rows < 1 {
		return nil
	}
	word := "notifications"
	if m.ntf.unread() == 1 {
		word = "notification"
	}
	return []string{b + " " + m.styles.Muted.Render(word) + "  " + m.styles.Faint.Render("/notifications reads them")}
}

type landingCol struct {
	title string
	names []string
}

func (c landingCol) render(st *theme.Styles, width, rows int) string {
	lines := []string{st.Muted.Render(fmt.Sprintf("%s (%d)", c.title, len(c.names)))}
	if len(c.names) == 0 {
		lines = append(lines, st.Faint.Render("none"))
	}
	for i, n := range c.names {
		if i >= rows-1 && len(c.names) > rows {
			lines = append(lines, st.Faint.Render(fmt.Sprintf("+%d more", len(c.names)-i)))
			break
		}
		lines = append(lines, st.Subtle.Render("• "+ansi.Truncate(n, width-2, "…")))
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
}
