package app

import (
	"encoding/json"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

const dialogGrace = 300 * time.Millisecond

// extAsk is one extension dialog waiting for exactly one answer.
type extAsk struct {
	id, method, title, placeholder, prefill string
	options                                 []string
	timeout                                 time.Duration
	deadline                                time.Time
}

// dialogTick refreshes a timeout countdown. Stale ids are ignored.
type dialogTick struct{ id string }

func (m *Model) inGrace() bool {
	return m.extCur != nil && !m.graceUntil.IsZero() && m.now().Before(m.graceUntil)
}

func (m *Model) enqueueExt(raw json.RawMessage) tea.Cmd {
	var r struct {
		ID          string   `json:"id"`
		Method      string   `json:"method"`
		Title       string   `json:"title"`
		Message     string   `json:"message"`
		Options     []string `json:"options"`
		Timeout     int      `json:"timeout"`
		Placeholder string   `json:"placeholder"`
		Prefill     string   `json:"prefill"`
	}
	if json.Unmarshal(raw, &r) != nil || r.ID == "" {
		return nil
	}
	ask := extAsk{
		id: r.ID, method: r.Method, title: r.Title, options: r.Options,
		placeholder: r.Placeholder, prefill: r.Prefill,
	}
	if ask.title == "" {
		ask.title = r.Message
	}
	if r.Timeout > 0 {
		ask.timeout = time.Duration(r.Timeout) * time.Millisecond
	}
	m.extQ = append(m.extQ, ask)
	var cmds []tea.Cmd
	if m.extCur == nil {
		cmds = append(cmds, m.showNextExt())
	}
	title := ask.title
	if title == "" {
		title = ask.method
	}
	return tea.Batch(append(cmds, m.desktop("creampi: input needed", title))...)
}

func (m *Model) showNextExt() tea.Cmd {
	if m.extCur != nil || len(m.extQ) == 0 {
		return nil
	}
	ask := m.extQ[0]
	m.extQ = m.extQ[1:]
	m.extCur = &ask
	m.graceUntil = m.now().Add(dialogGrace)
	if ask.timeout > 0 {
		m.extCur.deadline = m.now().Add(ask.timeout)
	}
	m.OpenDialog(frameFor(*m.extCur))
	return m.scheduleDialogTick()
}

func frameFor(a extAsk) dialog.Frame {
	f := dialog.Frame{Title: a.title, Help: "esc cancel"}
	switch a.method {
	case "confirm":
		f.Items = []dialog.Item{{Label: "Yes"}, {Label: "No"}}
		f.Help = "enter confirm · esc cancel"
	case "select":
		for _, o := range a.options {
			f.Items = append(f.Items, dialog.Item{Label: o})
		}
		f.Help = "enter select · esc cancel"
	case "editor":
		f.Input, f.Multiline, f.Text = true, true, a.prefill
		f.Help = "ctrl+j newline · enter send · esc cancel"
	default: // input
		f.Input, f.Text, f.Placeholder = true, a.prefill, a.placeholder
		f.Help = "enter send · esc cancel"
	}
	return f
}

func (m *Model) scheduleDialogTick() tea.Cmd {
	if m.extCur == nil || m.extCur.deadline.IsZero() {
		return nil
	}
	id := m.extCur.id
	return m.after(200*time.Millisecond, func() tea.Msg { return dialogTick{id} })
}

func (m *Model) onDialogTick(id string) tea.Cmd {
	if m.extCur == nil || m.extCur.id != id {
		return nil
	}
	if !m.now().Before(m.extCur.deadline) {
		// Pi has already applied its default. Close without a response.
		m.extCur = nil
		m.closeDialog()
		return m.showNextExt()
	}
	if top := m.dialogs.Top(); top != nil {
		left := m.extCur.deadline.Sub(m.now())
		top.Help = fmt.Sprintf("%ds left · esc cancel", int(left.Round(time.Second).Seconds()))
	}
	return m.scheduleDialogTick()
}

// answerExt sends one response for id. A second call does nothing.
func (m *Model) answerExt(id string, body map[string]any) tea.Cmd {
	if id == "" || m.extAnswered[id] {
		return nil
	}
	m.extAnswered[id] = true
	body["type"] = "extension_ui_response"
	body["id"] = id
	be := m.be
	if be == nil {
		return nil
	}
	return func() tea.Msg {
		_ = be.Write(body)
		return nil
	}
}

func (m *Model) cancelExt() tea.Cmd {
	if m.extCur == nil {
		m.closeDialog()
		return nil
	}
	id := m.extCur.id
	cmd := m.answerExt(id, map[string]any{"cancelled": true})
	m.extCur = nil
	m.closeDialog()
	return tea.Batch(cmd, m.showNextExt())
}

func (m *Model) acceptExt() tea.Cmd {
	if m.extCur == nil {
		return nil
	}
	top := m.dialogs.Top()
	id, method := m.extCur.id, m.extCur.method
	var body map[string]any
	switch method {
	case "confirm":
		label := "Yes"
		if it, ok := top.Selected(); ok {
			label = it.Label
		}
		body = map[string]any{"confirmed": label == "Yes"}
	case "input", "editor":
		body = map[string]any{"value": top.Text}
	default:
		label := ""
		if it, ok := top.Selected(); ok {
			label = it.Label
		}
		body = map[string]any{"value": label}
	}
	cmd := m.answerExt(id, body)
	m.extCur = nil
	m.closeDialog()
	return tea.Batch(cmd, m.showNextExt())
}
