package app

import (
	"context"
	"encoding/json"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

type exportedMsg struct {
	path string
	err  error
}

type infoMsg struct {
	rows [][2]string
	err  string
}

type lastReplyMsg struct {
	text string
	err  error
}

// doExport asks Pi for an HTML export and reports its path.
func (m *Model) doExport() tea.Cmd {
	be := m.be
	if be == nil {
		return nil
	}
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "export_html"})
		if err != nil {
			return exportedMsg{err: err}
		}
		var d struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(r.Data, &d)
		return exportedMsg{path: d.Path}
	}
}

func (m *Model) openExported(path string) {
	m.exportPath = path
	m.picker = "export"
	m.OpenDialog(dialog.Frame{
		Title: "Exported",
		Items: []dialog.Item{{Label: path, Hint: "enter copies"}},
		Help:  "enter copy path · esc close",
	})
}

func (m *Model) copyExportPath() tea.Cmd {
	text := m.exportPath
	m.picker = ""
	m.closeDialog()
	c := m.copier
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text} }
}

// copyLast copies the last assistant reply as plain text.
func (m *Model) copyLast() tea.Cmd {
	be := m.be
	if be == nil {
		return m.showToast("nothing to copy")
	}
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_last_assistant_text"})
		if err != nil {
			return lastReplyMsg{err: err}
		}
		var d struct {
			Text *string `json:"text"`
		}
		_ = json.Unmarshal(r.Data, &d)
		if d.Text == nil {
			return lastReplyMsg{}
		}
		return lastReplyMsg{text: *d.Text}
	}
}

func (m *Model) onLastReply(msg lastReplyMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		return m.showToast("copy: " + msg.err.Error())
	case msg.text == "":
		return m.showToast("nothing to copy")
	}
	c := m.copier
	text := msg.text
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text} }
}

// loadInfo gathers the session facts for the info view.
func (m *Model) loadInfo() tea.Cmd {
	be := m.be
	if be == nil {
		return nil
	}
	return func() tea.Msg {
		var rows [][2]string
		add := func(k, v string) { rows = append(rows, [2]string{k, v}) }
		r, err := be.Call(context.Background(), map[string]any{"type": "get_session_stats"})
		if err != nil {
			return infoMsg{err: err.Error()}
		}
		var s struct {
			SessionFile   string  `json:"sessionFile"`
			SessionID     string  `json:"sessionId"`
			UserMessages  int     `json:"userMessages"`
			AssistantMsgs int     `json:"assistantMessages"`
			ToolCalls     int     `json:"toolCalls"`
			TotalMessages int     `json:"totalMessages"`
			Cost          float64 `json:"cost"`
			Tokens        struct {
				Input, Output, CacheRead, CacheWrite, Total int
			} `json:"tokens"`
			Context *struct {
				Tokens  *float64 `json:"tokens"`
				Window  int      `json:"contextWindow"`
				Percent *float64 `json:"percent"`
			} `json:"contextUsage"`
		}
		_ = json.Unmarshal(r.Data, &s)
		add("file", s.SessionFile)
		add("id", s.SessionID)
		add("messages", fmt.Sprintf("%d  (you %d · assistant %d · tool calls %d)", s.TotalMessages, s.UserMessages, s.AssistantMsgs, s.ToolCalls))
		add("tokens", fmt.Sprintf("%d  (in %d · out %d · cache %d)", s.Tokens.Total, s.Tokens.Input, s.Tokens.Output, s.Tokens.CacheRead+s.Tokens.CacheWrite))
		add("cost", fmt.Sprintf("$%.4f", s.Cost))
		switch {
		case s.Context == nil:
			add("context", "unknown")
		case s.Context.Percent == nil:
			add("context", fmt.Sprintf("?%% of %d", s.Context.Window))
		default:
			add("context", fmt.Sprintf("%.0f%% of %d", *s.Context.Percent, s.Context.Window))
		}
		return infoMsg{rows: rows}
	}
}

func (m *Model) openInfo(rows [][2]string) {
	m.picker = "info"
	f := dialog.Frame{Title: "Session info", Help: "esc close"}
	for _, r := range rows {
		f.Items = append(f.Items, dialog.Item{Label: r[0] + "  " + r[1]})
	}
	m.OpenDialog(f)
}
