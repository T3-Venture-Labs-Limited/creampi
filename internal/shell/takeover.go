package shell

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/cancelreader"
)

// The detach key is ctrl+]. A terminal reports it in one of three ways.
var detachSeqs = [][]byte{
	{0x1d},                  // legacy
	[]byte("\x1b[93;5u"),    // CSI u (kitty keyboard, tmux extended keys)
	[]byte("\x1b[27;5;93~"), // xterm modifyOtherKeys
}

// partialWait is how long a split escape sequence is held back waiting for its rest.
const partialWait = 40 * time.Millisecond

// findDetach returns the position and length of the first detach key in b, and
// whether b ends with the start of one that may continue in the next read.
func findDetach(b []byte) (at, n int, partial bool) {
	at = -1
	for _, seq := range detachSeqs {
		if i := bytes.Index(b, seq); i >= 0 && (at < 0 || i < at) {
			at, n = i, len(seq)
		}
	}
	if at >= 0 {
		return at, n, false
	}
	// does b end with a proper prefix of one of the escape forms?
	for _, seq := range detachSeqs[1:] {
		for k := len(seq) - 1; k >= 1; k-- {
			if bytes.HasSuffix(b, seq[:k]) {
				return -1, 0, true
			}
		}
	}
	return -1, 0, false
}

// Takeover gives a session the whole terminal. It is a tea.ExecCommand: Bubble
// Tea has released the terminal when Run is called and takes it back afterwards.
type Takeover struct {
	Sess *Session

	in  io.Reader
	out io.Writer

	// Exited is set when the program ended during the takeover (as opposed to a detach).
	Exited bool
}

// NewTakeover prepares a takeover of s.
func NewTakeover(s *Session) *Takeover { return &Takeover{Sess: s} }

// SetStdin, SetStdout and SetStderr implement tea.ExecCommand.
func (t *Takeover) SetStdin(r io.Reader)  { t.in = r }
func (t *Takeover) SetStdout(w io.Writer) { t.out = w }
func (t *Takeover) SetStderr(io.Writer)   {}

// modeSeq are the terminal modes replayed on the real terminal, by the emulator's
// own list of modes that are on.
var replayModes = []ansi.Mode{
	ansi.ModeCursorKeys, ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseHighlight,
	ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent, ansi.ModeFocusEvent, ansi.ModeMouseExtSgr,
	ansi.ModeBracketedPaste,
}

