package app

import (
	"context"
	"encoding/json"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

type forksMsg struct {
	items []forkItem
	err   string
}

type forkItem struct {
	ID, Text string
}

func (m *Model) afterSessionChange(what string, err error, editor string) tea.Cmd {
	if err != nil {
		return m.showToast(what + ": " + err.Error())
	}
	if editor != "" {
		m.ed.SetValue(editor)
	}
	m.resetLens()
	m.rebuilding = true
	m.resetList = true
	m.compactions = 0 // another session: its own count arrives with its facts
	return tea.Batch(m.loadHistory(), m.loadFacts(), m.startWatch())
}

func (m *Model) doNew() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		err := be.NewSession(context.Background())
		return sessionActMsg{what: "new session", err: err}
	}
}

func (m *Model) doClone() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		err := be.Clone(context.Background())
		return sessionActMsg{what: "clone", err: err}
	}
}

func (m *Model) doRename(name string) tea.Cmd {
	be := m.be
	return func() tea.Msg {
		err := be.Rename(context.Background(), name)
		return sessionActMsg{what: "rename", err: err, name: name}
	}
}

func (m *Model) resumeSelected() tea.Cmd {
	s, ok := m.selectedSession()
	if !ok {
		return nil
	}
	if o, _ := m.ownerOf(s); o == ownerCreampi || o == ownerPi {
		return m.askFork(s) // two programs must not write one file: offer a copy
	}
	m.closeSessions()
	m.picker = ""
	m.closeDialog()
	if o, _ := m.ownerOf(s); o == ownerCurrent {
		return nil // already here
	}
	be := m.be
	return func() tea.Msg {
		err := be.Switch(context.Background(), s.File)
		return sessionActMsg{what: "resume", err: err}
	}
}

func (m *Model) loadForks() tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_fork_messages"})
		if err != nil {
			return forksMsg{err: err.Error()}
		}
		var d struct {
			Messages []struct {
				EntryID string `json:"entryId"`
				Text    string `json:"text"`
			} `json:"messages"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return forksMsg{err: "bad fork list"}
		}
		var items []forkItem
		for _, msg := range d.Messages {
			items = append(items, forkItem{ID: msg.EntryID, Text: msg.Text})
		}
		return forksMsg{items: items}
	}
}

func (m *Model) openForks(items []forkItem) {
	m.forks = items
	m.picker = "fork"
	f := dialog.Frame{Title: "Fork from", Help: "enter fork · esc close"}
	for _, it := range items {
		label := it.Text
		if len([]rune(label)) > 60 {
			label = string([]rune(label)[:59]) + "…"
		}
		f.Items = append(f.Items, dialog.Item{Label: label})
	}
	m.OpenDialog(f)
}

func (m *Model) forkSelected() tea.Cmd {
	if m.dialogs.Top() == nil || m.dialogs.Top().Cursor < 0 || m.dialogs.Top().Cursor >= len(m.forks) {
		return nil
	}
	id := m.forks[m.dialogs.Top().Cursor].ID
	m.picker = ""
	m.closeDialog()
	be := m.be
	return func() tea.Msg {
		text, err := be.Fork(context.Background(), id)
		return sessionActMsg{what: "fork", err: err, editor: text}
	}
}

type sessionActMsg struct {
	what, name, editor string
	err                error
}

// askFork asks whether to open a copy of a session someone else has open.
func (m *Model) askFork(s pi.Summary) tea.Cmd {
	o, pid := m.ownerOf(s)
	m.forkTarget = s
	m.picker = "sessfork"
	m.OpenDialog(dialog.Frame{
		Title:   "Open a copy?",
		Items:   []dialog.Item{{Label: "Cancel"}, {Label: "Fork a copy and open it here"}},
		Preview: append([]string{sessionLabel(s), ""}, ownerExplain(o, pid)...),
		Help:    "enter choose · esc back",
	})
	return nil
}

// confirmFork runs the choice made in the fork prompt.
func (m *Model) confirmFork() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 {
		m.backToSessions()
		return nil
	}
	s := m.forkTarget
	m.backToSessions()
	m.closeSessions()
	m.picker = ""
	m.closeDialog()
	be, send := m.be, m.send
	return func() tea.Msg {
		err := be.RestartFork(context.Background(), s.File, func() {
			if send != nil {
				send(savingMsg{})
			}
		})
		return sessionActMsg{what: "fork a copy", err: err}
	}
}
