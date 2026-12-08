package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
)

// inspector is the full-window view of one subagent: its transcript, followed live, and a
// message line that sends guidance to the child through pi-subagents.
type inspector struct {
	key     string // fleetRow.key of the child being inspected
	row     fleetRow
	entries []subagents.Entry
	scroll  int  // first transcript line shown (when not following)
	follow  bool // pinned to the end
	details bool // tool calls with their arguments
	text    string
	mode    int    // index into inspModes
	status  string // the last thing that happened: a delivery, an error
	confirm bool   // asking whether to stop the run
	gen     int
	vh      int // transcript rows at the last render, for paging
}

var inspModes = []string{"steer", "follow_up", "auto"}

type inspLoadedMsg struct {
	gen     int
	entries []subagents.Entry
}
type inspTickMsg struct{ gen int }
type inspSentMsg struct {
	gen     int
	what    string // steer, follow_up, auto, stop
	err     error
	receipt string // "delivered" or "queued", when pi-subagents says
}

const inspRefresh = 700 * time.Millisecond

// openInspector opens the selected fleet row's inspector.
func (m *Model) openInspector(r fleetRow) tea.Cmd {
	m.insp = &inspector{key: r.key, row: r, follow: true}
	m.insp.gen++
	return m.inspLoad()
}

func (m *Model) closeInspector() { m.insp = nil }

func (m *Model) inspLoad() tea.Cmd {
	in := m.insp
	if in == nil {
		return nil
	}
	path, gen := in.row.transcript, in.gen
	return func() tea.Msg {
		var es []subagents.Entry
		if path != "" {
			es = subagents.ReadEntries(path)
		}
		return inspLoadedMsg{gen: gen, entries: es}
	}
}

func (m *Model) inspLoaded(msg inspLoadedMsg) tea.Cmd {
	in := m.insp
	if in == nil || msg.gen != in.gen {
		return nil
	}
	if len(msg.entries) > 0 {
		in.entries = msg.entries // a missing or unreadable file keeps what was read before
	}
	// the row's own state moves on while the inspector is open
	for _, r := range m.fleet.rows {
		if r.key == in.key {
			in.row = r
		}
	}
	gen := in.gen
	return m.after(inspRefresh, func() tea.Msg { return inspTickMsg{gen} })
}

func (m *Model) inspTick(msg inspTickMsg) tea.Cmd {
	if m.insp == nil || msg.gen != m.insp.gen {
		return nil
	}
	return m.inspLoad()
}

// canMessage says whether this child can be sent a message, and if not why.
func (m *Model) canMessage(r fleetRow) (bool, string) {
	switch {
	case r.readOnly:
		return false, "read-only: this run belongs to another session"
	case r.state == "done" || r.state == "failed" || r.state == "stopped" || r.state == "gone":
		return false, "this child has finished"
	case m.be == nil || !m.be.CanControlSubagents():
		return false, "controls need pi-subagents (not detected)"
	}
	return true, ""
}

func (m *Model) inspKey(msg tea.KeyPressMsg) tea.Cmd {
	in := m.insp
	k := msg.String()
	if in.confirm {
		switch k {
		case "y", "Y", "enter":
			in.confirm = false
			return m.inspSend("stop", "")
		default:
			in.confirm = false
			in.status = "not stopped"
			return nil
		}
	}
	switch k {
	case "esc":
		m.closeInspector()
		return nil
	case "pgup":
		in.page(-1)
	case "pgdown":
		in.page(1)
	case "up":
		in.scrollBy(-1)
	case "down":
		in.scrollBy(1)
	case "home":
		in.follow, in.scroll = false, 0
	case "end":
		in.follow = true
	case "ctrl+o":
		in.details = !in.details
	case "tab":
		in.mode = (in.mode + 1) % len(inspModes)
	case "ctrl+x":
		if ok, why := m.canMessage(in.row); !ok {
			in.status = why
			return nil
		}
		in.confirm = true
	case "ctrl+e":
		return m.openInspectedSession()
	case "enter":
		return m.inspSubmit()
	case "backspace":
		if r := []rune(in.text); len(r) > 0 {
			in.text = string(r[:len(r)-1])
		}
	case "ctrl+u":
		in.text = ""
	case "space":
		in.text += " "
	default:
		if t := msg.Key().Text; t != "" {
			in.text += t
		}
	}
	return nil
}

