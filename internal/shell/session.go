package shell

import (
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

// State is where a session is in its life.
type State string

const (
	Running State = "running" // started and printed recently
	Quiet   State = "quiet"   // no output for the quiet time
	Exited  State = "exited"
)

// Defaults.
const (
	DefaultCols      = 120
	DefaultRows      = 40
	DefaultRingBytes = 1 << 20
	DefaultQuiet     = 8 * time.Second
	killGrace        = 2 * time.Second
	scrollbackLines  = 2000
	subscriberChunks = 256
)

// Info is a snapshot of a session for lists and views.
type Info struct {
	ID, Name, Command, Cwd, Reason string
	State                          State
	ExitCode                       int
	Started, LastOutput            time.Time
	Cols, Rows                     int
	Pid                            int
	LastLine                       string
}

// Sub is a raw-output subscriber (the takeover view). Its channel is bounded:
// a reader that falls behind is dropped and must resync from a screen replay,
// so the PTY reader never waits for anyone.
type Sub struct {
	C       <-chan []byte
	c       chan []byte
	dropped atomic.Bool
}

// Dropped reports whether the subscriber fell behind and was cut off.
func (s *Sub) Dropped() bool { return s.dropped.Load() }

// Session is one program on one pseudo-terminal, owned by the Manager.
type Session struct {
	id, name, command, cwd, reason string
	started                        time.Time
	quietAfter                     time.Duration // guarded by mu

	pty  xpty.Pty
	cmd  *exec.Cmd
	em   *vt.SafeEmulator
	ring *Ring

	wmu sync.Mutex // serialises writes to the PTY
	// feedMu is held while one chunk of output goes to the ring, the emulator and the
	// subscribers, so a snapshot sees all of a chunk or none of it.
	feedMu sync.Mutex

	mu         sync.Mutex
	state      State
	exitCode   int
	lastOutput time.Time
	cols, rows int
	subs       map[*Sub]struct{}
	watchers   map[chan struct{}]struct{}
	cursors    map[string]int   // per caller: rendered lines already returned
	drains     map[string]int64 // per caller: ring offset already returned

	modeMu sync.Mutex
	modes  map[ansi.Mode]bool
	altScr bool
	title  string

	lastLineAt   time.Time // when lastLineText was computed
	lastLineText string

	muteReplies atomic.Bool
	done        chan struct{} // closed when the session has exited
	stopTick    chan struct{}
	mgr         *Manager
	killed      atomic.Bool
}

// ID is the session's readable id.
func (s *Session) ID() string { return s.id }

// Done is closed once the program has exited and its output has been read.
func (s *Session) Done() <-chan struct{} { return s.done }

// Ring exposes the raw output log.
func (s *Session) Ring() *Ring { return s.ring }

// Emulator exposes the screen emulator (for the views).
func (s *Session) Emulator() *vt.SafeEmulator { return s.em }

// MuteReplies stops the emulator's terminal-query replies from reaching the
// program. Takeover sets it, because then the real terminal answers.
func (s *Session) MuteReplies(on bool) { s.muteReplies.Store(on) }

// Info returns a snapshot.
func (s *Session) Info() Info {
	s.mu.Lock()
	i := Info{
		ID: s.id, Name: s.name, Command: s.command, Cwd: s.cwd, Reason: s.reason,
		State: s.state, ExitCode: s.exitCode, Started: s.started, LastOutput: s.lastOutput,
		Cols: s.cols, Rows: s.rows,
	}
	s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		i.Pid = s.cmd.Process.Pid
	}
	i.LastLine = s.lastLine()
	return i
}

// QuietAfter is how long without output counts as quiet.
func (s *Session) QuietAfter() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quietAfter
}

// SetQuietAfter changes the quiet time of a running session.
func (s *Session) SetQuietAfter(d time.Duration) {
	if d <= 0 {
		return
	}
	s.mu.Lock()
	s.quietAfter = d
	s.mu.Unlock()
}

// State is the current state.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Mode reports whether the program has a terminal mode switched on.
func (s *Session) Mode(m ansi.Mode) bool {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	return s.modes[m]
}

// AltScreen reports whether the program is on the alternate screen.
func (s *Session) AltScreen() bool {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	return s.altScr
}

// Title is the title the program last set.
func (s *Session) Title() string {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	return s.title
}

// Modes lists the terminal modes currently on, for replaying them on a real
// terminal during takeover.
func (s *Session) Modes() []ansi.Mode {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	var out []ansi.Mode
	for m, on := range s.modes {
		if on {
			out = append(out, m)
		}
	}
	return out
}

// Subscribe returns a raw-output subscriber.
func (s *Session) Subscribe() *Sub {
	c := make(chan []byte, subscriberChunks)
	sub := &Sub{C: c, c: c}
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[*Sub]struct{}{}
	}
	s.subs[sub] = struct{}{}
	s.mu.Unlock()
	return sub
}

// Unsubscribe stops a subscriber.
func (s *Session) Unsubscribe(sub *Sub) {
	s.mu.Lock()
	if _, ok := s.subs[sub]; ok {
		delete(s.subs, sub)
		close(sub.c)
	}
	s.mu.Unlock()
}

// Watch returns a channel that gets a signal (coalesced, capacity 1) whenever
// the screen may have changed, and the function that stops watching.
func (s *Session) Watch() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	s.mu.Lock()
	if s.watchers == nil {
		s.watchers = map[chan struct{}]struct{}{}
	}
	s.watchers[c] = struct{}{}
	s.mu.Unlock()
	return c, func() {
		s.mu.Lock()
		delete(s.watchers, c)
		s.mu.Unlock()
	}
}

