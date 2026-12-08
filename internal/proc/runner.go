// Package proc owns the Pi child process for one creampi window: it starts Pi
// on a resolved session, tracks the session file and working folder (design
// D15), reports crashes, and restarts Pi on the same session (design D2).
package proc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// environ is the child environment for one start.
func (s Spec) environ() []string {
	if s.EnvFn != nil {
		return s.EnvFn()
	}
	return s.Env
}

// Spec says how to run Pi.
type Spec struct {
	PiPath string
	Cwd    string   // working folder for a new session
	Env    []string // complete child environment
	// EnvFn, when set, is called at every start, restart, crash recovery and fork instead of using Env, so the
	// environment can follow what changed while Pi ran (a secret the user added).
	EnvFn  func() []string
	Args   []string // extra arguments (-e bridge, --model, --name, passthrough)
	Target pi.Target
	Diag   rpc.Sink
	// OnDiag receives the problems Pi reports on stderr while it starts (every start).
	OnDiag   func(level, text string)
	QuitWait func() time.Duration // wait after closing stdin; nil = pi.PlainQuitWait
	// Ready, if set, runs after Pi answers get_state on every (re)start. The
	// bridge uses it to wait for its hello (task 8.3).
	Ready func(ctx context.Context, c *rpc.Client) error
	// OnClient is called with every new client (first start and restarts) so the
	// caller can attach an event forwarder. Events queue until read.
	OnClient func(c *rpc.Client)
	// OnSession runs after Pi reports its session on every (re)start, when the
	// session file differs from the one before (first start of a new or forked
	// session, or a restart that recreated a never-prompted session). creampi
	// takes the session lock here (design D9). An error aborts the start.
	OnSession func(old, file string) error
}

// MissingCwdError says the folder a session was recorded in no longer exists.
// Pi refuses to resume such a session in non-interactive modes, so opening it
// again takes a fork in another folder (see Runner.Restart).
type MissingCwdError struct{ Session, Cwd string }