func (in *inspector) scrollBy(n int) {
	in.follow = false
	in.scroll = max(in.scroll+n, 0)
}

func (in *inspector) page(dir int) {
	in.scrollBy(dir * max(in.vh-1, 1))
}

func (m *Model) inspSubmit() tea.Cmd {
	in := m.insp
	text := strings.TrimSpace(in.text)
	if text == "" {
		return nil
	}
	if ok, why := m.canMessage(in.row); !ok {
		in.status = why
		return nil
	}
	return m.inspSend(inspModes[in.mode], text)
}

// inspSend sends a message (what is the mode) or the stop to pi-subagents.
func (m *Model) inspSend(what, text string) tea.Cmd {
	in := m.insp
	be, r, gen := m.be, in.row, in.gen
	method := what
	params := map[string]any{"id": r.target}
	if r.index >= 0 {
		params["index"] = r.index
	}
	if what != "stop" {
		method = "steer"
		params["message"] = text
		params["mode"] = what
		in.status = "sending…"
	} else {
		in.status = "stopping…"
	}
	return func() tea.Msg {
		raw, err := be.Subagents(context.Background(), method, params)
		return inspSentMsg{gen: gen, what: what, err: err, receipt: findKey(raw, "deliveryStatus")}
	}
}

func (m *Model) inspSent(msg inspSentMsg) tea.Cmd {
	in := m.insp
	if in == nil || msg.gen != in.gen {
		return nil
	}
	switch {
	case msg.err != nil:
		in.status = msg.what + " failed: " + msg.err.Error()
	case msg.what == "stop":
		in.status = "stopped"
	default:
		in.text = ""
		in.status = "sent (" + msg.what + ")"
		if msg.receipt != "" {
			in.status += ": " + msg.receipt
		}
	}
	return m.inspLoad()
}

// findKey looks for a string value under key anywhere in a JSON reply.
func findKey(raw json.RawMessage, key string) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	var walk func(any) string
	walk = func(x any) string {
		switch t := x.(type) {
		case map[string]any:
			if s, ok := t[key].(string); ok {
				return s
			}
			for _, c := range t {
				if s := walk(c); s != "" {
					return s
				}
			}
		case []any:
			for _, c := range t {
				if s := walk(c); s != "" {
					return s
				}
			}
		}
		return ""
	}
	return walk(v)
}

// ---- drawing ----------------------------------------------------------------

func (m *Model) inspLayer() *lipgloss.Layer {
	in := m.insp
	if in == nil {
		return nil
	}
	st := &m.styles
	w, h := m.w, m.h
	inner := max(w-4, 10)
	r := in.row

	head := st.Primary.Bold(true).Render(r.name) + st.Faint.Render(" · ") + st.Subtle.Render(stateMark(r.state)+" "+r.state)
	if r.model != "" {
		head += st.Faint.Render(" · ") + st.Subtle.Render(r.model)
	}
	if !r.started.IsZero() {
		end := m.now()
		if r.state != "running" && r.state != "queued" && r.state != "attention" && !r.active.IsZero() {
			end = r.active
		}
		head += st.Faint.Render(" · ") + st.Subtle.Render(fmt.Sprintf("%s", chatDur(end.Sub(r.started))))
	}
	if r.tokens > 0 {
		head += st.Faint.Render(" · ") + st.Subtle.Render(fmt.Sprintf("%d tokens", r.tokens))
	}

	lines := m.inspLines(inner)
	// rows: border 2 + header 1 + rule 1 + transcript + rule 1 + message 1 + status/help 1
	vh := max(h-7, 3)
	in.vh = vh
	start := in.scroll
	if in.follow {
		start = max(len(lines)-vh, 0)
	}
	start = min(max(start, 0), max(len(lines)-vh, 0))
	in.scroll = start
	view := lines[min(start, len(lines)):min(start+vh, len(lines))]
	for len(view) < vh {
		view = append(view, "")
	}
	if len(lines) > vh && start > 0 {
		view[0] = ansi.Truncate(view[0], max(inner-10, 4), "") + st.Faint.Render(" ↑ more")
	}
	if len(lines) > vh && start+vh < len(lines) {
		view[vh-1] = ansi.Truncate(view[vh-1], max(inner-10, 4), "") + st.Faint.Render(" ↓ more")
	}

	var msgLine string
	if ok, why := m.canMessage(r); ok {
		msgLine = st.Primary.Render(inspModes[in.mode]+" ❯ ") + st.Base.Render(in.text+"▌")
	} else {
		msgLine = st.Faint.Render(why)
	}
	help := "enter send · tab " + inspModes[in.mode] + " · ctrl+o tool details · ctrl+x stop · ctrl+e open as session · pgup/pgdn scroll · esc back"
	switch {
	case in.confirm:
		help = st.Warn.Render("Stop " + r.name + "?  y / n")
	case in.status != "":
		help = st.Info.Render(in.status) + st.Faint.Render("  ·  esc back")
	default:
		help = st.Faint.Render(help)
	}
	rule := st.Faint.Render(strings.Repeat("─", inner))
	body := strings.Join(append(append([]string{ansi.Truncate(head, inner, "…"), rule}, view...),
		rule, ansi.Truncate(msgLine, inner, "…"), ansi.Truncate(help, inner, "…")), "\n")
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(st.T.BorderFocus).
		Padding(0, 1).Width(w).Height(h).Render(body)
	return lipgloss.NewLayer(box).X(0).Y(0).Z(25)
}

