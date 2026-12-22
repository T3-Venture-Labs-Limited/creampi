package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
)

// side is the part of a side Pi the dialog uses.
type side interface {
	Ask(ctx context.Context, question string) (<-chan btw.Update, error)
	Close()
}

// btwTurn is one question and its answer.
type btwTurn struct {
	question string
	answer   string
	stream   render.Stream
	done     bool
	err      string
}

// btwState is the open /btw dialog.
type btwState struct {
	side     side
	starting bool
	startErr string
	pending  string // asked before the side Pi was ready
	turns    []*btwTurn
	input    string
	focusAns bool // the answer has the keys (copy, insert, scroll), not the question box
	scroll   int  // lines scrolled up from the bottom
	cancel   context.CancelFunc
	model    string
	gen      int    // tells a late message from an old dialog
	note     string // why the answers come from a separate Pi, when they do
}

type btwStartedMsg struct {
	gen  int
	side side
	err  error
	note string
}

type btwUpdateMsg struct {
	gen  int
	turn *btwTurn
	u    btw.Update
	ch   <-chan btw.Update
	more bool
}

// SetBtwStarter replaces how the side Pi is started (tests).
func (m *Model) SetBtwStarter(f func(btw.Options) (side, error)) { m.btwStart = f }

func (m *Model) startSide(o btw.Options) (side, error) {
	if m.btwStart != nil {
		return m.btwStart(o)
	}
	s, err := btw.Start(o)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// openBtw opens the dialog (or focuses it) and asks question if there is one.
// It works while the main agent runs: it only reads the conversation.
func (m *Model) openBtw(question string) tea.Cmd {
	question = strings.TrimSpace(question)
	if m.btw != nil {
		if question != "" {
			return m.btwAsk(question)
		}
		return nil
	}
	m.btwGen++
	st := &btwState{starting: true, model: m.model, gen: m.btwGen}
	m.btw = st
	if question != "" {
		st.pending = question
	}
	be, gen := m.be, st.gen
	opt := btw.Options{
		PiPath: m.piPath, Cwd: m.cwd, Model: m.model,
		Env: pi.ChildEnv(m.childEnv()), StateDir: filepath.Join(m.stateDirPath(), "btw"), Private: m.stateDirPath(),
	}
	return func() tea.Msg {
		if be != nil {
			if r, err := be.Call(context.Background(), map[string]any{"type": "get_messages"}); err == nil {
				var d struct {
					Messages []json.RawMessage `json:"messages"`
				}
				_ = json.Unmarshal(r.Data, &d)
				opt.Messages = d.Messages
			}
		}
		if be != nil && be.CanComplete() { // the running Pi answers: its providers and sign-ins
			return btwStartedMsg{gen: gen, side: &bridgeSide{be: be, model: opt.Model, system: btw.SystemText(btw.Recent(opt.Messages))}}
		}
		s, err := m.startSide(opt)
		return btwStartedMsg{gen: gen, side: s, err: err, note: btwNoExtensions}
	}
}

// SetPiEnv sets the environment side Pis start with (default: creampi's own).
func (m *Model) SetPiEnv(env []string) { m.piEnv = env }

func (m *Model) childEnv() []string {
	if m.piEnv != nil {
		return m.piEnv
	}
	return os.Environ()
}

func (m *Model) stateDirPath() string {
	if m.stateDir != "" {
		return m.stateDir
	}
	return os.TempDir()
}

func (m *Model) btwStarted(msg btwStartedMsg) tea.Cmd {
	st := m.btw
	if st == nil || st.gen != msg.gen { // the dialog was closed while the side Pi started
		if msg.side != nil {
			go msg.side.Close()
		}
		return nil
	}
	st.starting = false
	st.note = msg.note
	if msg.err != nil {
		st.startErr = msg.err.Error()
		return nil
	}
	st.side = msg.side
	if q := st.pending; q != "" {
		st.pending = ""
		return m.btwAsk(q)
	}
	return nil
}

// btwAsk sends a question to the side Pi and streams the answer into a new turn.
func (m *Model) btwAsk(question string) tea.Cmd {
	st := m.btw
	if st == nil {
		return nil
	}
	if st.side == nil {
		if st.startErr != "" {
			return m.showToast("btw: " + st.startErr)
		}
		st.pending = question // still starting
		return nil
	}
	if n := len(st.turns); n > 0 && !st.turns[n-1].done && st.turns[n-1].err == "" {
		return m.showToast("btw: wait for the answer to finish")
	}
	t := &btwTurn{question: question}
	st.turns = append(st.turns, t)
	st.input, st.scroll, st.focusAns = "", 0, false
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	ch, err := st.side.Ask(ctx, question)
	if err != nil {
		t.err, t.done = err.Error(), true
		return nil
	}
	return waitBtw(st.gen, t, ch)
}

func waitBtw(gen int, t *btwTurn, ch <-chan btw.Update) tea.Cmd {
	return func() tea.Msg {
		u, ok := <-ch
		return btwUpdateMsg{gen: gen, turn: t, u: u, ch: ch, more: ok}
	}
}

func (m *Model) btwUpdate(msg btwUpdateMsg) tea.Cmd {
	st := m.btw
	if st == nil || st.gen != msg.gen {
		return nil
	}
	t := msg.turn
	if msg.more {
		t.answer = msg.u.Text
		if msg.u.Err != nil {
			t.err, t.done = msg.u.Err.Error(), true
			return nil
		}
		if msg.u.Done {
			t.done = true
			return nil
		}
		return waitBtw(st.gen, t, msg.ch)
	}
	if !t.done {
		t.done = true // the channel closed without an end: take what there is
	}
	return nil
}

// closeBtw ends the dialog and its side Pi.
func (m *Model) closeBtw() {
	st := m.btw
	if st == nil {
		return
	}
	m.btw = nil
	if st.cancel != nil {
		st.cancel()
	}
	if st.side != nil {
		go st.side.Close() // waits for the process: not on the UI goroutine
	}
}

// btwLatest is the newest finished or running answer.
func (st *btwState) latest() string {
	for i := len(st.turns) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(st.turns[i].answer); t != "" {
			return t
		}
	}
	return ""
}

