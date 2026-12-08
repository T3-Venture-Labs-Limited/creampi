package app

import (
	"context"
	"image"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// The secret field: while the agent's request_secret is open, the prompt box is a masked single-line
// field. It is a separate small widget, not the prompt's editor, so completion, history and the editor's
// undo never see the value, the prompt's own text is untouched meanwhile, and the field owns every key
// (Esc declines instead of aborting the running turn, "/" is a character).

const (
	secretGrace    = 400 * time.Millisecond // keys right after it opens are ignored: a key meant for the prompt must not become the secret
	secretIdle     = time.Second            // a request opens by itself only when nothing was typed for this long
	secretPasteGap = 25 * time.Millisecond  // an Enter this soon after a character is part of a paste, not the user's Enter
	secretPoll     = 500 * time.Millisecond
)

type secretReply struct {
	value string
	ok    bool
	busy  bool // the field was not shown: another secret is being entered
}

// secretReq is one request waiting for the user.
type secretReq struct {
	name, reason string
	ctx          context.Context
	reply        chan secretReply // buffered: answering never blocks
	noticed      bool
	// local is set for a secret the user adds themselves (not asked by the agent): it gets the answer instead of reply.
	local func(value string, ok bool) tea.Cmd
}

// secretAskMsg hands a request from the broker to the model.
type secretAskMsg struct{ req *secretReq }
type secretEndMsg struct{ req *secretReq } // the request ended without an answer (cancelled, connection closed)
type secretPollMsg struct{}

// secretField is the open field.
type secretField struct {
	req      *secretReq
	input    []rune
	opened   time.Time
	lastChar time.Time
}

type secretState struct {
	sq      *secretReq // a request, open or waiting
	sf      *secretField
	lastKey time.Time
	polling bool

	vault *secrets.Vault // the profile's file; nil when secrets are not set up
	sync  *secrets.Syncer
	watch *secretsWatch // an editor pane we opened, being watched for saves

	// seams for tests
	tmuxRun  func(args ...string) (string, error)
	getenv   func(string) string
	lookPath func(string) (string, error)
}

// SecretAsker is how the secrets broker reaches the user: it hands the request to the UI and waits.
type SecretAsker struct{ Send func(tea.Msg) }

// AskSecret implements secrets.Asker.
func (a SecretAsker) AskSecret(ctx context.Context, name, reason string) (string, secrets.Answer) {
	if a.Send == nil {
		return "", secrets.Declined
	}
	req := &secretReq{name: name, reason: reason, ctx: ctx, reply: make(chan secretReply, 1)}
	a.Send(secretAskMsg{req})
	select {
	case r := <-req.reply:
		switch {
		case r.busy:
			return "", secrets.Busy
		case r.ok:
			return r.value, secrets.Saved
		}
		return "", secrets.Declined
	case <-ctx.Done():
		a.Send(secretEndMsg{req})
		return "", secrets.Declined
	}
}

func (m *Model) secretBlocked() bool {
	return m.sh.view != nil || m.btw != nil || m.insp != nil || m.dv != nil || m.pp != nil || m.us != nil || m.lg != nil ||
		m.helpFull || m.dialogs.Len() > 0 || m.quitting
}

// secretAsked takes a request from the broker.
func (m *Model) secretAsked(req *secretReq) tea.Cmd {
	if m.sec.sq != nil { // the broker allows one agent request; this is one the user is entering themselves
		req.reply <- secretReply{busy: true}
		return nil
	}
	m.sec.sq = req
	return m.secretTry()
}

// secretTry opens the field when it is safe to, and otherwise says what is waiting.
func (m *Model) secretTry() tea.Cmd {
	s := &m.sec
	if s.sq == nil || s.sf != nil {
		return nil
	}
	if s.sq.ctx.Err() != nil { // already over
		s.sq = nil
		return nil
	}
	var cmds []tea.Cmd
	if !s.sq.noticed {
		s.sq.noticed = true
		m.AddNotice("warning", "🔒 the agent asks for "+s.sq.name+": "+s.sq.reason+" — press alt+s to enter it")
		cmds = append(cmds, m.showToast("the agent asks for "+s.sq.name+": press alt+s"))
		cmds = append(cmds, m.desktop("creampi: the agent asks for a secret", s.sq.name))
	}
	if !m.secretBlocked() && m.ed.Value() == "" && time.Since(s.lastKey) >= secretIdle {
		m.secretOpen()
		return tea.Batch(cmds...)
	}
	if !s.polling {
		s.polling = true
		cmds = append(cmds, tea.Tick(secretPoll, func(time.Time) tea.Msg { return secretPollMsg{} }))
	}
	return tea.Batch(cmds...)
}

func (m *Model) secretPolled() tea.Cmd {
	m.sec.polling = false
	return m.secretTry()
}

func (m *Model) secretOpen() {
	if m.sec.sq == nil || m.sec.sf != nil {
		return
	}
	m.sec.sf = &secretField{req: m.sec.sq, opened: time.Now()}
}

// secretClose ends the field, wipes what was typed and answers the request.
func (m *Model) secretClose(ok bool) tea.Cmd {
	f := m.sec.sf
	if f == nil {
		return nil
	}
	value := ""
	if ok {
		value = string(f.input)
	}
	for i := range f.input {
		f.input[i] = 0
	}
	m.sec.sf, m.sec.sq = nil, nil
	if f.req.local != nil {
		return f.req.local(value, ok)
	}
	f.req.reply <- secretReply{value: value, ok: ok}
	return nil
}

// secretEnded is the request ending on its own: the field (or the waiting request) goes away.
func (m *Model) secretEnded(req *secretReq) tea.Cmd {
	s := &m.sec
	if s.sq != req {
		return nil
	}
	if s.sf != nil {
		for i := range s.sf.input {
			s.sf.input[i] = 0
		}
	}
	s.sf, s.sq = nil, nil
	return m.showToast("the agent's request for " + req.name + " was cancelled")
}

func (m *Model) secretKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.sec.sf
	now := time.Now()
	if now.Sub(f.opened) < secretGrace {
		return nil
	}
	switch k := msg.String(); k {
	case "esc", "ctrl+c":
		return m.secretClose(false)
	case "enter":
		if now.Sub(f.lastChar) < secretPasteGap { // a paste without bracketed paste: the newline is not the user's Enter
			return nil
		}
		if len(f.input) > 0 {
			return m.secretClose(true)
		}
	case "backspace":
		if n := len(f.input); n > 0 {
			f.input[n-1] = 0
			f.input = f.input[:n-1]
		}
	case "ctrl+u":
		for i := range f.input {
			f.input[i] = 0
		}
		f.input = f.input[:0]
	default:
		if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			for _, r := range msg.Text {
				if !unicode.IsControl(r) {
					f.input = append(f.input, r)
				}
			}
			f.lastChar = now
		}
	}
	return nil
}

