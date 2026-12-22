package app

import (
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

const (
	historyTail  = 50  // messages shown first (newest)
	historyBatch = 400 // older messages added per background step
)

// histBatchMsg carries one older slice of the transcript.
type histBatchMsg struct {
	gen   int
	items []chat.Item
	next  int // index of the next (older) batch end; 0 = done
}

// roleOf reads just the role of a raw message.
func roleOf(r json.RawMessage) string {
	var m struct {
		Role string `json:"role"`
	}
	_ = json.Unmarshal(r, &m)
	return m.Role
}

// cut moves a split index back so a tool result never lands in a different
// batch from the assistant message that made the call.
func cut(raw []json.RawMessage, i int) int {
	for i > 0 && i < len(raw) && roleOf(raw[i]) == "toolResult" {
		i--
	}
	return max(i, 0)
}

// openHistory rebuilds the transcript from get_messages: the newest messages
// are shown at once and older ones are added in background steps, so a huge
// session is usable immediately (design D5).
func (m *Model) openHistory(raw []json.RawMessage) tea.Cmd {
	cmd := m.openHistoryNow(raw)
	m.rebuilding = false
	m.replayBuffered(raw) // messages that began after the snapshot
	return cmd
}

func (m *Model) openHistoryNow(raw []json.RawMessage) tea.Cmd {
	m.rebuilding = false
	// Same session, nothing new (a restart): keep everything, scroll included.
	if !m.resetList && m.list.Len() > 0 && len(raw) == m.histCount {
		return nil
	}
	m.resetList = false
	m.histCount = len(raw)
	m.histGen++

	start := cut(raw, max(len(raw)-historyTail, 0))
	items := itemsFromHistory(raw[start:], start, m.factory())
	cleared := m.clearThumbs()
	m.keepShellFiles(items)
	m.list.Reset(items)
	m.foldTurns()

	var users []string
	for _, r := range raw {
		var pm piMessage
		if json.Unmarshal(r, &pm) == nil && pm.Role == "user" {
			if t := textOf(pm.Content); strings.TrimSpace(t) != "" {
				users = append(users, t)
			}
		}
	}
	m.ed.SetHistory(users)
	m.files = filesFrom(raw)

	if start == 0 {
		return cleared
	}
	return tea.Batch(cleared, m.olderBatch(raw, m.histGen, start))
}

// olderBatch converts the batch that ends at index end, off the UI goroutine.
func (m *Model) olderBatch(raw []json.RawMessage, gen, end int) tea.Cmd {
	f := m.factory()
	return func() tea.Msg {
		from := cut(raw, max(end-historyBatch, 0))
		return histBatchMsg{gen: gen, items: itemsFromHistory(raw[from:end], from, f), next: from} // next batch ends where this began

	}
}

// history batches need the raw slice; keep it for the chain.
func (m *Model) onBatch(msg histBatchMsg, raw []json.RawMessage) tea.Cmd {
	if msg.gen != m.histGen {
		return nil
	}
	m.keepShellFiles(msg.items)
	m.list.Prepend(msg.items...)
	m.foldTurns()
	if msg.next == 0 {
		return nil
	}
	return m.olderBatch(raw, msg.gen, msg.next)
}

// customID gives a custom message a stable id so the same message arriving
// live and in history shows once.
func customID(m piMessage) string {
	return fmt.Sprintf("c:%s:%d", m.CustomType, m.Timestamp)
}
