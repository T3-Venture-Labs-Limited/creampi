package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
)

// The OpenSpec block above the prompt. It takes the layout of the Pi OpenSpec status
// widget (one change in three lines; several as a title and a line each) but is drawn by creampi
// from its own snapshot, so it can be sized, capped and clicked. While the subagent block lists children
// it is one line, so the two together do not push the chat off the screen.

const (
	osBlockMax   = 5  // most rows the block ever takes
	osShortBelow = 30 // terminals with fewer rows get a single line
	osBarWidth   = 10
)

// osBlockRows is how many rows the block takes. It follows the same rules as osBlock but draws
// nothing, because the layout asks for it on every frame and every mouse event.
func (m *Model) osBlockRows() int {
	s := m.os.snap
	if !s.Shown() {
		return 0
	}
	if s.Missing {
		return 1
	}
	n := len(s.Changes)
	switch {
	case n == 0 && s.Err != "":
		return 1
	case n == 0:
		return 0
	case m.h < osShortBelow, m.subBlockRows() > 1: // short on rows, or the subagent block is listing children
		return 1
	case n == 1:
		return 3
	}
	return 1 + min(n, osBlockMax-1)
}

// osBlock draws the block at the given width. refs[i] is the change the click on line i opens
// ("" when no change is meant).
func (m *Model) osBlock(width int) (lines, refs []string) {
	s := m.os.snap
	rows := m.osBlockRows()
	if rows == 0 {
		return nil, nil
	}
	st := &m.styles
	width = max(width, 1)
	cut := func(s string) string { return ansi.Truncate(s, width, "…") }
	switch {
	case s.Missing:
		return []string{cut(st.Warn.Render("OpenSpec CLI not found"))}, []string{""}
	case len(s.Changes) == 0:
		return []string{cut(st.Warn.Render("⚠ OpenSpec: " + s.Err))}, []string{""}
	}
	stale := ""
	if s.Stale {
		stale = st.Warn.Render(" · stale")
	}
	first := s.Changes[0].Name

	var out []string
	switch {
	case rows == 1:
		out = []string{m.osShortLine(width, stale)}
	case len(s.Changes) == 1:
		out = m.osSingle(s.Changes[0], width, stale)
	default:
		out = m.osMulti(width, rows-1, stale)
	}
	refs = make([]string, len(out))
	for i := range out {
		out[i] = cut(out[i])
		refs[i] = first
	}
	if len(s.Changes) > 1 && rows > 1 { // each change line opens its own change
		for i := 1; i < len(out); i++ {
			refs[i] = s.Changes[i-1].Name
		}
	}
	return out, refs
}

// osShortLine is the one-line form for short terminals: "◐ OpenSpec · 3 active · name 4/9".
func (m *Model) osShortLine(width int, stale string) string {
	st := &m.styles
	s := m.os.snap
	c := s.Changes[0]
	head := m.osIcon(c) + " " + st.Muted.Render("OpenSpec")
	if n := len(s.Changes); n > 1 {
		head += st.Muted.Render(fmt.Sprintf(" · %d active", n))
	}
	tail := " " + st.Subtle.Render(tasksText(c)) + stale
	room := width - ansi.StringWidth(head) - ansi.StringWidth(" · ") - ansi.StringWidth(tail)
	return head + st.Muted.Render(" · ") + st.Base.Render(ansi.Truncate(c.Name, max(room, 4), "…")) + tail
}

// osSingle is the three-line form of one change: name and schema, artifacts, task bar.
func (m *Model) osSingle(c openspec.Change, width int, stale string) []string {
	st := &m.styles
	name := m.osIcon(c) + " " + st.Base.Render(c.Name)
	if c.Schema != "" {
		name += " " + st.Muted.Render("("+c.Schema+")")
	}
	out := []string{name + stale}

	label := st.Muted.Render("Artifacts: ")
	switch {
	case c.Err != "":
		out = append(out, st.Warn.Render("status: "+c.Err))
	default:
		full := m.osArtifacts(c, true)
		if ansi.StringWidth(label)+ansi.StringWidth(full) > width {
			full = m.osArtifacts(c, false)
		}
		out = append(out, label+full)
	}

	tasks := st.Muted.Render("Tasks: ")
	if c.Total == 0 {
		out = append(out, tasks+st.Subtle.Render("no tasks"))
	} else {
		out = append(out, tasks+m.osBar(c.Done, c.Total)+" "+st.Subtle.Render(tasksText(c)))
	}
	return out
}

// osMulti is the title line and one line per change, at most shown of them.
func (m *Model) osMulti(width, shown int, stale string) []string {
	st := &m.styles
	s := m.os.snap
	n := len(s.Changes)
	shown = min(shown, n)

	title := fmt.Sprintf("OpenSpec · %d active", n)
	if n > shown {
		title += fmt.Sprintf(" · +%d more", n-shown)
	}
	out := []string{st.Muted.Render(title) + stale}

	nameW := 0
	for _, c := range s.Changes[:shown] {
		nameW = max(nameW, ansi.StringWidth(c.Name))
	}
	nameW = min(nameW, max(width*3/10, 12))

	line := func(c openspec.Change, full bool) string {
		name := ansi.Truncate(c.Name, nameW, "…")
		pad := strings.Repeat(" ", max(nameW-ansi.StringWidth(name), 0))
		l := m.osIcon(c) + " " + st.Base.Render(name) + pad + "  "
		if c.Err != "" {
			l += st.Warn.Render("status: " + c.Err)
		} else {
			l += m.osArtifacts(c, full)
		}
		l += "  " + st.Subtle.Render(tasksText(c))
		if c.Err == "" {
			if b := blockedIDs(c); len(b) > 0 {
				l += " " + st.Warn.Render("(blocked: "+strings.Join(b, ", ")+")")
			}
		}
		return l
	}
	full := true
	for _, c := range s.Changes[:shown] {
		if ansi.StringWidth(line(c, true)) > width {
			full = false // initials for every line, so the columns stay lined up
			break
		}
	}
	for _, c := range s.Changes[:shown] {
		out = append(out, line(c, full))
	}
	return out
}

func blockedIDs(c openspec.Change) []string {
	var out []string
	for _, a := range c.Artifacts {
		if a.Status == "blocked" {
			out = append(out, a.ID)
		}
	}
	return out
}

// osIcon is the change's status icon in its colour.
func (m *Model) osIcon(c openspec.Change) string {
	st := &m.styles
	icon := changeIcon(c)
	switch icon {
	case "●":
		return st.OK.Render(icon)
	case "⊘", "!":
		return st.Warn.Render(icon)
	}
	return st.Info.Render(icon)
}

// osArtifacts lists the artifacts with their state icons, by full name or by initial.
func (m *Model) osArtifacts(c openspec.Change, full bool) string {
	st := &m.styles
	var parts []string
	for _, a := range c.Artifacts {
		name := a.ID
		if !full && name != "" {
			name = string([]rune(name)[:1])
		}
		style := st.Muted
		switch a.Status {
		case "done":
			style = st.OK
		case "ready":
			style = st.Info
		}
		parts = append(parts, style.Render(artifactIcon(a.Status)+" "+name))
	}
	return strings.Join(parts, " ")
}

// osBar is a small progress bar: "████░░░░░░".
func (m *Model) osBar(done, total int) string {
	st := &m.styles
	if total <= 0 {
		return ""
	}
	filled := min(max(done*osBarWidth/total, 0), osBarWidth)
	if done > 0 && filled == 0 {
		filled = 1
	}
	return st.OK.Render(strings.Repeat("█", filled)) + st.Faint.Render(strings.Repeat("░", osBarWidth-filled))
}
