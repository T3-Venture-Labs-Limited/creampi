// Package sidebar draws the session sidebar and the compact header's context
// percentage (design D4, screen-layout spec).
package sidebar

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Entry is one row in a section.
type Entry struct {
	Label string
	Mark  string // extra, dimmed: "UI replaced", "load error"
	Ref   string // what the entry stands for, e.g. "openspec:add-auth"
	Info  bool   // a detail line under an entry: drawn dim, not selectable
	Warn  bool   // drawn in the warning colour
	Plain bool   // a status entry: drawn like the others in the section, in the subtle colour

	// A coloured entry: Lead is its first mark ("✗", "M", "?") in the colour of Kind, then the
	// label, then Badges (diagnostic counts) or Add and Del (the lines a file gained and lost) at the
	// right, each in its own colour.
	Kind     Kind
	Lead     string
	Badges   []Badge
	Add, Del string

	// Totals makes the entry a section's totals line: its parts joined by " · ", each in the colour of its
	// kind. It is selectable, and Enter on it opens the section's full view (its Ref says which).
	Totals []Badge
}

// Section is a ruled group. Empty sections are not drawn.
type Section struct {
	Title string
	// Cmd is the command that opens the section's full view, drawn at the end of its rule: "/diff".
	Cmd     string
	Entries []Entry
}

// Line is one of the session's lines under its name: the worktree, the profile's health.
type Line struct {
	Text string
	Warn bool // drawn in the warning colour
	// Kind colours the line by severity (KindError red, KindWarning yellow); KindNone leaves it to Warn.
	Kind Kind
	// Ref makes the line selectable: Enter on it does what the ref says (the profile's health window).
	Ref string
}

// Kind is what an entry's colour says: how severe a diagnostic is, or what happened to a file.
type Kind int

const (
	KindNone      Kind = iota
	KindError          // red
	KindWarning        // yellow
	KindAdded          // green
	KindModified       // yellow
	KindDeleted        // red
	KindRenamed        // the secondary accent
	KindUntracked      // blue
)

// Badge is a short coloured text.
type Badge struct {
	Text string
	Kind Kind
}

// Style is the colour of a kind.
func (k Kind) Style(st *theme.Styles) lipgloss.Style {
	switch k {
	case KindError, KindDeleted:
		return st.Err
	case KindWarning, KindModified:
		return st.Warn
	case KindAdded:
		return st.OK
	case KindRenamed:
		return st.Secondary
	case KindUntracked:
		return st.Info
	}
	return st.Subtle
}

// Data is everything the sidebar shows.
type Data struct {
	// Phase is one more than the frame of the travelling fill while a turn runs, and 0 for a still banner
	// (idle, or reduced motion).
	Phase   int
	Tall    bool      // screen is at least 40 rows: the banner shows the logo, else the name on one line
	Look    logo.Look // how the logo is drawn: for a light or a dark background, with or without colour
	Version string    // shown beside the logo
	Profile string    // the Pi profile creampi runs under, shown beside the logo
	Title   string
	// Lines are the session's lines under its name (the worktree, the profile's health). Nothing the
	// mode line shows is here: not the folder, the branch, the model, the context use or the cost.
	Lines    []Line
	Sections []Section

	Scroll  int // first content line shown
	Focused bool
	Sel     int // flat entry index, -1 for none
}

// Flat lists every selectable entry, in draw order: a selectable line under the session's name first.
func Flat(d Data) []Entry {
	var out []Entry
	for _, ln := range d.Lines {
		if ln.Ref != "" {
			out = append(out, Entry{Label: ln.Text, Ref: ln.Ref})
		}
	}
	for _, s := range d.Sections {
		for _, e := range s.Entries {
			if !e.Info {
				out = append(out, e)
			}
		}
	}
	return out
}

// PercentText is "42%" or "?%".
func PercentText(p *float64) string {
	if p == nil {
		return "?%"
	}
	return fmt.Sprintf("%.0f%%", *p)
}

// PercentStyle is the warning colour from 70% and the error colour from 90%.
func PercentStyle(p *float64, st *theme.Styles) lipgloss.Style {
	if p == nil {
		return st.Muted
	}
	switch {
	case *p >= 90:
		return st.Err
	case *p >= 70:
		return st.Warn
	default:
		return st.Subtle
	}
}

// EntryLine is the content line of flat entry i, so the view can scroll it
// into sight. -1 if there is no such entry.
func EntryLine(d Data, width, i int, st *theme.Styles) int {
	d.Scroll = 0
	_, marks := build(d, width, st)
	if i < 0 || i >= len(marks) {
		return -1
	}
	return marks[i]
}