func (e *MissingCwdError) Error() string {
	return fmt.Sprintf("session folder %q no longer exists", e.Cwd)
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// FallbackDir is the folder to continue in when cwd is gone. A path inside a
// ".worktrees" folder goes back to the repository that held it; otherwise the
// nearest ancestor that still exists is used.
func FallbackDir(cwd string) string {
	cwd = filepath.Clean(cwd)
	parts := strings.Split(cwd, string(filepath.Separator))
	for i, part := range parts {
		if part == ".worktrees" && i > 1 {
			if repo := string(filepath.Separator) + filepath.Join(parts[1:i]...); isDir(repo) {
				return repo
			}
			break
		}
	}
	for p := cwd; ; p = filepath.Dir(p) {
		if isDir(p) {
			return p
		}
		if p == filepath.Dir(p) {
			return string(filepath.Separator)
		}
	}
}

// CrashTail is how many of Pi's last stderr lines a Crash carries. Bun prints its
// crash report there, and the report is what names the fault.
const CrashTail = 60

// Crash describes an unexpected exit.
type Crash struct {
	Err    error
	Stderr []string
}

// Runner manages one Pi process at a time.
type Runner struct {
	spec Spec

	mu     sync.Mutex
	client *rpc.Client
	file   string // current session file ("" until Pi reports it)
	id     string // current session id
	cwd    string
	gen    int // increments on every (re)start; crash reports only the live generation
	quit   bool

	crashed chan Crash
}

// Start launches Pi for spec.Target.
func Start(ctx context.Context, spec Spec) (*Runner, error) {
	r := &Runner{spec: spec, cwd: spec.Cwd, crashed: make(chan Crash, 1)}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.startLocked(ctx, spec.Target); err != nil {
		return nil, err
	}
	return r, nil
}

// Client is the current RPC client. It changes after Restart.
func (r *Runner) Client() *rpc.Client { r.mu.Lock(); defer r.mu.Unlock(); return r.client }

// SessionFile is the open session's file (empty until the first prompt creates it
// for a brand-new session).
func (r *Runner) SessionFile() string { r.mu.Lock(); defer r.mu.Unlock(); return r.file }

// SessionID is the open session's id.
func (r *Runner) SessionID() string { r.mu.Lock(); defer r.mu.Unlock(); return r.id }

// Cwd is Pi's working folder: the open session's header cwd.
func (r *Runner) Cwd() string { r.mu.Lock(); defer r.mu.Unlock(); return r.cwd }

// Crashed delivers one Crash per unexpected exit of the live process.
func (r *Runner) Crashed() <-chan Crash { return r.crashed }

// NoteSession records a session switch (new_session, switch_session, fork,
// clone) so a later restart reopens the right file in the right folder.
func (r *Runner) NoteSession(file, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.file, r.id = file, id
	if h, err := pi.ReadHeader(file); err == nil && h.Cwd != "" {
		r.cwd = h.Cwd
	}
}

// Sync asks Pi which session is open and records it (use after any RPC that
// can change the session).
func (r *Runner) Sync(ctx context.Context) error {
	c := r.Client()
	st, err := getState(ctx, c)
	if err != nil {
		return err
	}
	r.NoteSession(st.SessionFile, st.SessionID)
	return nil
}

type state struct {
	SessionFile string `json:"sessionFile"`
	SessionID   string `json:"sessionId"`
}

func getState(ctx context.Context, c *rpc.Client) (state, error) {
	resp, err := c.Call(ctx, map[string]any{"type": "get_state"})
	if err != nil {
		return state{}, err
	}
	var st state
	if err := json.Unmarshal(resp.Data, &st); err != nil {
		return state{}, err
	}
	return st, nil
}

func (r *Runner) args(t pi.Target, cwdOverride string) ([]string, string, error) {
	a := []string{"--mode", "rpc", "--exclude-tools", "interactive_shell"}
	a = append(a, r.spec.Args...)
	cwd := r.cwd
	switch {
	case t.File != "":
		h, err := pi.ReadHeader(t.File)
		if err != nil {
			return nil, "", err
		}
		if h.Cwd != "" {
			cwd = h.Cwd
		}
		if cwdOverride == "" && !isDir(cwd) {
			return nil, "", &MissingCwdError{Session: t.File, Cwd: cwd}
		}
		a = append(a, "--session", t.File)
	case t.Fork != "":
		h, err := pi.ReadHeader(t.Fork)
		if err != nil {
			return nil, "", err
		}
		if h.Cwd != "" {
			cwd = h.Cwd
		}
		a = append(a, "--fork", t.Fork)
	case t.ID != "":
		a = append(a, "--session-id", t.ID)
	}
	if cwdOverride != "" {
		cwd = cwdOverride
	}
	if !isDir(cwd) {
		return nil, "", fmt.Errorf("session folder %q is not available", cwd)
	}
	return a, cwd, nil
}

func (r *Runner) startLocked(ctx context.Context, t pi.Target) error {
	return r.startAt(ctx, t, "")
}

// startAt is startLocked with the working folder chosen by the caller (empty:
// the session's own).
func (r *Runner) startAt(ctx context.Context, t pi.Target, cwdOverride string) error {
	args, cwd, err := r.args(t, cwdOverride)
	if err != nil {
		return err
	}
	c, err := rpc.Start(rpc.Config{Path: r.spec.PiPath, Args: args, Dir: cwd, Env: r.spec.environ(), Diag: r.spec.Diag, OnDiag: r.spec.OnDiag})
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	st, err := getState(cctx, c)
	if err != nil {
		c.Shutdown(0)
		if why := rpc.StartupFailure(c.StderrTail(8)); why != "" {
			return fmt.Errorf("pi did not start: %s", why)
		}
		return fmt.Errorf("pi did not start: %w", err)
	}
	if r.spec.Ready != nil {
		if err := r.spec.Ready(cctx, c); err != nil {
			c.Shutdown(0)
			return err
		}
	}
	if r.spec.OnSession != nil && st.SessionFile != "" && st.SessionFile != r.file {
		if err := r.spec.OnSession(r.file, st.SessionFile); err != nil {
			c.Shutdown(0)
			return err
		}
	}
	r.client, r.cwd, r.file, r.id = c, cwd, st.SessionFile, st.SessionID
	r.gen++
	go r.watch(c, r.gen)
	if r.spec.OnClient != nil {
		r.spec.OnClient(c)
	}
	return nil
}

func (r *Runner) watch(c *rpc.Client, gen int) {
	<-c.Done()
	r.mu.Lock()
	live := r.gen == gen && !r.quit
	r.mu.Unlock()
	if !live {
		return
	}
	select {
	case r.crashed <- Crash{Err: c.ExitErr(), Stderr: c.StderrTail(CrashTail)}:
	default:
	}
}

func (r *Runner) wait() time.Duration {
	if r.spec.QuitWait != nil {
		return r.spec.QuitWait()
	}
	return pi.PlainQuitWait
}

// Restart stops Pi (with the same shutdown budget as a quit, so extensions can
// finish) and starts it again on the same session in the tracked folder. The
// session file is reopened if it exists; a brand-new session that never got its
// first prompt is recreated by id.
func (r *Runner) Restart(ctx context.Context, onWait ...func()) error {
	r.Pause(onWait...)
	return r.Resume(ctx)
}

// Pause stops Pi the way Restart does, without starting it again: the session lock stays held (it is the
// runner's caller's, not Pi's) and the exit is not reported as a crash. Resume starts Pi again on the same
// session. Between the two nothing can talk to Pi, which is how Pi's own files can be replaced.
func (r *Runner) Pause(onWait ...func()) {
	r.mu.Lock()
	old := r.client
	r.gen++ // the old process's exit is not a crash
	r.mu.Unlock()
	if old != nil {
		old.Shutdown(r.wait(), onWait...)
	}
}

// Resume starts Pi again on the session it had when it was paused or last known.
func (r *Runner) Resume(ctx context.Context) error {
	r.mu.Lock()
	file, id := r.file, r.id
	r.mu.Unlock()
	t := pi.Target{File: file}
	if file == "" {
		t = pi.Target{ID: id, New: true}
	} else if _, err := os.Stat(file); err != nil {
		t = pi.Target{ID: id, New: true}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.quit {
		return errors.New("runner stopped")
	}
	t, cwdOverride := r.recoverFolder(t)
	return r.startAt(ctx, t, cwdOverride)
}

// recoverFolder handles a session whose folder has been removed (a worktree
// deleted while Pi ran in it, say). Pi will not resume it there, so a session
// with history restarts as a fork in FallbackDir, and a session that never got
// its first prompt starts new in FallbackDir. The original file is not touched.
// The caller holds r.mu.
func (r *Runner) recoverFolder(t pi.Target) (pi.Target, string) {
	gone, what := "", ""
	switch {
	case t.File != "":
		if h, err := pi.ReadHeader(t.File); err == nil && h.Cwd != "" && !isDir(h.Cwd) {
			gone, what = h.Cwd, "a copy of the session"
			t = pi.Target{Fork: t.File}
		}
	case t.New && r.cwd != "" && !isDir(r.cwd):
		gone, what = r.cwd, "a new session"
	}
	if gone == "" {
		return t, ""
	}
	fb := FallbackDir(gone)
	if r.spec.OnDiag != nil {
		r.spec.OnDiag("warning", fmt.Sprintf("The session's folder %s no longer exists, so Pi restarted on %s in %s. The original session file is unchanged.", gone, what, fb))
	}
	return t, fb
}

// RestartFork stops Pi and starts it on a fork of another session: Pi copies src
// into a new session file and the lock moves to it, so src is never written. If
// the fork cannot start (the source vanished, say) Pi is started again on the
// session it had, and the fork's error is returned.
func (r *Runner) RestartFork(ctx context.Context, src string, onWait ...func()) error {
	r.mu.Lock()
	old, file, id := r.client, r.file, r.id
	r.gen++
	r.mu.Unlock()
	if old != nil {
		old.Shutdown(r.wait(), onWait...)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.quit {
		return errors.New("runner stopped")
	}
	forkErr := r.startLocked(ctx, pi.Target{Fork: src})
	if forkErr == nil {
		return nil
	}
	back := pi.Target{File: file}
	if _, err := os.Stat(file); file == "" || err != nil {
		back = pi.Target{ID: id, New: true}
	}
	if err := r.startLocked(ctx, back); err != nil {
		return fmt.Errorf("%w (and Pi could not be started again: %v)", forkErr, err)
	}
	return forkErr
}

// Stop shuts Pi down for good (quit).
func (r *Runner) Stop(onWait ...func()) {
	r.mu.Lock()
	r.quit = true
	c := r.client
	r.mu.Unlock()
	if c != nil {
		c.Shutdown(r.wait(), onWait...)
	}
}
