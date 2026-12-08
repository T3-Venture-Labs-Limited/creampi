package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// The outline (gO in the chat, /outline) lists the conversation's prompts and answers in order, with the notes between them when n
// is pressed. Enter takes the chat cursor to the first line of the chosen one, opening a folded turn first when it is inside one.

// outlineState is what the open outline remembers.
type outlineState struct {
	notes bool // the notes are listed too
}

// outlineRows are the rows the outline shows: the conversation's, filtered by what was typed.
func (m *Model) outlineRows(filter string) []chat.OutlineRow {
	rows := m.list.Outline(m.ol.notes)
	if q := strings.ToLower(strings.TrimSpace(filter)); q != "" {
		kept := rows[:0:0]
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.Text), q) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	return rows
}

// outlineLabel is one row: a mark for the kind, then the first line. Notes are indented under their turn.
func outlineLabel(r chat.OutlineRow) (label, hint string) {
	switch r.Kind {
	case "prompt":
		return "❯ " + r.Text, clockTime(r.At)
	case "note":
		return "    › " + r.Text, ""
	}
	return "◆ " + r.Text, ""
}

// clockTime is the time of day a prompt was sent, with the date when it was not today ("" when it is not known).
func clockTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	at = at.Local()
	if y1, m1, d1 := at.Date(); func() bool { y2, m2, d2 := time.Now().Date(); return y1 == y2 && m1 == m2 && d1 == d2 }() {
		return at.Format("15:04")
	}
	return at.Format("Jan 2 15:04")
}

func (m *Model) outlineFrame(filter string) dialog.Frame {
	f := dialog.Frame{
		Title: "Outline", Large: true, ShowFilter: true, Filter: filter,
		Help: "enter go there · n notes · / filter · esc close",
	}
	rows := m.outlineRows(filter)
	for _, r := range rows {
		label, hint := outlineLabel(r)
		f.Items = append(f.Items, dialog.Item{Label: label, Hint: hint})
	}
	if len(rows) == 0 {
		msg := "nothing in this conversation yet"
		if filter != "" {
			msg = "nothing matches"
		}
		f.Items = append(f.Items, dialog.Item{Label: msg, Header: true})
	}
	return f
}

// openOutline opens the window with the highlight on the entry the chat cursor is in, or the last one before it.
func (m *Model) openOutline() tea.Cmd {
	if len(m.list.Outline(false)) == 0 {
		return m.showToast("nothing in this conversation to list yet")
	}
	m.palette = false
	m.picker = "outline"
	m.ol = outlineState{}
	f := m.outlineFrame("")
	f.Cursor = m.outlineStart(m.outlineRows(""))
	m.OpenDialog(f)
	return nil
}

// outlineStart is the row to highlight: the last one at or before the chat cursor's item (the last row when there is no cursor).
func (m *Model) outlineStart(rows []chat.OutlineRow) int {
	cur, ok := m.list.CursorItem()
	if !ok {
		return max(len(rows)-1, 0)
	}
	at := m.list.IndexOf(cur.ID())
	best := 0
	for i, r := range rows {
		if m.list.IndexOf(r.ID) <= at {
			best = i
		}
	}
	return best
}

// toggleOutlineNotes shows or hides the notes, keeping the highlight on the same entry.
func (m *Model) toggleOutlineNotes() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "outline" {
		return
	}
	var keep string
	if rows := m.outlineRows(top.Filter); top.Cursor >= 0 && top.Cursor < len(rows) {
		keep = rows[top.Cursor].ID
	}
	m.ol.notes = !m.ol.notes
	rows := m.outlineRows(top.Filter)
	top.Items = m.outlineFrame(top.Filter).Items
	top.Cursor = 0
	for i, r := range rows {
		if r.ID == keep {
			top.Cursor = i
		}
	}
}

// refreshOutline rebuilds the rows after the filter changed.
func (m *Model) refreshOutline() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "outline" {
		return
	}
	top.Items = m.outlineFrame(top.Filter).Items
	if top.Cursor >= len(top.Selectable()) {
		top.Cursor = 0
	}
}

// outlineAccept is Enter: the window closes and the chat cursor goes to the entry.
func (m *Model) outlineAccept() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	rows := m.outlineRows(top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return nil
	}
	id := rows[top.Cursor].ID
	m.picker = ""
	m.closeDialog()
	m.endVisual()
	m.setFocus(keys.Chat)
	m.list.Goto(id)
	return nil
}
