package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func spec(t *testing.T, e *harness.Env, target pi.Target) Spec {
	return Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: pi.ChildEnv(e.Environ()),
		Args: []string{"--no-skills", "--provider", "fake", "--model", "fake-1"}, Target: target,
		QuitWait: func() time.Duration { return time.Second },
	}
}

func settle(t *testing.T, r *Runner) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case rec, ok := <-r.Client().Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if rec.Type == "agent_settled" {
				return
			}
		case <-deadline:
			t.Fatal("timeout")
		}
	}
}

func bash(t *testing.T, r *Runner, cmd string) string {
	t.Helper()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "bash", "command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Output string }
	json.Unmarshal(resp.Data, &out)
	return strings.TrimSpace(out.Output)
}

func messageCount(t *testing.T, r *Runner) int {
	t.Helper()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Messages []json.RawMessage }
	json.Unmarshal(resp.Data, &m)
	return len(m.Messages)
}

// A session recorded in another folder is opened with switch_session; after the
// Pi process is killed, Restart reopens the same file in that folder with the
// transcript intact, and the crash is reported once with the stderr tail.
func TestCrashThenRestartKeepsSessionAndFolder(t *testing.T) {
	e := harness.New(t)
	folderB := filepath.Join(e.Root, "folder-b")
	os.MkdirAll(folderB, 0o700)

	// Make a session whose header cwd is folder B by running Pi there once.
	sb := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sb.Cwd = folderB
	rb, err := Start(context.Background(), sb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rb.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "made in B"}); err != nil {
		t.Fatal(err)
	}
	settle(t, rb)
	fileB := rb.SessionFile()
	rb.Stop()

	// Main runner starts in the work folder.
	r, err := Start(context.Background(), spec(t, e, pi.Target{New: true, ID: pi.NewID()}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if got := bash(t, r, "pwd"); got != e.WorkDir {
		t.Fatalf("pwd %q want %q", got, e.WorkDir)
	}

	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "switch_session", "sessionPath": fileB}); err != nil {
		t.Fatal(err)
	}
	if err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.SessionFile() != fileB || r.Cwd() != folderB {
		t.Fatalf("tracked %q in %q", r.SessionFile(), r.Cwd())
	}
	if got := bash(t, r, "pwd"); got != folderB {
		t.Fatalf("pwd after switch %q", got)
	}
	before := messageCount(t, r)
	if before < 2 {
		t.Fatalf("expected the session's messages, got %d", before)
	}

	// Kill the child.
	if err := syscall.Kill(-r.Client().Pid(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-r.Crashed():
		if c.Err == nil {
			t.Error("crash should carry an exit error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no crash report")
	}

	if err := r.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.SessionFile() != fileB || r.Cwd() != folderB {
		t.Fatalf("after restart: %q in %q", r.SessionFile(), r.Cwd())
	}
	// Count before running anything: `pwd` itself appends a bash message.
	if after := messageCount(t, r); after != before {
		t.Fatalf("transcript changed across restart: %d -> %d", before, after)
	}
	if got := bash(t, r, "pwd"); got != folderB {
		t.Fatalf("pwd after restart %q", got)
	}
	select {
	case c := <-r.Crashed():
		t.Fatalf("restart must not report a crash: %+v", c)
	case <-time.After(300 * time.Millisecond):
	}
}

// A brand-new session that never got a prompt restarts by id (no file yet).
func TestRestartBeforeFirstPrompt(t *testing.T) {
	e := harness.New(t)
	id := pi.NewID()
	r, err := Start(context.Background(), spec(t, e, pi.Target{New: true, ID: id}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if r.SessionID() != id {
		t.Fatalf("id %q want %q", r.SessionID(), id)
	}
	if err := r.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.SessionID() != id {
		t.Fatalf("id after restart %q", r.SessionID())
	}
}

func TestStartRefusesMissingFolder(t *testing.T) {
	e := harness.New(t)
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Cwd = filepath.Join(e.Root, "gone")
	if _, err := Start(context.Background(), s); err == nil {
		t.Fatal("expected error")
	}
}

func TestReadyHookFailureAbortsStart(t *testing.T) {
	e := harness.New(t)
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Ready = func(context.Context, *rpc.Client) error { return os.ErrDeadlineExceeded }
	if _, err := Start(context.Background(), s); err == nil {
		t.Fatal("expected error")
	}
}

// A variable that appears while Pi runs is in the next Pi process (restart, and a crash recovery
// goes through the same start), and one removed is gone.
func TestEnvFnIsReadAtEveryStartSoARestartSeesCurrentSecrets(t *testing.T) {
	e := harness.New(t)
	base := pi.ChildEnv(e.Environ())
	extra := []string{}
	sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sp.Env = nil
	sp.EnvFn = func() []string { return append(append([]string(nil), base...), extra...) }
	r, err := Start(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if got := bash(t, r, `printenv SPIKE_SECRET || echo none`); got != "none" {
		t.Fatalf("before: %q", got)
	}
	extra = []string{"SPIKE_SECRET=added-later"}
	if err := r.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := bash(t, r, `printenv SPIKE_SECRET`); got != "added-later" {
		t.Fatalf("after restart: %q", got)
	}
	extra = nil
	if err := r.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := bash(t, r, `printenv SPIKE_SECRET || echo none`); got != "none" {
		t.Fatalf("after removal: %q", got)
	}
}