func (s *Session) notify() {
	s.mu.Lock()
	for c := range s.watchers {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

// Resize changes the PTY and the emulator together.
func (s *Session) Resize(cols, rows int) error {
	if cols < 2 || rows < 2 {
		return errors.New("a terminal needs at least 2 columns and 2 rows")
	}
	if s.State() == Exited {
		return errors.New("the session has exited")
	}
	if err := s.pty.Resize(cols, rows); err != nil {
		return err
	}
	s.em.Resize(cols, rows)
	s.mu.Lock()
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	s.notify()
	return nil
}

// write sends bytes to the program.
func (s *Session) write(p []byte) error {
	if s.State() == Exited {
		return errors.New("the session has exited")
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.pty.Write(p)
	return err
}

// readLoop is the only reader of the PTY: each chunk goes to the ring, the
// emulator and the raw subscribers, and none of those can block it for long.
func (s *Session) readLoop(finished chan<- struct{}) {
	defer close(finished)
	buf := make([]byte, 32*1024)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			s.feedMu.Lock()
			s.ring.Write(chunk)
			_, _ = s.em.Write(chunk)
			s.mu.Lock()
			s.lastOutput = time.Now()
			wasQuiet := s.state == Quiet
			if wasQuiet {
				s.state = Running
			}
			for sub := range s.subs {
				select {
				case sub.c <- chunk:
				default: // too slow: cut it off, it resyncs from a screen replay
					sub.dropped.Store(true)
					delete(s.subs, sub)
					close(sub.c)
				}
			}
			s.mu.Unlock()
			s.feedMu.Unlock()
			s.notify()
			if wasQuiet {
				s.mgr.emit(Event{Kind: EventState, ID: s.id})
			}
		}
		if err != nil {
			return
		}
	}
}

// replyPump copies what the emulator wants to say to the program (answers to
// its terminal queries) into the PTY. It always runs, so the emulator never
// blocks the reader; while takeover is active the answers are thrown away,
// because the real terminal answers instead.
func (s *Session) replyPump() {
	buf := make([]byte, 4096)
	for {
		n, err := s.em.Read(buf)
		if n > 0 && !s.muteReplies.Load() {
			s.wmu.Lock()
			_, _ = s.pty.Write(buf[:n])
			s.wmu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// quietLoop flips running <-> quiet from the time of the last output.
func (s *Session) quietLoop() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.stopTick:
			return
		case <-t.C:
			s.mu.Lock()
			flip := s.state == Running && time.Since(s.lastOutput) >= s.quietAfter
			if flip {
				s.state = Quiet
			}
			s.mu.Unlock()
			if flip {
				s.mgr.emit(Event{Kind: EventState, ID: s.id})
			}
		}
	}
}

// wait ends the session when the program exits.
func (s *Session) wait(readerDone <-chan struct{}) {
	err := s.cmd.Wait()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				code = 128 + int(ws.Signal())
			}
		} else {
			code = -1
		}
	}
	// a grandchild may keep the PTY open: do not wait for the reader forever
	select {
	case <-readerDone:
	case <-time.After(500 * time.Millisecond):
	}
	close(s.stopTick)
	_ = s.pty.Close()
	// end the reply pump: close the emulator's input pipe (Emulator.Close writes a flag the pump reads)
	if pw, ok := s.em.InputPipe().(*io.PipeWriter); ok {
		_ = pw.CloseWithError(io.EOF)
	}
	s.mu.Lock()
	s.state, s.exitCode = Exited, code
	for sub := range s.subs {
		delete(s.subs, sub)
		close(sub.c)
	}
	s.mu.Unlock()
	s.notify()
	close(s.done)
	s.mgr.emit(Event{Kind: EventExit, ID: s.id})
}

// signalGroup sends sig to the session's whole process group.
func (s *Session) signalGroup(sig syscall.Signal) {
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-s.cmd.Process.Pid, sig)
}

// Terminate ends the session: SIGHUP to the process group, then SIGKILL after
// two seconds if anything is still running. It returns when the session is done.
func (s *Session) Terminate() {
	if s.State() == Exited {
		return
	}
	s.killed.Store(true)
	s.signalGroup(syscall.SIGHUP)
	select {
	case <-s.done:
		return
	case <-time.After(s.mgr.grace):
	}
	s.signalGroup(syscall.SIGKILL)
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
	}
}

// Killed reports whether creampi ended the session (as opposed to it exiting).
func (s *Session) Killed() bool { return s.killed.Load() }

// lastLine is the last non-empty line on the screen, for lists. A list asks on
// every redraw, so the answer is kept for a short while.
func (s *Session) lastLine() string {
	s.mu.Lock()
	if !s.lastLineAt.IsZero() && time.Since(s.lastLineAt) < 400*time.Millisecond {
		t := s.lastLineText
		s.mu.Unlock()
		return t
	}
	s.mu.Unlock()
	text := ""
	rows := strings.Split(ansi.Strip(s.em.Render()), "\n")
	for i := len(rows) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(rows[i]); t != "" {
			text = t
			break
		}
	}
	s.mu.Lock()
	s.lastLineAt, s.lastLineText = time.Now(), text
	s.mu.Unlock()
	return text
}
