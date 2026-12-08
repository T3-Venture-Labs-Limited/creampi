package bridge

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

func ctxT(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return c
}

type rig struct {
	e   *harness.Env
	srv *Server
	r   *proc.Runner
}

// start runs real Pi under the harness with the bridge loaded (or not).
// bridgeSource is the extension the rig loads; a test may load a changed copy (a shorter wait).
var bridgeSource = extension.Bridge

func start(t *testing.T, withBridge bool, extra ...string) *rig {
	t.Helper()
	return startWith(t, nil, withBridge, extra...)
}

func startWith(t *testing.T, hopts []harness.Option, withBridge bool, extra ...string) *rig {
	t.Helper()
	e := harness.New(t, hopts...)
	args := []string{"--no-skills", "--provider", "fake", "--model", "fake-1"}
	env := pi.ChildEnv(e.Environ())
	g := &rig{e: e}
	if withBridge {
		srv, err := Listen(filepath.Join(e.Root, "run"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		g.srv = srv
		file := filepath.Join(e.Root, "creampi-bridge.ts")
		if err := os.WriteFile(file, bridgeSource, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-e", file)
		env = append(env, srv.Env()...)
	}
	for _, x := range extra {
		if x == "--with-skills" { // a marker for tests about skills: drop --no-skills
			args = slicesDelete(args, "--no-skills")
			continue
		}
		args = append(args, x)
	}
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: env, Args: args,
		Target:   pi.Target{New: true, ID: pi.NewID()},
		QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop() })
	g.r = r
	return g
}

func (g *rig) bash(t *testing.T, cmd string) string {
	t.Helper()
	resp, err := g.r.Client().Call(context.Background(), map[string]any{"type": "bash", "command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Output string }
	_ = json.Unmarshal(resp.Data, &out)
	return strings.TrimSpace(out.Output)
}

func TestHelloArrivesWithFeaturesAndSession(t *testing.T) {
	g := start(t, true)
	h, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	if h.Version != 1 || h.Cwd != g.e.WorkDir || h.SessionFile != g.r.SessionFile() {
		t.Fatalf("hello %+v (session %q)", h, g.r.SessionFile())
	}
	for _, f := range []string{"inventory", "note.add", "tree.navigate"} {
		if !h.Has(f) {
			t.Errorf("feature %s missing: %v", f, h.Features)
		}
	}
	if h.Token != "" {
		t.Error("token must not be kept after the check")
	}
}

func TestInventoryAndNoteAdd(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	raw, err := g.srv.Call(ctxT(t, 10*time.Second), "inventory", nil)
	if err != nil {
		t.Fatal(err)
	}
	var inv struct {
		Tools []string `json:"tools"`
	}
	_ = json.Unmarshal(raw, &inv)
	have := strings.Join(inv.Tools, ",")
	if !strings.Contains(have, "bash") || !strings.Contains(have, "read") {
		t.Fatalf("tools %v", inv.Tools)
	}
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "note.add", map[string]any{"customType": "creampi-note", "text": "remember this"}); err != nil {
		t.Fatal(err)
	}
	resp, err := g.r.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resp.Data), "remember this") {
		t.Fatalf("note not in the transcript: %s", resp.Data)
	}
}

func TestNewHelloAfterSwitchIntoAnotherFolder(t *testing.T) {
	g := start(t, true)
	h1, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	// make a session that lives in another folder
	other := filepath.Join(g.e.Root, "folder-b")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	sb, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: other, Env: pi.ChildEnv(g.e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1"},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "made in B"}); err != nil {
		t.Fatal(err)
	}
	waitSettled(t, sb)
	fileB := sb.SessionFile()
	sb.Stop()

	n := g.srv.Hellos()
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "switch_session", "sessionPath": fileB}); err != nil {
		t.Fatal(err)
	}
	h2, err := g.srv.WaitHello(ctxT(t, 20*time.Second), n)
	if err != nil {
		t.Fatalf("no new hello after the switch: %v", err)
	}
	if h2.Cwd != other || h2.SessionFile != fileB || h2.Cwd == h1.Cwd {
		t.Fatalf("hello after switch %+v", h2)
	}
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "inventory", nil); err != nil {
		t.Fatalf("bridge unusable after the switch: %v", err)
	}
}

