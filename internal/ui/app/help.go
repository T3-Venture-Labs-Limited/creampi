package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// The key overlay lists the keys of the place the keyboard is in: ctrl+/ (or F1, or ? in the
// chat and the sidebar) opens it. It replaces the row of hints that used to sit at the bottom,
// which listed the same few keys whatever the place. j and k show only where they move.

// pickerKeys are the keys a panel has besides the shared list keys, by m.picker. The shared
// keys (move, tabs, search, choose, close) come from the key table.
var pickerKeys = map[string][]keys.Row{
	"sessions": {
		{Key: "s", Desc: "sort: recent, relevance, tree"}, {Key: "n", Desc: "named sessions only"},
		{Key: "r", Desc: "rename"}, {Key: "d", Desc: "delete (asks first)"},
	},
	"worktrees": {{Key: "n", Desc: "new worktree"}, {Key: "d", Desc: "remove (asks first)"}},
	"settings": {
		{Key: "s", Desc: "switch the scope: user / project"}, {Key: "a", Desc: "apply pending changes"},
		{Key: "] [", Desc: "scroll the side pane"},
	},
	"fleet": {
		{Key: "s", Desc: "steer"}, {Key: "x", Desc: "stop"}, {Key: "i", Desc: "interrupt"},
		{Key: "r", Desc: "refresh"}, {Key: "a", Desc: "the agents window"},
	},
	"openspec": {
		{Key: "a", Desc: "apply the change"}, {Key: "e", Desc: "explore"}, {Key: "c", Desc: "archive"},
		{Key: "p", Desc: "propose a new change"}, {Key: "v", Desc: "verify"},
	},
	"lensreport": {{Key: "y", Desc: "copy the report"}},
	"tree":       {{Key: "f", Desc: "fork from the highlighted message"}},
	"pkglog":     {{Key: "x", Desc: "stop the running command"}},
}

// overlayTitle is the mode name the overlay is titled with.
func (m *Model) overlayTitle() string { return m.mode().Name }

// overlayRows are the rows of this place, then the shared rows of a panel when one is open.
func (m *Model) overlayRows() []keys.Row {
	st := keys.State{KeyboardEnh: m.kbdEnh, Outside: m.outside != nil}
	switch {
	case m.dialogs.Len() > 0:
		rows := keys.ForPlace(keys.Dialog, st)
		if m.palette {
			rows = append(rows, keys.Row{Key: "tab", Desc: "commands, skills, prompts"})
		}
		return append(rows, pickerKeys[m.picker]...)
	case m.focus == keys.Chat && m.visual != visualNone:
		return keys.VisualRows()
	case m.focus == keys.Chat:
		return keys.ForPlace(keys.Chat, st)
	case m.focus == keys.Sidebar:
		return keys.ForPlace(keys.Sidebar, st)
	}
	return keys.ForPlace(keys.Editor, st)
}

// keyOverlay draws the overlay for the current place, sized to the screen.
func (m *Model) keyOverlay(screenW, screenH int) string {
	st := &m.styles
	inner := max(min(screenW-6, 64), 24)
	keyW := 0
	place := m.overlayRows()
	everywhere := keys.Everywhere()
	for _, r := range append(append([]keys.Row{}, place...), everywhere...) {
		keyW = max(keyW, ansi.StringWidth(r.Key))
	}
	keyW = min(keyW, 16)
	row := func(r keys.Row) string {
		k := ansi.Truncate(r.Key, keyW, "…")
		line := st.HelpKey.Render(k) + strings.Repeat(" ", keyW-ansi.StringWidth(k)) + "  " + st.HelpDesc.Render(r.Desc)
		return ansi.Truncate(line, inner, "…")
	}
	// the box (two border lines) must fit the screen with a row to spare: the shared keys go
	// first when it does not, then the place's own keys are cut with a "…" line
	room := max(screenH-4, 3)
	head := []string{st.Primary.Bold(true).Render(m.overlayTitle()) + st.Faint.Render("  esc close"), ""}
	var body []string
	for _, r := range place {
		body = append(body, row(r))
	}
	var tail []string
	if len(everywhere) > 0 {
		tail = append(tail, "", st.Muted.Render("everywhere"))
		for _, r := range everywhere {
			tail = append(tail, row(r))
		}
	}
	if len(head)+len(body)+len(tail) > room {
		tail = nil
	}
	if over := len(head) + len(body) - room; over > 0 {
		body = append(body[:len(body)-over-1:len(body)-over-1], st.Faint.Render("… more: Settings → Shortcuts"))
	}
	lines := append(append(append([]string{}, head...), body...), tail...)
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(st.T.BorderFocus).
		Padding(0, 1).MaxWidth(screenW - 2).MaxHeight(screenH - 2)
	return box.Render(strings.Join(lines, "\n"))
}

// isOverlayKey says whether a key opens the key overlay from anywhere: ctrl+/ arrives as
// ctrl+/ in the kitty keyboard protocol and with modifyOtherKeys, as ctrl+_ from the legacy
// byte 0x1f, and as ctrl+7 in a few terminals.
func isOverlayKey(k string) bool { return k == "ctrl+/" || k == "ctrl+_" || k == "ctrl+7" || k == "f1" }