// btwKey handles a key while the dialog is open.
func (m *Model) btwKey(msg tea.KeyPressMsg) tea.Cmd {
	st := m.btw
	k := msg.String()
	switch k {
	case "esc":
		m.closeBtw()
		return nil
	case "tab":
		if len(st.turns) > 0 {
			st.focusAns = !st.focusAns
		}
		return nil
	case "pgup", "pgdown", "up", "down":
		if k == "up" || k == "pgup" {
			st.scroll += map[string]int{"up": 1, "pgup": 8}[k]
		} else {
			st.scroll = max(st.scroll-map[string]int{"down": 1, "pgdown": 8}[k], 0)
		}
		return nil
	}
	if st.focusAns {
		switch k {
		case "j":
			st.scroll = max(st.scroll-1, 0)
		case "k":
			st.scroll++
		case "g":
			st.scroll = 1 << 20
		case "G":
			st.scroll = 0
		case "y":
			return m.btwCopy()
		case "i":
			return m.btwInsert()
		}
		return nil
	}
	switch k {
	case "enter":
		if q := strings.TrimSpace(st.input); q != "" {
			return m.btwAsk(q)
		}
	case "backspace":
		if r := []rune(st.input); len(r) > 0 {
			st.input = string(r[:len(r)-1])
		}
	case "ctrl+u":
		st.input = ""
	case "ctrl+y":
		return m.btwCopy()
	case "space":
		st.input += " "
	default:
		if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			st.input += msg.Text
		}
	}
	return nil
}

func (m *Model) btwPaste(text string) {
	if m.btw != nil && !m.btw.focusAns {
		m.btw.input += strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", " ")
	}
}

func (m *Model) btwCopy() tea.Cmd {
	text := m.btw.latest()
	if text == "" {
		return m.showToast("btw: no answer to copy yet")
	}
	c := m.copier
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text} }
}