// chatDur formats a duration the way the chat does.
func chatDur(d time.Duration) string {
	d = d.Truncate(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// inspLines turns the transcript into styled, wrapped lines.
func (m *Model) inspLines(width int) []string {
	in := m.insp
	st := &m.styles
	if in.row.transcript == "" {
		return []string{st.Faint.Render("no transcript yet")}
	}
	if len(in.entries) == 0 {
		return []string{st.Faint.Render("reading the transcript…")}
	}
	var out []string
	gap := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	seenTask := false
	for _, e := range in.entries {
		switch e.Kind {
		case "task", "user":
			if e.Kind == "task" && strings.Contains(e.Text, "[prompt redacted]") {
				continue // pi-subagents hides the original prompt here; the real one follows as the first user message
			}
			gap()
			label := "you" // later user messages are guidance sent to the child
			if !seenTask {
				label, seenTask = "task", true
			}
			out = append(out, st.Muted.Render(label))
			for _, ln := range strings.Split(ansi.Wrap(e.Text, max(width-2, 8), ""), "\n") {
				out = append(out, "  "+st.Subtle.Render(ln))
			}
			gap()
		case "assistant":
			gap()
			out = append(out, m.md.Lines(e.Text, max(width, 8))...)
			gap()
		case "tool":
			mark := st.Muted.Render("▸ ") + st.Subtle.Render(e.Tool)
			if e.Err {
				mark = st.Err.Render("✗ ") + st.Subtle.Render(e.Tool)
			}
			if in.details {
				out = append(out, mark)
				for _, ln := range strings.Split(ansi.Wrap(e.Args, max(width-4, 8), ""), "\n") {
					if strings.TrimSpace(ln) != "" {
						out = append(out, "    "+st.Faint.Render(ln))
					}
				}
			} else {
				a := strings.TrimSpace(e.Args)
				if a != "" {
					a = " " + st.Faint.Render(ansi.Truncate(strings.Join(strings.Fields(a), " "), max(width-len(e.Tool)-6, 8), "…"))
				}
				out = append(out, mark+a)
			}
		}
	}
	return out
}

// openInspectedSession opens the inspected child's own session as an ordinary session. A
// finished child's file is resumed. A running child's file is opened as a copy, the way the
// session browser treats a session open elsewhere, so creampi never writes the child's file.
func (m *Model) openInspectedSession() tea.Cmd {
	in := m.insp
	r := in.row
	if r.session == "" {
		in.status = "this child has no session file"
		return nil
	}
	if _, err := os.Stat(r.session); err != nil {
		in.status = "the child's session file is gone"
		return nil
	}
	if m.working {
		in.status = "wait for the current turn to end first"
		return nil
	}
	running := r.state == "running" || r.state == "queued" || r.state == "attention"
	be, send := m.be, m.send
	m.closeInspector()
	m.closeFleet()
	m.picker = ""
	for m.dialogs.Len() > 0 {
		m.closeDialog()
	}
	file := r.session
	return func() tea.Msg {
		if running {
			err := be.RestartFork(context.Background(), file, func() {
				if send != nil {
					send(savingMsg{})
				}
			})
			return sessionActMsg{what: "fork a copy", err: err}
		}
		return sessionActMsg{what: "resume", err: be.Switch(context.Background(), file)}
	}
}