func TestNewHelloAfterReload(t *testing.T) {
	ext, _ := filepath.Abs("../../testdata/ext/reload.ts")
	g := start(t, true, "-e", ext)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	n := g.srv.Hellos()
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/reloadme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), n); err != nil {
		t.Fatalf("no new hello after ctx.reload(): %v", err)
	}
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "inventory", nil); err != nil {
		t.Fatalf("bridge unusable after reload: %v", err)
	}
}

func TestSocketAndTokenAreNotInTheToolEnvironment(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if out := g.bash(t, "env | grep -c CREAMPI_ || true"); out != "0" {
		t.Fatalf("CREAMPI_* visible to tools (%s lines): %s", out, g.bash(t, "env | grep CREAMPI_ | sed 's/=.*/=<hidden>/'"))
	}
}

func TestRequestIsAnsweredMidRun(t *testing.T) {
	g := start(t, true)
	g.e.Fake.SlowDelay = 300 * time.Millisecond
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "SLOW please"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, g.r, "message_update")
	done := make(chan error, 1)
	go func() {
		_, err := g.srv.Call(ctxT(t, 5*time.Second), "inventory", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no answer while the model was streaming")
	}
}

func TestMissingBridgeDegrades(t *testing.T) {
	g := start(t, false)
	srv, err := Listen(filepath.Join(g.e.Root, "run2"))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if _, err := srv.Call(ctxT(t, time.Second), "inventory", nil); err != ErrNoBridge {
		t.Fatalf("want ErrNoBridge, got %v", err)
	}
	if out := g.bash(t, "echo still-works"); out != "still-works" {
		t.Fatalf("pi without the bridge: %q", out)
	}
	if _, ok := srv.Hello(); ok {
		t.Fatal("a hello appeared without an extension")
	}
}

func TestWrongTokenIsRejected(t *testing.T) {
	srv, err := Listen(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	c, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte(`{"op":"event","topic":"hello","data":{"token":"nope","version":1}}` + "\n"))
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	if _, err := c.Read(buf); err == nil {
		t.Fatal("the connection should have been closed")
	}
	if srv.Hellos() != 0 {
		t.Fatal("a wrong token counted as a hello")
	}
}

func TestSocketPermissionsAndStaleCleanup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "4194000.sock")
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := Listen(dir)
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("socket of a dead process was not removed")
	}
	st, _ := os.Stat(srv.Path())
	if st.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v", st.Mode().Perm())
	}
	ds, _ := os.Stat(dir)
	if ds.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", ds.Mode().Perm())
	}
}

func waitSettled(t *testing.T, r *proc.Runner) { t.Helper(); waitFor(t, r, "agent_settled") }

func waitFor(t *testing.T, r *proc.Runner, typ string) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case rec, ok := <-r.Client().Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if rec.Type == typ {
				return
			}
		case <-deadline:
			t.Fatalf("timeout waiting for %s", typ)
		}
	}
}

