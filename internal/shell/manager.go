package shell

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

// EventKind says what happened to a session.
type EventKind string

const (
	EventStarted EventKind = "started"
	EventState   EventKind = "state" // running <-> quiet
	EventExit    EventKind = "exit"
	EventRemoved EventKind = "removed"
)

// Event is sent to Options.OnEvent from the service's own goroutines. The
// handler must not block.
type Event struct {
	Kind EventKind
	ID   string
}

// Options configures a Manager.
type Options struct {
	Env       func() []string // the environment sessions inherit (default os.Environ)
	RingBytes int
	Grace     time.Duration // SIGHUP to SIGKILL (default 2 s)
	OnEvent   func(Event)
}

// Spec describes one session to start.
type Spec struct {
	Name, Reason string
	Command      string   // run with /bin/sh -c; empty with no Argv starts $SHELL
	Argv         []string // run directly instead of Command
	Cwd          string
	Cols, Rows   int
	Env          []string // extra NAME=value entries
	QuietAfter   time.Duration
}

// Manager owns every session.
type Manager struct {
	opt   Options
	grace time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
	order    []string
}

// New makes a Manager.
func New(opt Options) *Manager {
	if opt.Env == nil {
		opt.Env = os.Environ
	}
	if opt.RingBytes <= 0 {
		opt.RingBytes = DefaultRingBytes
	}
	g := opt.Grace
	if g <= 0 {
		g = killGrace
	}
	return &Manager{opt: opt, grace: g, sessions: map[string]*Session{}}
}

func (m *Manager) emit(e Event) {
	if m.opt.OnEvent != nil {
		m.opt.OnEvent(e)
	}
}

var (
	adjectives = []string{"amber", "brisk", "calm", "dusky", "eager", "faint", "gentle", "hazy", "ivory", "jolly", "keen", "lucid", "mellow", "nimble", "olive", "plucky", "quiet", "rapid", "sunny", "tidy", "umber", "vivid", "witty", "young", "zesty"}
	nouns      = []string{"reef", "fern", "harbor", "meadow", "pine", "ridge", "brook", "canyon", "delta", "ember", "forest", "glacier", "heron", "island", "juniper", "kelp", "lagoon", "maple", "nest", "orchard", "pebble", "quarry", "river", "summit", "thicket"}
)

func (m *Manager) newID() string {
	for i := 0; ; i++ {
		id := adjectives[rand.IntN(len(adjectives))] + "-" + nouns[rand.IntN(len(nouns))]
		if i > 50 {
			id += fmt.Sprintf("-%d", rand.IntN(1000))
		}
		if _, taken := m.sessions[id]; !taken {
			return id
		}
	}
}

// Start launches a program on a new PTY in its own session and process group.
func (m *Manager) Start(sp Spec) (*Session, error) {
	cols, rows := sp.Cols, sp.Rows
	if cols <= 0 {
		cols = DefaultCols
	}
	if rows <= 0 {
		rows = DefaultRows
	}
	q := sp.QuietAfter
	if q <= 0 {
		q = DefaultQuiet
	}
	var cmd *exec.Cmd
	display := sp.Command
	switch {
	case len(sp.Argv) > 0:
		cmd = exec.Command(sp.Argv[0], sp.Argv[1:]...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		display = strings.Join(sp.Argv, " ")
	case strings.TrimSpace(sp.Command) != "":
		cmd = exec.Command("/bin/sh", "-c", sp.Command) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	default:
		sh := os.Getenv("SHELL")
		if sh == "" {
			sh = "/bin/sh"
		}
		cmd = exec.Command(sh) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		display = sh
	}
	cwd := sp.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	cmd.Dir = cwd
	cmd.Env = ChildEnv(m.opt.Env(), sp.Env...)
	// a new session gives the program its own process group (so the whole tree can be
	// signalled) and, with Setctty, the PTY as its controlling terminal (see childAttr)
	cmd.SysProcAttr = childAttr()

	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		return nil, err
	}
	if err := pty.Start(cmd); err != nil {
		_ = pty.Close()
		return nil, err
	}
	if up, ok := pty.(*xpty.UnixPty); ok {
		_ = up.Slave().Close() // the program holds it now; closing ours lets EOF reach the reader
	}
	em := vt.NewSafeEmulator(cols, rows)
	em.SetScrollbackSize(scrollbackLines)

	s := &Session{
		name: sp.Name, command: display, cwd: cwd, reason: sp.Reason,
		started: time.Now(), quietAfter: q,
		pty: pty, cmd: cmd, em: em, ring: NewRing(m.opt.RingBytes),
		state: Running, lastOutput: time.Now(), cols: cols, rows: rows,
		cursors: map[string]int{}, drains: map[string]int64{},
		modes: map[ansi.Mode]bool{}, done: make(chan struct{}), stopTick: make(chan struct{}), mgr: m,
	}
	em.SetCallbacks(vt.Callbacks{
		EnableMode:  func(md ansi.Mode) { s.setMode(md, true) },
		DisableMode: func(md ansi.Mode) { s.setMode(md, false) },
		AltScreen: func(on bool) {
			s.modeMu.Lock()
			s.altScr = on
			s.modeMu.Unlock()
		},
		Title: func(t string) {
			s.modeMu.Lock()
			s.title = t
			s.modeMu.Unlock()
		},
	})

	m.mu.Lock()
	s.id = m.newID()
	if s.name == "" {
		s.name = s.id
	}
	m.sessions[s.id] = s
	m.order = append(m.order, s.id)
	m.mu.Unlock()

	readerDone := make(chan struct{})
	go s.replyPump()
	go s.readLoop(readerDone)
	go s.quietLoop()
	go s.wait(readerDone)
	m.emit(Event{Kind: EventStarted, ID: s.id})
	return s, nil
}

func (s *Session) setMode(md ansi.Mode, on bool) {
	s.modeMu.Lock()
	s.modes[md] = on
	s.modeMu.Unlock()
}

// Get finds a session by id.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// List returns every session (running ones and exited ones not yet dismissed),
// in the order they were started.
func (m *Manager) List() []Info {
	m.mu.Lock()
	ss := make([]*Session, 0, len(m.order))
	for _, id := range m.order {
		ss = append(ss, m.sessions[id])
	}
	m.mu.Unlock()
	out := make([]Info, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.Info())
	}
	return out
}

// Running lists the sessions whose program has not exited. Other parts of
// creampi (the worktree move, quitting) use it to warn before acting.
func (m *Manager) Running() []Info {
	var out []Info
	for _, i := range m.List() {
		if i.State != Exited {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Started.Before(out[b].Started) })
	return out
}

// Kill ends a session but keeps it in the list, so its output can still be read.
func (m *Manager) Kill(id string) error {
	s, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("no session %q", id)
	}
	s.Terminate()
	return nil
}

// Dismiss ends a session if it is running and removes it from the list.
func (m *Manager) Dismiss(id string) error {
	s, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("no session %q", id)
	}
	s.Terminate()
	m.mu.Lock()
	delete(m.sessions, id)
	for i, o := range m.order {
		if o == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	m.emit(Event{Kind: EventRemoved, ID: id})
	return nil
}

// Shutdown ends every running session: SIGHUP to each process group at once,
// then SIGKILL to what is left after the grace time. It returns when all are gone.
func (m *Manager) Shutdown() {
	var wg sync.WaitGroup
	for _, i := range m.Running() {
		s, ok := m.Get(i.ID)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Terminate()
		}()
	}
	wg.Wait()
}

// ErrNoSession is returned for an unknown id.
var ErrNoSession = errors.New("no such session")