// replay writes what puts a real terminal into the state of the snapshot.
func replay(w io.Writer, snap Snapshot) {
	var b strings.Builder
	if snap.AltScreen {
		b.WriteString("\x1b[?1049h")
	}
	b.WriteString("\x1b[0m\x1b[H\x1b[2J")
	for y, line := range strings.Split(snap.Screen, "\n") {
		fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[0m", y+1, strings.TrimRight(line, "\r"))
	}
	on := map[ansi.Mode]bool{}
	for _, m := range snap.Modes {
		on[m] = true
	}
	for _, m := range replayModes {
		if on[m] {
			fmt.Fprintf(&b, "\x1b[?%dh", m.Mode())
		}
	}
	fmt.Fprintf(&b, "\x1b[%d;%dH", snap.CursorY+1, snap.CursorX+1)
	if snap.CursorHidden {
		b.WriteString("\x1b[?25l")
	} else {
		b.WriteString("\x1b[?25h")
	}
	_, _ = io.WriteString(w, b.String())
}

// resetSeq undoes whatever the program set on the real terminal: it leaves the
// alternate screen, shows the cursor, turns off bracketed paste, mouse and focus
// reporting and application cursor keys, and pops any kitty keyboard flags the
// program pushed.
const resetSeq = "\x1b[?1049l\x1b[?25h\x1b[?2004l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?9l\x1b[?1004l\x1b[?1l\x1b[<9u\x1b[0m\x1b[>4;0m"

// Run shows the session on the real terminal until the user presses ctrl+] or
// the program exits. It returns nil for both.
func (t *Takeover) Run() error {
	if t.in == nil || t.out == nil {
		return fmt.Errorf("takeover has no terminal")
	}
	s := t.Sess
	if s.State() == Exited {
		return fmt.Errorf("the session has exited")
	}
	// raw mode: every key goes to the program as the terminal sends it
	if f, ok := t.in.(term.File); ok && term.IsTerminal(f.Fd()) {
		old, err := term.MakeRaw(f.Fd())
		if err != nil {
			return err
		}
		defer func() { _ = term.Restore(f.Fd(), old) }()
		if w, h, err := term.GetSize(f.Fd()); err == nil && w > 1 && h > 1 {
			if w != s.Info().Cols || h != s.Info().Rows {
				_ = s.Resize(w, h)
			}
		}
	}
	// the real terminal answers the program's queries now, not the emulator
	s.MuteReplies(true)
	defer s.MuteReplies(false)

	sub, snap := s.Attach()
	defer s.Unsubscribe(sub)
	replay(t.out, snap)
	t.nudge(snap)
	defer func() { _, _ = io.WriteString(t.out, resetSeq) }()

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)

	rd, err := cancelreader.NewReader(t.in)
	if err != nil {
		return err
	}
	// Cancel makes the blocked read return, so no keystroke typed after the detach is
	// swallowed by a reader nobody is listening to.
	defer rd.Close()
	type chunk struct {
		b   []byte
		err error
	}
	inCh := make(chan chunk, 8)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := rd.Read(buf)
			if n > 0 {
				inCh <- chunk{b: append([]byte(nil), buf[:n]...)}
			}
			if err != nil {
				close(inCh)
				return
			}
		}
	}()
	defer func() {
		rd.Cancel()
		<-readDone
	}()

	var held []byte
	var heldTimer <-chan time.Time
	forward := func(b []byte) {
		if len(b) > 0 {
			_ = s.WriteRaw(b)
		}
	}
	for {
		select {
		case c, ok := <-inCh:
			if !ok {
				return nil
			}
			data := append(held, c.b...)
			held, heldTimer = nil, nil
			at, n, partial := findDetach(data)
			switch {
			case at >= 0:
				forward(data[:at])
				return nil
			case partial:
				// keep the possibly-incomplete tail back for a moment
				cut := len(data)
				for k := 1; k < 10 && k <= len(data); k++ {
					if _, _, p := findDetach(data[len(data)-k:]); p {
						cut = len(data) - k
					}
				}
				forward(data[:cut])
				held, heldTimer = append([]byte(nil), data[cut:]...), time.After(partialWait)
			default:
				_ = n
				forward(data)
			}
		case <-heldTimer:
			forward(held)
			held, heldTimer = nil, nil
		case b, ok := <-sub.C:
			if !ok {
				if s.State() == Exited || sub.Dropped() == false {
					t.Exited = s.State() == Exited
					if t.Exited {
						return nil
					}
				}
				if sub.Dropped() { // fell behind: show the screen again and carry on
					var snap2 Snapshot
					sub, snap2 = s.Attach()
					replay(t.out, snap2)
					continue
				}
				return nil
			}
			_, _ = t.out.Write(b)
		case <-winch:
			if f, ok := t.in.(term.File); ok {
				if w, h, err := term.GetSize(f.Fd()); err == nil {
					_ = s.Resize(w, h)
				}
			}
		case <-s.Done():
			// drain what is left, then finish
			for {
				select {
				case b, ok := <-sub.C:
					if !ok {
						t.Exited = true
						return nil
					}
					_, _ = t.out.Write(b)
				default:
					t.Exited = true
					return nil
				}
			}
		}
	}
}

// nudge makes a program redraw: a resize that changes the size and goes back
// sends it SIGWINCH even when the terminal has the size it already had.
func (t *Takeover) nudge(snap Snapshot) {
	s := t.Sess
	if snap.Rows > 2 {
		_ = s.Resize(snap.Cols, snap.Rows-1)
		time.Sleep(20 * time.Millisecond)
		_ = s.Resize(snap.Cols, snap.Rows)
	}
}