func TestNavigateInPlaceToAnEarlierReply(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	call := func(cmd map[string]any) json.RawMessage {
		t.Helper()
		resp, err := g.r.Client().Call(context.Background(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	for _, text := range []string{"first question", "second question"} {
		call(map[string]any{"type": "prompt", "message": text})
		waitSettled(t, g.r)
	}
	var tree struct {
		Tree []struct {
			Entry struct {
				ID      string `json:"id"`
				Message struct {
					Role string `json:"role"`
				} `json:"message"`
			} `json:"entry"`
			Children []json.RawMessage `json:"children"`
		} `json:"tree"`
	}
	_ = json.Unmarshal(call(map[string]any{"type": "get_tree"}), &tree)
	// the first assistant reply: walk down the single chain
	var entries struct {
		Entries []struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Message struct {
				Role string `json:"role"`
			} `json:"message"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(call(map[string]any{"type": "get_entries"}), &entries)
	var firstReply string
	for _, e := range entries.Entries {
		if e.Type == "message" && e.Message.Role == "assistant" {
			firstReply = e.ID
			break
		}
	}
	if firstReply == "" {
		t.Fatalf("no assistant entry in %s", call(map[string]any{"type": "get_entries"}))
	}

	cancelled, err := g.srv.Navigate(ctxT(t, 20*time.Second), firstReply, false, func(id string) error {
		_, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/creampi-run " + id})
		return err
	})
	if err != nil || cancelled {
		t.Fatalf("navigate: cancelled=%v err=%v", cancelled, err)
	}
	msgs := string(call(map[string]any{"type": "get_messages"}))
	if !strings.Contains(msgs, "first question") || strings.Contains(msgs, "second question") {
		t.Fatalf("branch after the move should end at the first reply: %s", msgs)
	}
	// the abandoned branch is still in the tree
	if all := string(call(map[string]any{"type": "get_entries"})); !strings.Contains(all, "second question") {
		t.Fatal("the old branch disappeared from the session")
	}
}

// Plain Pi, and Pi with the extension file loaded but no creampi environment,
// must not show any creampi-* command: the extension stays inert.
func TestPlainPiShowsNoCreampiCommands(t *testing.T) {
	names := func(g *rig) string {
		resp, err := g.r.Client().Call(context.Background(), map[string]any{"type": "get_commands"})
		if err != nil {
			t.Fatal(err)
		}
		return string(resp.Data)
	}
	if got := names(start(t, false)); strings.Contains(got, "creampi") {
		t.Fatalf("plain pi lists a creampi command: %s", got)
	}
	e := harness.New(t)
	file := filepath.Join(e.Root, "creampi-bridge.ts")
	if err := os.WriteFile(file, extension.Bridge, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: pi.ChildEnv(e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1", "-e", file},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "get_commands"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(resp.Data), "creampi") {
		t.Fatalf("an unconfigured extension registered a command: %s", resp.Data)
	}
}

// session.rename writes the name into a session that is not open, with Pi's
// own SessionManager, so the entry has exactly the shape RPC set_session_name
// writes for the open session.
func TestRenameAnotherSessionThroughPisOwnCode(t *testing.T) {
	g := start(t, true)
	h, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Has("session.rename") {
		t.Fatalf("features %v", h.Features)
	}
	call := func(cmd map[string]any) {
		t.Helper()
		if _, err := g.r.Client().Call(context.Background(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	call(map[string]any{"type": "prompt", "message": "alpha"})
	waitSettled(t, g.r)
	first := g.r.SessionFile()
	call(map[string]any{"type": "new_session"})
	if err := g.r.Sync(ctxT(t, 10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 1); err != nil {
		t.Fatal(err)
	}
	second := g.r.SessionFile()
	if first == "" || second == "" || first == second {
		t.Fatalf("sessions %q %q", first, second)
	}

	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "session.rename", map[string]any{"path": first, "name": "renamed by bridge"}); err != nil {
		t.Fatalf("rename: %v", err)
	}
	sums := pi.Scan(filepath.Dir(first), nil)
	var got pi.Summary
	for _, s := range sums {
		if s.File == first {
			got = s
		}
	}
	if got.Name != "renamed by bridge" || !got.Named {
		t.Fatalf("the manager does not see the name: %+v", got)
	}

	// the open session is refused: it has its own RPC
	_, err = g.srv.Call(ctxT(t, 10*time.Second), "session.rename", map[string]any{"path": second, "name": "nope"})
	if err == nil || !strings.Contains(err.Error(), "open session") {
		t.Fatalf("open session was not refused: %v", err)
	}
	// empty names are refused too
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "session.rename", map[string]any{"path": first, "name": "  "}); err == nil {
		t.Fatal("an empty name was accepted")
	}

	// same entry shape as Pi's own RPC rename (Pi writes a session file at its
	// first message, so give the open session one)
	call(map[string]any{"type": "prompt", "message": "beta"})
	waitSettled(t, g.r)
	call(map[string]any{"type": "set_session_name", "name": "via rpc"})
	shape := func(file string) string {
		b, _ := os.ReadFile(file)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		var e map[string]any
		_ = json.Unmarshal([]byte(lines[len(lines)-1]), &e)
		if e["type"] != "session_info" {
			t.Fatalf("%s: last entry is %v; file tail: %q", file, e, b[max(len(b)-300, 0):])
		}
		var keys []string
		for k := range e {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return strings.Join(keys, ",")
	}
	if a, b := shape(first), shape(second); a != b {
		t.Fatalf("entry shapes differ: bridge %s, rpc %s", a, b)
	}
}

func slicesDelete(in []string, drop string) []string {
	out := in[:0:0]
	for _, a := range in {
		if a != drop {
			out = append(out, a)
		}
	}
	return out
}
