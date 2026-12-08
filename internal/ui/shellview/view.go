// Package shellview is the attach view: a shell session's live screen drawn
// inside creampi, with the user's keys going to the program (design X3).
package shellview

import (
	"fmt"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// DetachKey leaves the view. It is the only key that does not go to the program.
const DetachKey = "ctrl+]"

// FrameInterval is the shortest time between two redraws of a busy screen.
const FrameInterval = 33 * time.Millisecond

// Action is what the app should do after a key.
type Action int

const (
	None   Action = iota
	Detach        // leave the view; the session keeps running
)

// View shows one session.
type View struct {
	Sess *shell.Session
	W, H int // the whole panel, title and help line included

	out  chan []byte
	once sync.Once
}

// New opens a view of s in a panel of w×h cells and sizes the session to fit.
func New(s *shell.Session, w, h int) *View {
	v := &View{Sess: s, out: make(chan []byte, 1024)}
	go v.writer()
	v.Resize(w, h)
	return v
}

// writer sends keystrokes to the program in order, off the UI goroutine: a
// program that does not read its input must not freeze creampi.
func (v *View) writer() {
	for b := range v.out {
		_ = v.Sess.WriteRaw(b)
	}
}

// Close stops the writer.
func (v *View) Close() { v.once.Do(func() { close(v.out) }) }

// ScreenSize is the size of the program's screen inside a panel of w×h.
func ScreenSize(w, h int) (cols, rows int) { return max(w, 2), max(h-2, 2) }

// Resize makes the panel and the session's terminal fit a w×h area.
func (v *View) Resize(w, h int) {
	v.W, v.H = w, h
	cols, rows := ScreenSize(w, h)
	if v.Sess.State() != shell.Exited {
		_ = v.Sess.Resize(cols, rows)
	}
}

func (v *View) send(b []byte) {
	if len(b) == 0 {
		return
	}
	select {
	case v.out <- b:
	default: // the program is not reading: drop rather than freeze the interface
	}
}

// Key handles one key press. Everything but the detach key goes to the program
// (Esc included) unless the program has already exited, when Esc, Enter and q
// also close the view.
func (v *View) Key(msg tea.KeyPressMsg) Action {
	k := msg.String()
	if k == DetachKey {
		return Detach
	}
	if v.Sess.State() == shell.Exited {
		switch k {
		case "esc", "enter", "q":
			return Detach
		}
		return None
	}
	if b := KeyBytes(msg, v.Sess); len(b) > 0 {
		v.send(b)
	}
	return None
}

// Paste sends pasted text, wrapped as a bracketed paste when the program asked for that.
func (v *View) Paste(text string) {
	if v.Sess.State() == shell.Exited {
		return
	}
	if b, err := v.Sess.Encode(shell.Input{Paste: text}); err == nil {
		v.send(b)
	}
}

// KeyBytes is what a terminal sends for a key press: the text of a printable key
// (alt adds an escape in front), else the encoding of its name.
func KeyBytes(msg tea.KeyPressMsg, s *shell.Session) []byte {
	key := tea.Key(msg)
	hasCtrl := key.Mod&tea.ModCtrl != 0
	hasAlt := key.Mod&tea.ModAlt != 0
	if key.Text != "" && !hasCtrl {
		b := []byte(key.Text)
		if hasAlt {
			b = append([]byte{0x1b}, b...)
		}
		return b
	}
	b, err := shell.EncodeKey(msg.String(), s.Mode(ansi.ModeCursorKeys))
	if err != nil {
		return nil // a key with no terminal encoding is ignored
	}
	return b
}

// ---- drawing ---------------------------------------------------------------

// Render draws the panel: a title line, the program's screen with its cursor,
// and a help line.
func (v *View) Render(st *theme.Styles) string {
	w, h := v.W, v.H
	if w < 2 || h < 3 {
		return ""
	}
	info := v.Sess.Info()
	cols, rows := ScreenSize(w, h)

	// the command is the longest part and the least useful when it is long: cap it so the reason fits
	title := st.Primary.Bold(true).Render(info.Name) + st.Muted.Render(" · "+ansi.Truncate(info.Command, 28, "…"))
	if info.Reason != "" {
		title += st.Subtle.Render(" · " + info.Reason)
	}
	chip := stateChip(st, info)
	// the state is the part that must stay visible: cut the name and command instead
	lines := []string{ansi.Truncate(title, max(w-ansi.StringWidth(chip)-1, 1), "…") + " " + chip}

	sb := uv.NewScreenBuffer(cols, rows)
	v.Sess.Emulator().Draw(sb, uv.Rect(0, 0, cols, rows))
	if info.State != shell.Exited && !v.Sess.Emulator().CursorHidden() {
		p := v.Sess.Emulator().CursorPosition()
		if c := sb.CellAt(p.X, p.Y); c != nil {
			cell := *c
			if cell.Content == "" {
				cell.Content, cell.Width = " ", 1
			}
			cell.Style.Attrs |= uv.AttrReverse
			sb.SetCell(p.X, p.Y, &cell)
		}
	}
	screen := strings.Split(strings.TrimRight(sb.Render(), "\n"), "\n")
	for len(screen) < rows {
		screen = append(screen, "")
	}
	for _, ln := range screen[:rows] {
		lines = append(lines, ansi.Truncate(strings.TrimRight(ln, "\r"), w, ""))
	}

	help := st.HelpKey.Render(DetachKey) + st.HelpDesc.Render(" detach (the session keeps running)") +
		st.HelpSep.Render(" · ") + st.HelpDesc.Render("every other key goes to the program")
	if info.State == shell.Exited {
		help = st.HelpKey.Render("esc") + st.HelpDesc.Render(" close") + st.HelpSep.Render(" · ") + st.HelpDesc.Render("the program has exited")
	}
	lines = append(lines, ansi.Truncate(help, w, "…"))
	return strings.Join(lines, "\n")
}

func stateChip(st *theme.Styles, i shell.Info) string {
	switch i.State {
	case shell.Exited:
		if i.ExitCode == 0 {
			return st.Muted.Render("● exited")
		}
		return st.Err.Render(fmt.Sprintf("● exited (%d)", i.ExitCode))
	case shell.Quiet:
		return st.Warn.Render("● quiet")
	}
	return st.OK.Render("● running")
}
