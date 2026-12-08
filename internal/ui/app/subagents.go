package app

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
)

// subState is what creampi knows about pi-subagents runs.
type subState struct {
	snap   subagents.Snapshot
	seen   bool // a snapshot has arrived: pi-subagents is running in Pi
	notify bool // the attention count rose: tell the user if they are away

	// the pinned block's own state (subblock.go)
	file     string                    // the session these belong to
	statuses []subagents.Status        // the status files of the runs that can still be going
	readAt   time.Time                 // when they were read
	prev     map[string]subagents.Card // the children that were going at the last look
	linger   []subLinger               // the ones that have just ended
	polling  bool                      // a read of the status files is in flight or due

	lastState map[string]string  // each top-level run's last state, to see one turn failed
	failed    map[string]subFail // runs announced as failed in this process, by run id or session file
	notices   map[string]bool    // completion messages already read
}

// subWidget takes the pi-subagents widget as data. A cleared widget (nil lines)
// or one without a snapshot line means no runs.
func (m *Model) subWidget(lines *[]string) {
	_, before := m.subs.snap.Counts()
	if lines == nil {
		m.subs.snap = subagents.Snapshot{}
		m.subChanged()
		return
	}
	if snap, ok := subagents.ParseWidget(*lines); ok {
		m.subs.snap, m.subs.seen = snap, true
		m.subSnapshotFailures(snap)
		if _, after := snap.Counts(); after > before {
			m.subs.notify = true
		}
		m.subChanged()
	}
}

// subChanged runs after every snapshot: the block notes who left and starts reading status files.
func (m *Model) subChanged() {
	m.subNote()
	if cmd := m.subPoll(); cmd != nil {
		m.later = append(m.later, cmd)
	}
}

// subNotify is the desktop notification for a run that needs attention. It
// fires once per rise of the count, and only when the terminal is not focused
// (the same rule as a finished turn).
func (m *Model) subNotify() tea.Cmd {
	if !m.subs.notify {
		return nil
	}
	m.subs.notify = false
	return m.desktop("creampi: subagent needs attention", "a subagent is waiting for a decision")
}

// subCounts is the number of running runs and of runs needing attention.
func (m *Model) subCounts() (running, attention int) { return m.subs.snap.Counts() }

// subTempRoot is where pi-subagents keeps run state for this Pi.
func (m *Model) subTempRoot() string { return subagents.TempRoot(os.Getenv, os.Getuid()) }

// subMark starts the status line's count of running subagent runs. It is a plain geometric shape:
// the gear it replaced (U+2699) is drawn two cells wide by terminals that take it from an emoji font,
// over the digit after it.
const subMark = "◈"

// subStatusBits are the status-line items for subagent runs: the running count
// and, in a warning colour, the count needing attention. Nothing when both are
// zero, and nothing while the pinned block is on screen, whose title already says both.
func (m *Model) subStatusBits() []string {
	running, attention := m.subCounts()
	if m.subBlockShown() {
		running, attention = 0, 0
	}
	var out []string
	if running > 0 {
		out = append(out, m.styles.Info.Render(fmt.Sprintf(subMark+" %d running", running)))
	}
	if attention > 0 {
		out = append(out, m.styles.Warn.Render(fmt.Sprintf("! %d need attention", attention)))
	}
	return append(out, m.shellStatusBits()...)
}

// noticeLabel names pi-subagents' notice types for the transcript and marks the ones that report a failure. A
// completion carries no status field in pi-subagents 0.73, so its text is read too. Other custom types keep their name.
func noticeLabel(customType string, details json.RawMessage, content string) (string, bool) {
	failed := detailsFailed(details)
	switch customType {
	case "subagent-notify", "subagent-incremental-child-notify":
		return "subagent", failed || subagents.Failed(content)
	case "subagent_supervisor_request":
		return "subagent needs attention", true
	case "subagent_control_notice":
		return "subagent control", failed
	case "subagent_steering_notice":
		return "subagent steering", failed
	}
	return customType, false
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
