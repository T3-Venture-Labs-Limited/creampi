package app

import (
	"context"
	"encoding/json"
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/editor"
)

const maxPills = 3

// noteQueue records Pi's queue. Both lists are the complete current queue.
func (m *Model) noteQueue(raw json.RawMessage) {
	var q struct {
		Steering []string `json:"steering"`
		FollowUp []string `json:"followUp"`
	}
	if json.Unmarshal(raw, &q) != nil {
		return
	}
	m.qSteer, m.qFollow = q.Steering, q.FollowUp
	m.queueRows = min(len(q.Steering)+len(q.FollowUp), maxPills)
}

// queueRegion draws the pills above the editor.
func (m *Model) queueRegion(r image.Rectangle) string {
	var lines []string
	add := func(kind, text string) {
		pill := m.styles.Info.Render("⏵ "+kind) + " " + m.styles.Subtle.Render(oneLine(text))
		lines = append(lines, ansi.Truncate(pill, max(r.Dx(), 1), "…"))
	}
	for _, t := range m.qSteer {
		add("steer", t)
	}
	for _, t := range m.qFollow {
		add("follow-up", t)
	}
	if extra := len(lines) - maxPills; extra > 0 {
		lines = append(lines[:maxPills-1], m.styles.Muted.Render("… "+itoa(extra+1)+" more queued"))
	}
	return strings.Join(lines, "\n")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type abortedMsg struct {
	restored []string
	err      error
}

// abortRun takes back anything still queued, then stops the run. The queued
// text goes back into the editor so nothing the user typed is lost.
func (m *Model) abortRun() tea.Cmd {
	be := m.be
	if be == nil {
		return nil
	}
	return func() tea.Msg {
		var restored []string
		if resp, err := be.Call(context.Background(), map[string]any{"type": "clear_queue"}); err == nil {
			var d struct {
				Steering []string `json:"steering"`
				FollowUp []string `json:"followUp"`
			}
			if json.Unmarshal(resp.Data, &d) == nil {
				restored = append(append(restored, d.Steering...), d.FollowUp...)
			}
		}
		_, err := be.Call(context.Background(), map[string]any{"type": "abort"})
		return abortedMsg{restored: restored, err: err}
	}
}

func (m *Model) onAborted(msg abortedMsg) tea.Cmd {
	m.qSteer, m.qFollow, m.queueRows = nil, nil, 0
	if len(msg.restored) > 0 {
		text := strings.Join(msg.restored, "\n")
		if cur := m.ed.Value(); strings.TrimSpace(cur) != "" {
			text += "\n" + cur
		}
		m.ed.SetValue(text)
	}
	if msg.err != nil {
		return m.showToast("abort: " + msg.err.Error())
	}
	return nil
}

// classify tells the editor which slash commands creampi runs itself and which
// are Pi extension commands (those are sent at once, even mid-run).
func (m *Model) classifyCmd(name string) editor.CommandKind {
	if isLocalCommand(name) {
		return editor.LocalCmd
	}
	for _, c := range m.commands {
		if c.Name == name && c.Source == "extension" {
			return editor.Extension
		}
	}
	return editor.Unknown
}