// btwInsert puts the answer into the editor and closes the dialog.
func (m *Model) btwInsert() tea.Cmd {
	text := m.btw.latest()
	if text == "" {
		return m.showToast("btw: no answer to insert yet")
	}
	cur := m.ed.Value()
	if cur != "" && !strings.HasSuffix(cur, "\n") {
		cur += "\n"
	}
	m.ed.SetValue(cur + text)
	m.closeBtw()
	m.setFocus(0)
	return nil
}

// ---- drawing ----------------------------------------------------------------

func (m *Model) btwLayer() *lipgloss.Layer {
	st := m.btw
	if st == nil {
		return nil
	}
	w := min(max(m.w-6, 40), 110)
	h := min(max(m.h-4, 10), 40)
	box := m.btwBox(w, h)
	bw, bh := lipgloss.Size(box)
	return lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-bh)/2, 0)).Z(28)
}

func (m *Model) btwBox(w, h int) string {
	st, s := m.btw, &m.styles
	inner := w - 4
	title := s.Primary.Bold(true).Render("btw") + s.Muted.Render(" · side question")
	if st.model != "" {
		title += s.Faint.Render(" · " + st.model)
	}
	title += s.Faint.Render(" · read-only")
	var body []string
	if st.note != "" {
		body = append(body, s.Muted.Render(st.note), "")
	}
	for _, t := range st.turns {
		body = append(body, s.Accent.Render("▌ ")+s.Base.Bold(true).Render(ansi.Truncate(t.question, inner-2, "…")))
		switch {
		case t.err != "":
			body = append(body, s.Err.Render("  "+t.err))
		case t.answer == "":
			body = append(body, s.Muted.Render("  thinking…"))
		default:
			var lines []string
			if t.done {
				lines = m.md.Lines(t.answer, inner)
			} else {
				lines = t.stream.Lines(m.md, t.answer, inner)
			}
			body = append(body, lines...)
		}
		body = append(body, "")
	}
	switch {
	case st.startErr != "":
		body = append(body, s.Err.Render("could not start the side Pi: "+st.startErr))
	case st.starting && len(st.turns) == 0 && st.pending == "":
		body = append(body, s.Muted.Render("starting the side Pi…"))
	case st.starting || (st.side == nil && st.pending != ""):
		body = append(body, s.Accent.Render("▌ ")+s.Base.Bold(true).Render(ansi.Truncate(st.pending, inner-2, "…")), s.Muted.Render("  starting the side Pi…"))
	case len(st.turns) == 0:
		body = append(body, s.Muted.Render("Ask anything about this work. The answer can read files but not change anything."))
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	// as tall as the content needs, up to the dialog's maximum
	rows := min(max(len(body), 4), max(h-6, 3))
	// scroll up from the bottom
	maxScroll := max(len(body)-rows, 0)
	st.scroll = min(st.scroll, maxScroll)
	end := len(body) - st.scroll
	start := max(end-rows, 0)
	view := body[start:end]
	for len(view) < rows {
		view = append(view, "")
	}
	for i := range view {
		view[i] = ansi.Truncate(view[i], inner, "")
	}
	mark := "ask ▸ "
	if st.focusAns {
		mark = s.Faint.Render("ask ▸ ")
	} else {
		mark = s.Primary.Render(mark)
	}
	cursor := ""
	if !st.focusAns {
		cursor = "▌"
	}
	in := mark + s.Base.Render(ansi.TruncateLeft(st.input, max(len([]rune(st.input))-(inner-8), 0), "…")) + cursor
	help := "enter ask · tab answer · ctrl+y copy · esc close"
	if st.focusAns {
		help = "y copy · i insert into the editor · j/k scroll · tab ask again · esc close"
	}
	lines := []string{ansi.Truncate(title, inner, "…"), ""}
	lines = append(lines, view...)
	lines = append(lines, s.Faint.Render(strings.Repeat("─", min(inner, 40))), in, s.Faint.Render(help))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.styles.T.BorderFocus).
		Padding(0, 1).Width(w).Render(strings.Join(lines, "\n"))
}