func build(d Data, width int, st *theme.Styles) (lines []string, marks []int) {
	inner := max(width-1, 1)
	add := func(s string) { lines = append(lines, " "+ansi.Truncate(s, inner, "…")) }

	for _, ln := range banner(d, inner, st) {
		add(ln)
	}
	add("")
	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = "New session"
	}
	wrapped := strings.Split(ansi.Wrap(title, inner, ""), "\n")
	if len(wrapped) > 2 {
		wrapped = wrapped[:2]
	}
	for _, ln := range wrapped {
		add(st.Base.Render(ln))
	}
	flat := 0
	for _, ln := range d.Lines {
		style := st.Subtle
		switch {
		case ln.Kind == KindError:
			style = st.Err
		case ln.Kind == KindWarning || ln.Warn:
			style = st.Warn
		}
		text := ln.Text
		if ln.Ref != "" { // a selectable line: the marker, and the primary colour while it is highlighted
			marks = append(marks, len(lines))
			if d.Focused && flat == d.Sel {
				style, text = st.Primary, "▸ "+text
			}
			flat++
		}
		add(style.Render(ansi.Truncate(text, inner, "…")))
	}
	for _, sec := range d.Sections {
		if len(sec.Entries) == 0 {
			continue
		}
		add("")
		add(Rule(sec.Title, sec.Cmd, inner, st))
		for _, e := range sec.Entries {
			if e.Info {
				label := "  " + ansi.Truncate(e.Label, max(inner-2, 1), "…")
				switch {
				case e.Warn:
					add(st.Warn.Render(ansi.Strip(label)))
				case e.Plain:
					add(st.Subtle.Render(label))
				default:
					add(st.Muted.Render(label))
				}
				continue
			}
			prefix := ""
			style := st.Subtle
			if d.Focused && flat == d.Sel {
				style = st.Primary
				prefix = "▸ "
			}
			marks = append(marks, len(lines))
			if len(e.Totals) > 0 {
				for i, ln := range totalsLines(e, prefix, style, inner, st) {
					if i == 0 {
						add(ln)
					} else {
						lines = append(lines, " "+ln)
					}
				}
				flat++
				continue
			}
			if e.Lead != "" || len(e.Badges) > 0 || e.Add != "" || e.Del != "" {
				add(coloured(e, prefix, style, inner, st))
				flat++
				continue
			}
			mark := ""
			if e.Mark != "" {
				mark = "  " + e.Mark
			}
			room := inner - ansi.StringWidth(prefix) - ansi.StringWidth(mark)
			label := prefix + ansi.Truncate(e.Label, max(room, 1), "…") + mark
			add(style.Render(label))
			flat++
		}
	}
	return lines, marks
}

// bannerGap is the columns between the logo and the text beside it.
const bannerGap = 3

// banner is the top of the sidebar: a band of slashes, a blank row, the logo with creampi, the
// profile and the version beside its second to fourth rows, a blank row, and a band again. It is
// the same at both sidebar widths. On a short screen it is the name in colour, and the profile and
// the version on the next row.
func banner(d Data, inner int, st *theme.Styles) []string {
	ver := ""
	if d.Version != "" {
		ver = "v" + strings.TrimPrefix(d.Version, "v")
	}
	prof := d.Profile
	if prof == "" {
		prof = "default"
	}
	if !d.Tall || inner < logo.Width+bannerGap+10 {
		return []string{theme.Gradient("creampi", st.T.Primary, st.T.Secondary, false), st.Faint.Render(strings.TrimSpace(prof + "  " + ver))}
	}
	room := inner - logo.Width - bannerGap
	band := st.Faint.Render(strings.Repeat("╱", inner))
	lower := band
	if d.Phase > 0 { // a turn runs: a bright spot travels along the lower band
		lower = theme.Travel("╱", inner, d.Phase-1, st.T.Primary, st.T.FgFaint)
	}
	rows := logo.Beside(d.Look, [3]string{
		st.Base.Bold(true).Render("creampi"),
		st.Primary.Bold(true).Render(ansi.Truncate(prof, room, "…")),
		st.Faint.Render(ansi.Truncate(ver, room, "…")),
	}, bannerGap)
	out := []string{band, ""}
	out = append(out, rows...)
	return append(out, "", lower)
}

