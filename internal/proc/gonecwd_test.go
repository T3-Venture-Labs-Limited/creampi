package proc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

func TestFallbackDir(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "proj")
	for _, d := range []string{repo, filepath.Join(repo, ".worktrees", "morgan"), filepath.Join(repo, "pkg")} {
		os.MkdirAll(d, 0o700)
	}
	cases := []struct{ name, in, want string }{
		{"a worktree goes back to its repository", filepath.Join(repo, ".worktrees", "morgan", "dev-152"), repo},
		{"nearest ancestor that exists", filepath.Join(repo, "pkg", "a", "b"), filepath.Join(repo, "pkg")},
		{"the folder itself when it exists", repo, repo},
		{"nothing exists below the root", filepath.Join(root, "x", "y"), root},
	}
	for _, c := range cases {
		if got := FallbackDir(c.in); got != c.want {
			t.Errorf("%s: FallbackDir(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
	if got := FallbackDir("/nonexistent-root-xyz/a"); got != "/" {
		t.Errorf("no ancestor: %q", got)
	}
}

// A session whose folder was removed (the worktree was deleted while Pi ran in
// it) cannot be resumed by Pi. Restart takes a copy of the session in the
// fallback folder, keeps the history, tells the user, and leaves the original.
func TestRestartAfterTheSessionFolderIsRemoved(t *testing.T) {
	e := harness.New(t)
	repo := filepath.Join(e.Root, "repo")
	wt := filepath.Join(repo, ".worktrees", "feature")
	os.MkdirAll(wt, 0o700)

	var mu sync.Mutex
	var notes []string
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Cwd = wt
	s.OnDiag = func(level, text string) { mu.Lock(); notes = append(notes, level+": "+text); mu.Unlock() }
	var locked []string
	s.OnSession = func(_, file string) error { locked = append(locked, file); return nil }
	r, err := Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "work in the worktree"}); err != nil {
		t.Fatal(err)
	}
	settle(t, r)
	orig := r.SessionFile()
	before, _ := os.ReadFile(orig)
	wantRoles := roles(t, r)

	// the worktree is removed, then Pi dies as it did
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	syscall.Kill(r.Client().Pid(), syscall.SIGKILL)
	select {
	case <-r.Crashed():
	case <-time.After(10 * time.Second):
		t.Fatal("no crash reported")
	}

	if err := r.Restart(context.Background()); err != nil {
		t.Fatalf("restart with the folder gone: %v", err)
	}
	if got := r.Cwd(); got != repo {
		t.Fatalf("restarted in %q, want the repository %q", got, repo)
	}
	if got := roles(t, r); strings.Join(got, ",") != strings.Join(wantRoles, ",") {
		t.Fatalf("history after the restart is %v, want %v", got, wantRoles)
	}
	if got := bash(t, r, "pwd"); got != repo {
		t.Fatalf("pi runs in %q, want %q", got, repo)
	}
	if r.SessionFile() == orig {
		t.Fatal("the restart reused the original file instead of a copy")
	}
	after, _ := os.ReadFile(orig)
	if string(after) != string(before) {
		t.Fatal("the original session file was changed")
	}
	if len(locked) < 2 || locked[len(locked)-1] != r.SessionFile() {
		t.Fatalf("the session lock did not follow the copy: %v", locked)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(notes) == 0 || !strings.Contains(notes[len(notes)-1], wt) || !strings.Contains(notes[len(notes)-1], repo) {
		t.Fatalf("the user was not told where and why: %v", notes)
	}
}

func TestRestartOfANeverPromptedSessionWhoseFolderIsGone(t *testing.T) {
	e := harness.New(t)
	repo := filepath.Join(e.Root, "repo")
	wt := filepath.Join(repo, ".worktrees", "feature")
	os.MkdirAll(wt, 0o700)
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Cwd = wt
	r, err := Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	os.RemoveAll(wt)
	if err := r.Restart(context.Background()); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if got := r.Cwd(); got != repo {
		t.Fatalf("restarted in %q, want %q", got, repo)
	}
}

func TestStartOnASessionWhoseFolderIsGoneSaysSo(t *testing.T) {
	e := harness.New(t)
	gone := filepath.Join(e.Root, "gone")
	os.MkdirAll(gone, 0o700)
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Cwd = gone
	r, err := Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "x"}); err != nil {
		t.Fatal(err)
	}
	settle(t, r)
	file := r.SessionFile()
	r.Stop()
	os.RemoveAll(gone)

	_, err = Start(context.Background(), spec(t, e, pi.Target{File: file}))
	var miss *MissingCwdError
	if !errors.As(err, &miss) || miss.Cwd != gone {
		t.Fatalf("want a MissingCwdError for %q, got %v", gone, err)
	}
}

// roles lists the role of every message Pi holds for the open session.
func roles(t *testing.T, r *Runner) []string {
	t.Helper()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	var rs []string
	for _, m := range out.Messages {
		rs = append(rs, m.Role)
	}
	return rs
}
