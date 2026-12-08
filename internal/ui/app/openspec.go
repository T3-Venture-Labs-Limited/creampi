package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// osState holds the OpenSpec panel's data. All CLI work runs in commands, never
// on the UI goroutine (design W3).
type osState struct {
	client *openspec.Client // nil: the panel is off
	sched  *openspec.Scheduler
	snap   *openspec.Snapshot
	gen    int                         // wake-up generation: older timers are ignored
	dir    string                      // folder the running refresh was started for
	runs   int                         // refreshes started (tests)
	groups map[string][]openspec.Group // tasks.md groups read for the open dialog
	asked  map[string]bool
}

type osTickMsg struct{ gen int }

type osDoneMsg struct {
	snap *openspec.Snapshot
	dir  string
}

// SetOpenSpec turns the OpenSpec panel on, reading state through c.
func (m *Model) SetOpenSpec(c *openspec.Client) {
	m.os.client, m.os.sched = c, openspec.NewScheduler()
	if m.matcher != nil { // the panel replaces the status extension's widget
		m.matcher.Enable("pi-openspec-status")
	}
}

// OpenSpec returns the latest snapshot, or nil before the first refresh and
// when there is no OpenSpec root.
func (m *Model) OpenSpec() *openspec.Snapshot { return m.os.snap }

// osKick asks for a refresh now: session start, folder change, a settled turn.
func (m *Model) osKick() tea.Cmd {
	if m.os.client == nil {
		return nil
	}
	m.os.sched.Kick(m.now())
	return m.osPoll()
}

// osPoll starts a refresh if one is due, else arms one timer for the next.
func (m *Model) osPoll() tea.Cmd {
	if m.os.client == nil {
		return nil
	}
	now := m.now()
	if m.os.sched.Due(now) {
		m.os.sched.Start(now)
		m.os.runs++
		client, dir, prev := m.os.client, m.cwd, m.os.snap
		m.os.dir = dir
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			return osDoneMsg{snap: client.Refresh(ctx, dir, prev), dir: dir}
		}
	}
	next := m.os.sched.Next()
	if next.IsZero() {
		return nil
	}
	m.os.gen++
	gen := m.os.gen
	return tea.Tick(max(next.Sub(now), time.Millisecond), func(time.Time) tea.Msg { return osTickMsg{gen: gen} })
}

func (m *Model) osTick(msg osTickMsg) tea.Cmd {
	if msg.gen != m.os.gen {
		return nil
	}
	return m.osPoll()
}

func (m *Model) osDone(msg osDoneMsg) tea.Cmd {
	m.os.sched.Done()
	if msg.dir != m.cwd { // the folder changed while it ran: that answer is for the old one
		m.os.snap = nil
		return m.osKick()
	}
	if msg.snap.None {
		m.os.snap = nil
		m.os.sched.Stop()
		return nil
	}
	m.os.snap = msg.snap
	return tea.Batch(m.osPoll(), m.refreshOS())
}

// osEvent turns Pi events into refresh triggers.
func (m *Model) osEvent(rec rpc.Record) tea.Cmd {
	if m.os.client == nil {
		return nil
	}
	switch rec.Type {
	case "agent_settled":
		return m.osKick()
	case "tool_execution_end":
		var e struct {
			Name string          `json:"toolName"`
			Args json.RawMessage `json:"args"`
		}
		if json.Unmarshal(rec.Raw, &e) != nil {
			return nil
		}
		if m.os.sched.ToolEnd(m.now(), e.Name, e.Args) {
			return m.osPoll()
		}
	}
	return nil
}

// changeIcon is the status icon of one change: complete, blocked, in progress,
// or "!" when its status call failed.
func changeIcon(c openspec.Change) string {
	switch {
	case c.Err != "":
		return "!"
	case c.Status == "complete" || (c.Total > 0 && c.Done == c.Total):
		return "●"
	case c.Blocked():
		return "⊘"
	}
	return "◐"
}

func artifactIcon(status string) string {
	switch status {
	case "done":
		return "✓"
	case "ready":
		return "○"
	}
	return "×" // blocked
}

func tasksText(c openspec.Change) string {
	if c.Total == 0 {
		return "no tasks"
	}
	return fmt.Sprintf("%d/%d", c.Done, c.Total)
}
