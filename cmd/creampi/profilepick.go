package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// pickModel is the list shown before creampi starts when there is more than one Pi profile
// and none was named. It is a screen of its own: nothing here needs a running Pi.
type pickModel struct {
	list      []profile.Profile
	cur       int
	home      string
	st        theme.Styles
	w, h      int
	chosen    *profile.Profile
	cancelled bool
	look      logo.Look // how the logo is drawn on this terminal
	lookKnown bool      // the terminal has said whether its background is light
}

func newPickModel(list []profile.Profile, last, home string) pickModel {
	m := pickModel{list: list, home: home, st: theme.Build(theme.Charm()), w: 80, h: 24}
	for i, p := range list {
		if p.Name == last {
			m.cur = i
		}
	}
	return m
}

func (m pickModel) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m pickModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg: // the logo sits on the terminal's own background
		m.look.Light, m.lookKnown = !msg.IsDark(), true
	case tea.ColorProfileMsg:
		m.look.NoColor = msg.Profile <= colorprofile.Ascii
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up", "k", "ctrl+p":
			m.cur = (m.cur - 1 + len(m.list)) % len(m.list)
		case "down", "j", "ctrl+n":
			m.cur = (m.cur + 1) % len(m.list)
		case "home", "g":
			m.cur = 0
		case "end", "G":
			m.cur = len(m.list) - 1
		case "enter":
			p := m.list[m.cur]
			m.chosen = &p
			return m, tea.Quit
		case "esc", "ctrl+c", "q":
			m.cancelled = true
			return m, tea.Quit
		}
	}
	return m, nil
}

// rowLines is one profile as two lines: the name, then its folders.
func (m pickModel) rowLines(i, width int) []string {
	p := m.list[i]
	on := i == m.cur
	mark, name := "  ", m.st.Base.Render(p.Name)
	if on {
		mark, name = m.st.Primary.Render("❯ "), m.st.Primary.Bold(true).Render(p.Name)
	}
	agent := profile.Short(p.AgentDir, m.home)
	detail := "agent " + agent
	if p.Dir != "" {
		detail += "  ·  starts in " + profile.Short(p.Dir, m.home)
	}
	return []string{
		ansi.Truncate(mark+name, width, "…"),
		ansi.Truncate("  "+m.st.Muted.Render(detail), width, "…"),
	}
}

// banner is the creampi logo for the top of the screen with the name and what this screen is
// beside it, when that leaves room for at least two profiles; else the name in colour. The rows come
// back centred in w columns.
func (m pickModel) banner(w, h int) []string {
	const around = 4 // a blank above, the heading line with a blank either side
	const gap = 3
	// the footer takes two rows, and at least two profiles (two rows each) must stay visible
	if w < logo.Width+gap+len("choose a Pi profile")+4 || h-logo.Height-around-2 < 2*min(len(m.list), 2) {
		return nil
	}
	look := m.look
	if !m.lookKnown {
		look.Light = theme.IsLight(m.st.T.Bg)
	}
	rows := logo.Beside(look, [3]string{m.st.Base.Bold(true).Render("creampi"), m.st.Muted.Render("choose a Pi profile"), ""}, gap)
	width := 0
	for _, r := range rows {
		width = max(width, ansi.StringWidth(r))
	}
	pad := strings.Repeat(" ", max((w-width)/2, 0))
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = pad + r
	}
	return out
}

// view is exactly h rows of at most w columns.
func (m pickModel) view() string {
	w, h := max(m.w, 20), max(m.h, 6)
	centre := func(s string) string { return strings.Repeat(" ", max((w-ansi.StringWidth(s))/2, 0)) + s }
	var head []string
	banner := m.banner(w, h)
	if banner != nil {
		head = append(head, "")
		head = append(head, banner...)
		head = append(head, "")
	} else {
		head = []string{theme.Gradient("creampi", m.st.T.Primary, m.st.T.Secondary, true) + m.st.Muted.Render("  choose a Pi profile"), ""}
	}
	foot := []string{"", m.st.Faint.Render("↑↓ choose · enter start · esc quit")}
	room := h - len(head) - len(foot)
	per := 3                    // two lines and a blank line
	if room < len(m.list)*per { // too many to show: scroll so the cursor stays in view
		per = 2
	}
	visible := max(room/per, 1)
	first := min(max(m.cur-visible/2, 0), max(len(m.list)-visible, 0))
	var body []string
	for i := first; i < len(m.list) && i < first+visible; i++ {
		body = append(body, m.rowLines(i, w)...)
		if per == 3 {
			body = append(body, "")
		}
	}
	if banner != nil { // the list sits under the banner, as a block centred on it
		blockW := min(w-2, 72)
		pad := strings.Repeat(" ", max((w-blockW)/2, 0))
		for i, ln := range body {
			body[i] = pad + ansi.Truncate(ln, blockW, "…")
		}
		foot[1] = centre(foot[1])
	}
	lines := append(append([]string(nil), head...), body...)
	for len(lines) < h-len(foot) {
		lines = append(lines, "")
	}
	lines = append(lines[:min(len(lines), h-len(foot))], foot...)
	for i, ln := range lines {
		lines[i] = ansi.Truncate(ln, w, "")
	}
	return strings.Join(lines, "\n")
}

func (m pickModel) View() tea.View {
	v := tea.NewView(m.view())
	v.AltScreen = true
	return v
}

// pickProfile shows the list and returns the choice; ok is false when the user left it.
func pickProfile(list []profile.Profile, last string) (profile.Profile, bool, error) {
	home, _ := homeDir()
	final, err := tea.NewProgram(newPickModel(list, last, home)).Run()
	if err != nil {
		return profile.Profile{}, false, fmt.Errorf("the profile list: %w", err)
	}
	pm, _ := final.(pickModel)
	if pm.chosen == nil {
		return profile.Profile{}, false, nil
	}
	return *pm.chosen, true, nil
}