// secretPaste takes a pasted value: one trailing newline is dropped, an embedded one refuses the paste.
func (m *Model) secretPaste(content string) tea.Cmd {
	f := m.sec.sf
	if time.Since(f.opened) < secretGrace {
		return nil
	}
	content = strings.TrimSuffix(strings.TrimSuffix(content, "\n"), "\r")
	if strings.ContainsAny(content, "\r\n") {
		return m.showToastKind("a secret is one line: nothing was pasted", "warning")
	}
	for _, r := range content {
		if !unicode.IsControl(r) {
			f.input = append(f.input, r)
		}
	}
	f.lastChar = time.Now()
	return nil
}

// secretRegion draws the field in the prompt's place: a warning-coloured box whose top border says what
// is asked and whose bottom border says what saving does, in words creampi wrote, not the agent.
func (m *Model) secretRegion(r image.Rectangle) string {
	f := m.sec.sf
	w, h := max(r.Dx(), 1), max(r.Dy(), 1)
	st := &m.styles
	warn := lipgloss.NewStyle().Foreground(st.T.Warning)
	title := " 🔒 " + f.req.name + " "
	if f.req.reason != "" {
		title += "· “" + f.req.reason + "” "
	}
	foot := " every command the agent runs will see this value · enter saves · esc declines "
	if w < 6 || h < 3 {
		return lipgloss.NewStyle().Width(w).Height(h).Render(ansi.Truncate(warn.Render("secret "+f.req.name)+" "+strings.Repeat("•", len(f.input)), w, ""))
	}
	inner := w - 2
	fit := func(label string) string {
		label = ansi.Truncate(label, max(inner-2, 0), "…")
		return "─" + label + strings.Repeat("─", max(inner-1-ansi.StringWidth(label), 0))
	}
	top := warn.Render("╭" + fit(title) + "╮")
	bottom := warn.Render("╰" + fit(foot) + "╯")
	dots := strings.Repeat("•", len(f.input))
	line := " " + warn.Render("❯ ") + dots
	if dw := ansi.StringWidth(line); dw > inner-1 { // a long value shows its end
		line = " " + warn.Render("❯ ") + "…" + string([]rune(dots)[max(len([]rune(dots))-(inner-6), 0):])
	}
	rows := []string{top}
	for i := 0; i < h-2; i++ {
		text := ""
		if i == 0 {
			text = line
		}
		pad := max(inner-ansi.StringWidth(text), 0)
		rows = append(rows, warn.Render("│")+text+strings.Repeat(" ", pad)+warn.Render("│"))
	}
	return strings.Join(append(rows, bottom), "\n")
}

// secretCursor is where the terminal's cursor goes while the field is open: after the dots.
func (m *Model) secretCursor(r image.Rectangle) *tea.Cursor {
	f := m.sec.sf
	x := r.Min.X + 1 + 1 + 2 + min(len(f.input), max(r.Dx()-7, 0))
	return m.promptCursor(x, r.Min.Y+1)
}
