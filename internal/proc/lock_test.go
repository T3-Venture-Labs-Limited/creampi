package proc

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

func prompt(t *testing.T, r *Runner, text string) {
	t.Helper()
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": text}); err != nil {
		t.Fatal(err)
	}
	settle(t, r)
}

// A new session is locked as soon as Pi reports its file, a second taker is
// refused, and quitting releases the lock. A fork is locked under its new file,
// and the source session's lock is not touched by the fork.
func TestNewAndForkedSessionsAreLockedWhenPiReportsTheFile(t *testing.T) {
	e := harness.New(t)
	h := &lock.Holder{Version: "test"}
	sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sp.OnSession = func(_, file string) error { return h.Switch(file) }
	r, err := Start(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	file := r.SessionFile()
	if h.Current() != file || file == "" {
		t.Fatalf("holder %q session %q", h.Current(), file)
	}
	var held *lock.HeldError
	if _, err := lock.Acquire(file, "second"); !errors.As(err, &held) || held.By.PID != os.Getpid() {
		t.Fatalf("second taker: %v", err)
	}
	prompt(t, r, "hello")
	r.Stop()
	h.Release()
	if _, ok := lock.Read(file); ok {
		t.Fatal("lock left after quit")
	}

	// Fork the finished session in a second window while a first one holds it.
	l, err := lock.Acquire(file, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	h2 := &lock.Holder{Version: "test"}
	sp2 := spec(t, e, pi.Target{Fork: file})
	sp2.OnSession = func(_, f string) error { return h2.Switch(f) }
	r2, err := Start(context.Background(), sp2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r2.Stop(); h2.Release() }()
	if r2.SessionFile() == file || h2.Current() != r2.SessionFile() {
		t.Fatalf("fork opened %q (source %q), holder %q", r2.SessionFile(), file, h2.Current())
	}
	if messageCount(t, r2) < 2 {
		t.Fatal("fork lost the history")
	}
	if o, _ := lock.Read(file); o.Version != "first" {
		t.Fatalf("source lock changed: %+v", o)
	}
}

// If the session cannot be locked, Pi is stopped and Start fails.
func TestStartFailsWhenSessionLockIsRefused(t *testing.T) {
	e := harness.New(t)
	sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sp.OnSession = func(_, file string) error { return &lock.HeldError{File: file} }
	if _, err := Start(context.Background(), sp); err == nil {
		t.Fatal("expected failure")
	}
}
