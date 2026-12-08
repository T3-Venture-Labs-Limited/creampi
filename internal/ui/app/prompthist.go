package app

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// Prompt history (ctrl+r in the prompt, /history): everything typed in this session, then in the
// other sessions of this folder, newest first. Typing searches at once, as ctrl+r does in a shell,
// starting from what was already in the prompt; Enter puts the chosen prompt back in the prompt to
// edit or send. Nothing is kept anywhere new: the prompts are read from Pi's own session files.

const (
	promptHistFiles = 40  // how many earlier sessions of this folder are read
	promptHistMax   = 400 // and how many of their prompts are listed
)

// promptHistState is what the open window remembers.
type promptHistState struct {
	others []pi.Prompt // prompts of the folder's other sessions, newest first
	gen    int
	loaded bool
}

type promptHistMsg struct {
	gen    int
	others []pi.Prompt
}

// promptHistRow is one listed prompt.
type promptHistRow struct {
	text  string
	hint  string
	other bool // typed in another session
}

// promptHistRows are the rows the window shows: this session's prompts newest first, then the other
// sessions', each once, filtered by what was typed (every word must be in the prompt).
func (m *Model) promptHistRows(filter string) []promptHistRow {
	words := strings.Fields(strings.ToLower(filter))
	match := func(text string) bool {
		low := strings.ToLower(text)
		for _, w := range words {
			if !strings.Contains(low, w) {
				return false
			}
		}
		return true
	}
	var rows []promptHistRow
	seen := map[string]bool{}
	mine := m.ed.History()
	for i := len(mine) - 1; i >= 0; i-- {
		text := strings.TrimSpace(mine[i])
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		if match(text) {
			rows = append(rows, promptHistRow{text: text})
		}
	}
	for _, p := range m.ph.others {
		if seen[p.Text] {
			continue
		}
		seen[p.Text] = true
		if match(p.Text) {
			rows = append(rows, promptHistRow{text: p.Text, hint: clockTime(p.At), other: true})
		}
	}
	return rows
}

func (m *Model) promptHistFrame(filter string) dialog.Frame {
	f := dialog.Frame{
		Title: "Prompt history", Large: true, ShowFilter: true, Filter: filter,
		Help: "type to search · enter put it in the prompt · esc close",
	}
	rows := m.promptHistRows(filter)
	section := ""
	for _, r := range rows {
		want := "This session"
		if r.other {
			want = "Other sessions in this folder"
		}
		if want != section {
			section = want
			f.Items = append(f.Items, dialog.Item{Label: want, Header: true})
		}
		f.Items = append(f.Items, dialog.Item{Label: oneLinePrompt(r.text), Hint: r.hint})
	}
	if len(rows) == 0 {
		msg := "nothing typed yet"
		switch {
		case filter != "":
			msg = "nothing matches"
		case !m.ph.loaded:
			msg = "reading earlier sessions…"
		}
		f.Items = append(f.Items, dialog.Item{Label: msg, Header: true})
	}
	return f
}

// oneLinePrompt is a prompt on one row: its lines joined, the spaces between them single.
func oneLinePrompt(s string) string { return strings.Join(strings.Fields(s), " ") }

// openPromptHist opens the window. What is in the prompt is the first search, and the search field is
// already taking keys.
func (m *Model) openPromptHist() tea.Cmd {
	draft := strings.TrimSpace(m.ed.Value())
	if strings.Contains(draft, "\n") || strings.HasPrefix(draft, "/") { // a long draft or a command is not a search
		draft = ""
	}
	m.palette = false
	m.picker = "prompthist"
	m.ph.gen++
	m.ph.others, m.ph.loaded = nil, false
	f := m.promptHistFrame(draft)
	f.Searching = true
	m.OpenDialog(f)
	m.promptHistPreview()

	file, gen := m.openFile(), m.ph.gen
	if file == "" {
		m.ph.loaded = true
		return nil
	}
	dir := filepath.Dir(file)
	return func() tea.Msg {
		return promptHistMsg{gen: gen, others: pi.RecentPrompts(dir, file, promptHistFiles, promptHistMax)}
	}
}

// promptHistLoaded adds the other sessions' prompts to the open window.
func (m *Model) promptHistLoaded(msg promptHistMsg) {
	if msg.gen != m.ph.gen || m.picker != "prompthist" {
		return
	}
	m.ph.others, m.ph.loaded = msg.others, true
	m.refreshPromptHist()
}

// refreshPromptHist rebuilds the rows after the search changed or more prompts arrived.
func (m *Model) refreshPromptHist() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "prompthist" {
		return
	}
	top.Items = m.promptHistFrame(top.Filter).Items
	if top.Cursor >= len(top.Selectable()) {
		top.Cursor = 0
	}
	m.promptHistPreview()
}

// promptHistPreview shows the highlighted prompt whole in the side pane, since its row is one line.
func (m *Model) promptHistPreview() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "prompthist" {
		return
	}
	top.Preview = nil
	if rows := m.promptHistRows(top.Filter); top.Cursor >= 0 && top.Cursor < len(rows) {
		top.Preview = strings.Split(rows[top.Cursor].text, "\n")
	}
}

// promptHistAccept is Enter: the window closes and the chosen prompt is in the prompt, to edit or send.
func (m *Model) promptHistAccept() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	rows := m.promptHistRows(top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return nil
	}
	text := rows[top.Cursor].text
	m.picker = ""
	m.ph.gen++
	m.closeDialog()
	m.setFocus(keys.Editor)
	m.ed.SetValue(text)
	return nil
}