// Rule is a section title with a line running to the edge, and the command that opens the section's
// full view at its end: "Changes ───────── /diff".
func Rule(title, cmd string, width int, st *theme.Styles) string {
	head := st.Base.Bold(true).Render(title) + " "
	plain := title + " "
	if ic := st.Glyphs.Section(title); ic != "" {
		head, plain = st.Primary.Render(ic)+" "+head, ic+" "+plain
	}
	tail, tailW := "", 0
	if cmd != "" && ansi.StringWidth(plain)+ansi.StringWidth(cmd)+3 <= width {
		tail, tailW = " "+st.Muted.Render(cmd), ansi.StringWidth(cmd)+1
	}
	fill := max(width-ansi.StringWidth(plain)-tailW, 0)
	return head + theme.RuleFill(fill, st) + tail
}

// totalsLines is a section's totals: "34 changed · 2 new · 3 deleted", each part in its colour, packed into at
// most two lines when it does not fit. The cursor's row starts with the marker and is drawn in the primary colour,
// so the selection stays readable; a second line is indented to line up with the first.
func totalsLines(e Entry, prefix string, base lipgloss.Style, inner int, st *theme.Styles) []string {
	room := max(inner-2, 4)
	var lines [][]Badge
	var cur []Badge
	curW := 0
	for _, b := range e.Totals {
		w := ansi.StringWidth(b.Text)
		need := w
		if len(cur) > 0 {
			need += 3
		}
		if len(cur) > 0 && curW+need > room {
			lines = append(lines, cur)
			cur, curW, need = nil, 0, w
		}
		cur = append(cur, b)
		curW += need
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	if len(lines) > 2 { // a third line is cut: the full view has the rest
		lines = lines[:2]
	}
	var out []string
	for i, ln := range lines {
		var parts []string
		for _, b := range ln {
			if prefix != "" {
				parts = append(parts, base.Render(b.Text))
			} else {
				parts = append(parts, b.Kind.Style(st).Render(b.Text))
			}
		}
		sep := st.Faint.Render(" · ")
		if prefix != "" {
			sep = base.Render(" · ")
		}
		lead := strings.Repeat(" ", ansi.StringWidth(prefix))
		if i == 0 {
			lead = base.Render(prefix)
		}
		out = append(out, ansi.Truncate(lead+strings.Join(parts, sep), inner, "…"))
	}
	return out
}

// coloured draws a file or diagnostic row: the lead mark and the label on the left, the counts on the
// right with the label cut first when the row is too narrow. The cursor's row is drawn in the primary
// colour all through, so the selection stays readable.
func coloured(e Entry, prefix string, base lipgloss.Style, inner int, st *theme.Styles) string {
	selected := prefix != ""
	right, rightW := "", 0
	add := func(text string, k Kind) {
		if right != "" {
			right += " "
			rightW++
		}
		right += k.Style(st).Render(text)
		rightW += ansi.StringWidth(text)
	}
	for _, b := range e.Badges {
		add(b.Text, b.Kind)
	}
	if e.Add != "" {
		add(e.Add, KindAdded)
	}
	if e.Del != "" {
		add(e.Del, KindDeleted)
	}
	lead, leadW := "", 0
	if e.Lead != "" {
		lead, leadW = e.Kind.Style(st).Bold(true).Render(e.Lead)+" ", ansi.StringWidth(e.Lead)+1
	}
	gap := 0
	if rightW > 0 {
		gap = 2
	}
	room := max(inner-ansi.StringWidth(prefix)-leadW-rightW-gap, 4)
	label := ansi.Truncate(e.Label, room, "…")
	if e.Kind == KindDeleted && !selected {
		label = st.Muted.Render(label) // a deleted file is dimmed
	} else {
		label = base.Render(label)
	}
	pad := max(inner-ansi.StringWidth(prefix)-leadW-ansi.StringWidth(ansi.Strip(label))-rightW, 1)
	if rightW == 0 {
		pad = 0
	}
	line := prefix + lead + label + strings.Repeat(" ", pad) + right
	if selected {
		line = st.Primary.Render(prefix) + lead + label + strings.Repeat(" ", pad) + right
	}
	return line
}

// Render draws the sidebar into width×height.
func Render(d Data, width, height int, st *theme.Styles) string {
	if width < 1 || height < 1 {
		return ""
	}
	lines, _ := build(d, width, st)
	if d.Scroll < 0 {
		d.Scroll = 0
	}
	if d.Scroll > len(lines) {
		d.Scroll = len(lines)
	}
	lines = lines[d.Scroll:]
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}
