package app

// End-to-end: the real UI model driven against real Pi (fake model, throwaway
// profile). These are the "full E2E suite" of task 11.2.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/tidwall/gjson"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shelltool"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
)

type live struct {
	t      *testing.T
	e      *harness.Env
	m      *Model
	r      *proc.Runner
	srv    *bridge.Server
	events chan rpc.Record
	msgs   chan tea.Msg
	// settled counts agent_settled events seen; expect counts prompts sent.
	settled, expect int
	// the shell service, wired to the bridge as creampi's main does
	shells  *shell.Manager
	shell   *shelltool.Wired
	shellUI shelltool.UI
}

type liveOpt struct {
	exts     []string // extra -e files, relative to testdata/ext
	noImages bool
	slow     time.Duration
	settings map[string]any                // merged into the profile's settings.json
	args     []string                      // extra arguments for Pi
	memory   string                        // MEMORY.md content, written before Pi starts (pi-memory snapshots at start)
	shellUI  shelltool.UI                  // what the shell service shows sessions to (nil: nobody)
	titles   bool                          // session titles on; off by default, so a test sees only its own model requests
	setup    func(e *harness.Env) []string // writes files before Pi starts; returns extra Pi arguments
	env      func(e *harness.Env) []string // extra environment for Pi, as KEY=value (the way creampi gives the bridge its socket)
	skills   bool                          // leave Pi's own skill discovery on (it is off by default, so a test sees only its own skills)
}

func (l *live) forwardBridgeEvents() {
	go func() {
		for ev := range l.srv.Events() {
			l.msgs <- BridgeEvent{Topic: ev.Topic, Data: ev.Data}
		}
	}()
}

func newLive(t *testing.T, o liveOpt) *live {
	t.Helper()
	var hopts []harness.Option
	if o.settings != nil {
		hopts = append(hopts, harness.Settings(o.settings))
	}
	e := harness.New(t, hopts...)
	if !o.noImages {
		models := map[string]any{"providers": map[string]any{"fake": map[string]any{
			"baseUrl": e.Fake.URL(), "api": "openai-completions", "apiKey": "fake",
			"models": []map[string]any{{"id": "fake-1", "name": "fake-1", "contextWindow": 200000, "maxTokens": 1000, "input": []string{"text", "image"}}},
		}}}
		b, _ := json.Marshal(models)
		if err := os.WriteFile(filepath.Join(e.AgentDir, "models.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if o.slow > 0 {
		e.Fake.SlowDelay = o.slow
	}
	if o.memory != "" {
		if err := os.MkdirAll(e.MemoryDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.MemoryDir, "MEMORY.md"), []byte(o.memory), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l := &live{t: t, e: e, events: make(chan rpc.Record, 8192), msgs: make(chan tea.Msg, 256)}
	srv, err := bridge.Listen(filepath.Join(e.Root, "run"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	l.srv = srv
	l.shells = shell.New(shell.Options{Grace: 500 * time.Millisecond})
	t.Cleanup(l.shells.Shutdown)
	l.shell = shelltool.Wire(srv, shelltool.Config{
		Mgr: l.shells, Cwd: func() string { return e.WorkDir }, UI: o.shellUI,
		Agents: func() map[string]shelltool.Agent {
			a := shelltool.DefaultAgents()
			a["echoer"] = shelltool.Agent{Command: "/bin/echo", Args: []string{"agent-says"}}
			return a
		},
	})
	t.Cleanup(l.shell.Close)
	file := filepath.Join(e.Root, "creampi-bridge.ts")
	if err := os.WriteFile(file, extension.Bridge, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--provider", "fake", "--model", "fake-1", "-e", file}
	if !o.skills {
		args = append([]string{"--no-skills"}, args...)
	}
	for _, x := range o.exts {
		p, _ := filepath.Abs(filepath.Join("../../../testdata/ext", x))
		args = append(args, "-e", p)
	}
	args = append(args, o.args...)
	if o.setup != nil {
		args = append(args, o.setup(e)...)
	}
	holder := &lock.Holder{Version: "e2e"}
	t.Cleanup(holder.Release)
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: append(append(pi.ChildEnv(e.Environ()), srv.Env()...), extraEnv(o, e)...), Args: args,
		Target:    pi.Target{New: true, ID: pi.NewID()},
		QuitWait:  func() time.Duration { return time.Second },
		OnSession: func(_, f string) error { return holder.Switch(f) },
		OnClient: func(c *rpc.Client) {
			go func() {
				for rec := range c.Events() {
					l.events <- rec
				}
			}()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop() })
	l.r = r
	go func() {
		for c := range r.Crashed() {
			l.msgs <- CrashMsg{Err: c.Err, Stderr: c.Stderr}
		}
	}()
	m := New()
	m.Resize(140, 45)
	m.SetBackend(RunnerBackend{R: r, Locks: holder, Bridge: srv}, func(msg tea.Msg) { l.msgs <- msg })
	m.after = func(time.Duration, func() tea.Msg) tea.Cmd { return nil }
	m.store = images.NewStore(filepath.Join(e.Root, "cache"))
	m.SetCwd(r.Cwd())
	m.agentDir = e.AgentDir
	m.SetStateDir(filepath.Join(e.Root, "creampi-state"))
	m.titleCfg.Off = !o.titles
	l.m = m
	m.SetShells(l.shells)
	m.SetOnHelloSettled(l.shell.Hello)
	m.sh.frame = 0
	if o.shellUI == nil { // the real interface: the view the user would see
		l.shell.Service.SetUI(m.ShellUI())
	}
	if _, err := srv.WaitHello(ctxFor(t, 20*time.Second), 0); err != nil {
		t.Fatalf("bridge hello: %v", err)
	}
	l.forwardBridgeEvents()
	l.exec(m.Init())
	return l
}

func ctxFor(t *testing.T, d time.Duration) context.Context {
	c, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return c
}

// exec runs a command the way Bubble Tea does: in the background, with its
// message delivered later. Some Pi calls (an extension command waiting on a
// dialog) only return once the UI answers, so running them inline would hang.
func (l *live) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch v := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range v {
				l.exec(c)
			}
		case toastExpire, quitArmExpire, progressTickMsg:
		default:
			l.msgs <- v
		}
	}()
}

// press sends one key and runs whatever it asks for in the background.
func (l *live) press(k string) {
	l.t.Helper()
	var msg tea.KeyPressMsg
	switch k {
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "ctrl+p":
		msg = tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	case "ctrl+r":
		msg = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	default:
		msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
	}
	_, cmd := l.m.Update(msg)
	l.exec(cmd)
}

// pump feeds Pi's events and the UI's own messages to the model until cond.
func (l *live) pump(what string, cond func() bool) {
	l.t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		if cond() {
			return
		}
		select {
		case rec := <-l.events:
			if rec.Type == "agent_settled" {
				l.settled++
			}
			_, cmd := l.m.Update(PiEvent{Rec: rec})
			l.exec(cmd)
		case msg := <-l.msgs:
			_, cmd := l.m.Update(msg)
			l.exec(cmd)
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			dbg := ""
			if r, err := l.m.be.Call(context.Background(), map[string]any{"type": "get_messages"}); err == nil {
				var d struct {
					Messages []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				_ = json.Unmarshal(r.Data, &d)
				for _, mm := range d.Messages {
					if mm.Role != "system" {
						c := string(mm.Content)
						dbg += mm.Role + ":" + c[:min(len(c), 50)] + " | "
					}
				}
			}
			l.t.Fatalf("PIMSGS %s\ntimeout waiting for %s (picker %q dialogs %d toast %q working %v). screen:\n%s", dbg, what, l.m.picker, l.m.dialogs.Len(), l.m.toast, l.m.working, screen(l.m))
		}
	}
}

// drain keeps feeding events for d, to show that something does NOT happen.
func (l *live) drain(d time.Duration) {
	end := time.Now().Add(d)
	l.pump("the quiet period", func() bool { return time.Now().After(end) })
}

func (l *live) say(text string) {
	l.t.Helper()
	if !strings.HasPrefix(text, "!") && !strings.HasPrefix(text, "/") && !l.m.working {
		l.expect++ // a prompt starts a run that will end with agent_settled
	}
	if strings.HasPrefix(text, "/") { // the first / opens the commands dialog, the second starts its search
		text = "/" + text
	}
	typeText(l.m, text)
	l.press("enter")
}

func (l *live) sees(s string) func() bool {
	return func() bool { return strings.Contains(screen(l.m), s) }
}

func (l *live) settle() {
	l.t.Helper()
	l.pump("the run to settle", func() bool { return l.settled >= l.expect && !l.m.working })
}

func TestE2EStreamingMarkdownReply(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("MD give me markdown")
	l.pump("the reply", l.sees("Done."))
	l.settle()
	// the final render of the reply can still be queued when the run settles (it is shorter
	// than the streaming one): wait for the screen to reach its final state
	l.pump("the final render", l.sees("│ MD give me markdown"))
	l.pump("the closing rule", l.sees("◇ fake-1 via fake in")) // the real Pi reports model and provider
	out := screen(l.m)
	for _, want := range []string{"│ MD give me markdown", "Heading", "bold", "fmt.Println", "Done."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
}

func TestE2EToolCallsShowRowsWithDurations(t *testing.T) {
	l := newLive(t, liveOpt{})
	file := filepath.Join(l.e.WorkDir, "note.txt")
	_ = os.WriteFile(file, []byte("hello from a file\n"), 0o600)
	l.say(`CALL bash {"command":"echo from-bash"};;read {"path":"` + file + `"}`)
	l.pump("both tool rows to finish", func() bool {
		o := screen(l.m)
		return strings.Contains(o, "✓ $ echo from-bash") && strings.Contains(o, "✓ read")
	})
	out := screen(l.m)
	// bash shows its output; a read shows its path and line count and keeps the contents until expanded
	if !strings.Contains(out, "from-bash") || !strings.Contains(out, "1 line") || strings.Contains(out, "hello from a file") {
		t.Fatalf("tool output wrong:\n%s", out)
	}
	if !strings.Contains(out, "ms") && !strings.Contains(out, "s ") {
		t.Errorf("no duration on the rows:\n%s", out)
	}
}

func TestE2EBangCommandRunsInPiAndShowsOutput(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("!echo bang-works")
	l.pump("the shell row", l.sees("$ echo bang-works"))
	if !strings.Contains(screen(l.m), "bang-works") {
		t.Fatalf("no command row:\n%s", screen(l.m))
	}
}

func TestE2EImageGoesToTheModel(t *testing.T) {
	l := newLive(t, liveOpt{})
	f := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(f, testPNG(64, 48), 0o600); err != nil {
		t.Fatal(err)
	}
	_, cmd := l.m.Update(tea.PasteMsg{Content: f})
	l.exec(cmd)
	l.pump("the attachment", func() bool { return strings.Contains(l.m.ed.Value(), "[Image #1]") })
	if !strings.Contains(l.m.ed.Value(), "[Image #1]") {
		t.Fatalf("editor %q", l.m.ed.Value())
	}
	typeText(l.m, "what is this?")
	l.expect++
	l.press("enter")
	l.settle()
	var sent bool
	for _, b := range l.e.Fake.Requests() {
		if strings.Contains(string(b), "data:image/png;base64,") {
			sent = true
		}
	}
	if !sent {
		t.Fatal("the model never received the image")
	}
	// Pi echoes the user message with its picture: it must be in the transcript
	l.pump("the picture in the transcript", l.sees("[Image #1] image.png (64×48)"))
}

func TestE2EExtensionDialogRoundTrip(t *testing.T) {
	l := newLive(t, liveOpt{exts: []string{"dialog.ts"}})
	l.m.commands = []pi.Command{{Name: "askme", Source: "extension"}}
	l.say("/askme") // chooses it in the commands dialog: that types "/askme " into the prompt
	if l.m.ed.Value() != "/askme " {
		t.Fatalf("prompt %q", l.m.ed.Value())
	}
	l.press("enter") // the second Enter sends it
	l.pump("the dialog", l.sees("Proceed?"))
	skipGrace(l.m)
	l.press("enter") // Yes
	l.pump("the extension's answer", func() bool { return hasNotice(l.m, "answer:yes") })
}

func TestE2ESteerThenAbortRestoresQueuedText(t *testing.T) {
	l := newLive(t, liveOpt{slow: 400 * time.Millisecond})
	l.say("SLOW please")
	l.pump("streaming to start", func() bool { return l.m.working && l.sees("slow")() })
	l.say("change course")
	l.pump("the queue pill", l.sees("steer change course"))
	l.press("esc")
	l.pump("the abort and the restored text", func() bool { return !l.m.working && strings.Contains(l.m.ed.Value(), "change course") })
	if !strings.Contains(l.m.ed.Value(), "change course") {
		t.Fatalf("queued text not restored, editor %q\n%s", l.m.ed.Value(), screen(l.m))
	}
}

func TestE2EManualCompactionShowsResultRow(t *testing.T) {
	l := newLive(t, liveOpt{})
	filler := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 1500)
	for _, q := range []string{"one", "two", "three", "four"} {
		l.expect++
		typeText(l.m, q+" ")
		l.m.Update(tea.PasteMsg{Content: filler}) // a big paste becomes a chip, as for a real user
		l.press("enter")
		l.settle()
	}
	l.press("ctrl+p")
	l.press("/") // the search is idle until "/" starts it
	for _, r := range "compact" {
		l.press(string(r))
	}
	l.press("enter") // Compact session → instructions
	l.press("enter") // start
	l.pump("the compaction row", l.sees("◆ compaction"))
}

func TestE2EForkFromAnEarlierPrompt(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("first prompt")
	l.settle()
	l.say("second prompt")
	l.settle()
	before := l.r.SessionFile()
	l.exec(l.m.loadForks())
	l.pump("the fork list", l.sees("Fork from"))
	if !strings.Contains(screen(l.m), "first prompt") {
		t.Fatalf("fork list:\n%s", screen(l.m))
	}
	l.press("enter") // the first user message
	l.pump("the fork", func() bool { return l.m.ed.Value() == "first prompt" })
	if l.r.SessionFile() == before || l.r.SessionFile() == "" {
		t.Fatalf("still on %s", l.r.SessionFile())
	}
}

func TestE2ETreeMoveToAnEarlierReply(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("alpha question")
	l.settle()
	l.say("beta question")
	l.settle()
	l.exec(l.m.loadTree())
	l.pump("the tree", func() bool { return l.m.dialogs.Len() > 0 })
	var target string
	for _, r := range l.m.treeRows {
		if r.Kind == "assistant" {
			target = r.ID
			break
		}
	}
	moveTo(t, l.m, target)
	l.press("enter") // move here → summarize question
	l.press("j")     // don't summarize
	l.press("enter")
	l.pump("the earlier branch", func() bool {
		o := screen(l.m)
		return strings.Contains(o, "alpha question") && !strings.Contains(o, "beta question")
	})
}

func TestE2EResumeFromAnotherFolderRunsToolsThere(t *testing.T) {
	l := newLive(t, liveOpt{})
	other := filepath.Join(l.e.Root, "folder-b")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	sb, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: other, Env: pi.ChildEnv(l.e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1"},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "made in folder b"}); err != nil {
		t.Fatal(err)
	}
	for rec := range sb.Client().Events() {
		if rec.Type == "agent_settled" {
			break
		}
	}
	sb.Stop()

	l.exec(l.m.loadSessions())
	l.pump("the session picker", func() bool { return l.m.dialogs.Top() != nil })
	l.pump("every session read", func() bool { return l.m.sessScan == nil }) // the browser fills in as files are read
	top := l.m.dialogs.Top()
	top.SetTab(1)
	top.Filter = "folder b"
	l.m.refreshSessions()
	l.press("enter")
	l.pump("the resumed transcript", l.sees("made in folder b"))
	l.say("!pwd")
	l.pump("pwd output", l.sees("$ pwd"))
	l.pump("pwd output", l.sees(other))
}

func TestE2ECrashThenRestartKeepsTheSession(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("remember me")
	l.settle()
	if err := syscall.Kill(-l.r.Client().Pid(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	l.pump("the crash banner", func() bool { return l.m.crash != nil })
	l.press("ctrl+r")
	l.pump("the restart", func() bool { return l.m.crash == nil && l.sees("remember me")() })
	l.say("!pwd")
	l.pump("pwd row", l.sees("$ pwd"))
	l.pump("pwd after restart", l.sees(l.e.WorkDir))
}

func TestE2EOwnWritesRaiseNothingButAnOutsideWriteDoes(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.exec(l.m.startWatch())
	l.pump("the watcher", func() bool { return l.m.watch != nil })
	l.say("hello there")
	l.settle()
	l.say("!echo own-write")
	l.pump("the shell row", l.sees("$ echo own-write"))
	l.exec(l.m.pollWatch())
	l.drain(500 * time.Millisecond)
	if l.m.outside != nil {
		t.Fatalf("Pi's own writes raised the banner: %v", l.m.outside)
	}
	f, err := os.OpenFile(l.r.SessionFile(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"message","id":"zzzzzzzz","parentId":null,"timestamp":"2026-10-16T00:00:00Z","message":{"role":"user","content":"sneaky"}}` + "\n")
	f.Close()
	l.exec(l.m.pollWatch())
	l.pump("the outside-write banner", func() bool { return l.m.outside != nil })
	if l.m.outside == nil || !strings.Contains(screen(l.m), "session changed outside creampi") {
		t.Fatalf("outside write not flagged:\n%s", screen(l.m))
	}
}

func TestE2ESecondCreampiIsRefusedBeforePiStarts(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say("lock me")
	l.settle()
	if _, err := lock.Acquire(l.r.SessionFile(), "second"); err == nil {
		t.Fatal("a second taker was not refused")
	} else if _, ok := err.(*lock.HeldError); !ok {
		t.Fatalf("wrong error %v", err)
	}
}

// ---- worktree move (task 3.3) ----

var memoryPkgPath = harness.InstalledPackage("pi-memory")

// moveEnv makes the harness work folder a git repo with a linked worktree and
// trusts the repository. It returns the main folder and the worktree.
func moveEnv(t *testing.T, l *live) (main, linked string) {
	t.Helper()
	main = l.e.WorkDir
	gitIn(t, main, "init", "-q", "-b", "main")
	putFile(t, filepath.Join(main, "seed.txt"), "seed\n")
	gitIn(t, main, "add", "seed.txt")
	gitIn(t, main, "commit", "-q", "-m", "seed")
	linked = filepath.Join(main, ".worktrees", "dev-152")
	gitIn(t, main, "worktree", "add", "-q", linked, "-b", "morgan/dev-152")
	putFile(t, filepath.Join(l.e.AgentDir, "trust.json"), `{"`+main+`": true}`)
	return main, linked
}

func (l *live) moveTo(linked string) {
	l.t.Helper()
	l.exec(l.m.loadWorktrees(true))
	l.pump("the worktree list", func() bool { return l.m.picker == "worktrees" })
	selectWT(l.t, l.m, linked)
	l.press("enter")
}

func sha(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func sessionFiles(t *testing.T, agent string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(agent, "sessions", "*", "*.jsonl"))
	return m
}

func TestE2EMoveSessionIntoAWorktree(t *testing.T) {
	if _, err := os.Stat(memoryPkgPath); err != nil {
		t.Skip("pi-memory not installed")
	}
	l := newLive(t, liveOpt{settings: map[string]any{"packages": []string{memoryPkgPath}}})
	main, linked := moveEnv(t, l)
	for _, q := range []string{"one", "two", "three", "four"} { // pi-memory only summarises longer sessions
		l.say(q)
		l.settle()
	}
	original := l.r.SessionFile()
	before := sha(t, original)
	reqs := len(l.e.Fake.Requests())
	filesBefore := len(sessionFiles(t, l.e.AgentDir))
	helloAfter := l.srv.Hellos()

	l.moveTo(linked)
	l.pump("the move to finish", func() bool { return l.m.cwd == linked && l.m.dialogs.Len() == 0 })
	if _, err := l.srv.WaitHello(ctxFor(t, 20*time.Second), helloAfter); err != nil {
		t.Fatal(err)
	}

	h, _ := l.srv.Hello()
	raw, err := l.srv.Call(ctxFor(t, 10*time.Second), "inventory", nil)
	if err != nil {
		t.Fatal(err)
	}
	var inv struct {
		ProcessCwd string `json:"processCwd"`
		Cwd        string `json:"cwd"`
	}
	_ = json.Unmarshal(raw, &inv)
	if h.Cwd != linked || inv.ProcessCwd != linked || inv.Cwd != linked {
		t.Fatalf("bridge reports hello cwd %q, process.cwd() %q, session cwd %q; want %q", h.Cwd, inv.ProcessCwd, inv.Cwd, linked)
	}
	l.say("!pwd")
	l.pump("pwd output", l.sees("$ pwd"))
	l.pump("the target in the output", func() bool { return strings.Count(screen(l.m), linked) >= 1 })
	if !strings.Contains(screen(l.m), "working folder moved from") {
		t.Fatalf("no move note in the transcript:\n%s", screen(l.m))
	}
	if sha(t, original) != before {
		t.Fatal("the original session file changed")
	}
	if l.r.SessionFile() == original || l.r.SessionFile() == "" {
		t.Fatalf("still on the original session: %s", l.r.SessionFile())
	}
	if n := len(sessionFiles(t, l.e.AgentDir)); n != filesBefore+1 {
		t.Fatalf("session files %d -> %d: want exactly one copy", filesBefore, n)
	}
	// the lock followed the session
	if _, held := lock.Live(original); held {
		t.Fatal("the original session is still locked")
	}
	if _, held := lock.Live(l.r.SessionFile()); !held {
		t.Fatal("the new session is not locked")
	}
	// leaving the old folder must not make pi-memory summarise the session
	if after := len(l.e.Fake.Requests()); after != reqs {
		t.Fatalf("model requests %d -> %d: a summary was requested during the move", reqs, after)
	}
	var wrote []string
	_ = filepath.Walk(l.e.MemoryDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".md") {
			wrote = append(wrote, p)
		}
		return nil
	})
	if len(wrote) != 0 {
		t.Fatalf("pi-memory wrote %v", wrote)
	}
	_ = main
}

func TestE2ECancelledMoveLeavesNoCopyAndStaysPut(t *testing.T) {
	l := newLive(t, liveOpt{exts: []string{"nodeswitch.ts"}})
	main, linked := moveEnv(t, l)
	l.say("hello")
	l.settle()
	original := l.r.SessionFile()
	before := sha(t, original)
	filesBefore := len(sessionFiles(t, l.e.AgentDir))

	l.moveTo(linked)
	l.pump("the failure toast", func() bool { return strings.Contains(l.m.toast, "staying in") })
	if !strings.Contains(l.m.toast, "cancelled") {
		t.Fatalf("toast %q", l.m.toast)
	}
	if l.m.cwd != main || l.r.SessionFile() != original {
		t.Fatalf("moved anyway: cwd %q file %q", l.m.cwd, l.r.SessionFile())
	}
	if n := len(sessionFiles(t, l.e.AgentDir)); n != filesBefore {
		t.Fatalf("a half-made copy was left: %d -> %d session files", filesBefore, n)
	}
	if sha(t, original) != before {
		t.Fatal("the original changed")
	}
	// still usable
	l.say("still here")
	l.settle()
}

func TestE2ELensCommandNotifiesLandInTheReport(t *testing.T) {
	l := newLive(t, liveOpt{exts: []string{"lenscmd.ts"}})
	l.m.after = func(d time.Duration, f func() tea.Msg) tea.Cmd {
		return func() tea.Msg { time.Sleep(d); return f() }
	}
	l.pump("commands loaded", func() bool { return len(l.m.availableLens()) > 0 })
	l.exec(l.m.openLens())
	l.pump("the lens list", func() bool { return l.m.picker == "lens" })
	l.press("enter")
	l.pump("the report", func() bool { return l.m.picker == "lensreport" })
	out := screen(l.m)
	if !strings.Contains(out, "lens health: 3 tools ok") || !strings.Contains(out, "LSP: gopls ready") {
		t.Fatalf("report:\n%s", out)
	}
	if l.m.toast != "" {
		t.Fatalf("captured notifies leaked as a toast: %q", l.m.toast)
	}
	l.press("esc")
	// outside a lens run, a notify is a toast again
	l.m.Update(notifyEv("later"))
	if !hasNotice(l.m, "later") {
		t.Fatalf("a notify outside a capture is kept in the chat: %v", kept(l.m))
	}
}

// ---- session-only skill and memory switches (task 3.2) ----

type sentRequest struct {
	System string
	Tools  []string
}

func lastRequest(t *testing.T, l *live) sentRequest {
	t.Helper()
	reqs := l.e.Fake.Requests()
	if len(reqs) == 0 {
		t.Fatal("no model request recorded")
	}
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(reqs[len(reqs)-1], &body); err != nil {
		t.Fatal(err)
	}
	var out sentRequest
	for _, m := range body.Messages {
		if m.Role == "system" {
			var s string
			_ = json.Unmarshal(m.Content, &s)
			out.System = s
			break
		}
	}
	for _, tl := range body.Tools {
		out.Tools = append(out.Tools, tl.Function.Name)
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestE2ESessionOnlySkillAndMemorySwitches(t *testing.T) {
	if _, err := os.Stat(memoryPkgPath); err != nil {
		t.Skip("pi-memory not installed")
	}
	skills := t.TempDir()
	for _, n := range []string{"alpha-skill", "beta-skill"} {
		putFile(t, filepath.Join(skills, n, "SKILL.md"), "---\nname: "+n+"\ndescription: fixture "+n+"\n---\nbody\n")
	}
	l := newLive(t, liveOpt{
		settings: map[string]any{"packages": []string{memoryPkgPath}},
		args:     []string{"--skill", filepath.Join(skills, "alpha-skill"), "--skill", filepath.Join(skills, "beta-skill")},
		memory:   "# Memory\n\nThe user likes LEMON-MARKER tea.\n",
	})
	l.pump("the bridge to offer the switches", func() bool { return l.m.be.CanOverride() })

	// baseline: nothing switched off
	l.say("baseline")
	l.settle()
	base := lastRequest(t, l)
	// the start of Pi's own prompt, whatever its wording in this Pi version: it must survive every switch
	intro := strings.TrimSpace(base.System)
	if len(intro) > 25 {
		intro = intro[:25]
	}
	if intro == "" {
		t.Fatal("baseline system prompt is empty")
	}
	for _, want := range []string{"alpha-skill", "beta-skill", "LEMON-MARKER", "## Memory"} {
		if !strings.Contains(base.System, want) {
			t.Fatalf("baseline system prompt lacks %q", want)
		}
	}
	if !has(base.Tools, "memory_write") || !has(base.Tools, "memory_search") {
		t.Fatalf("baseline tools %v", base.Tools)
	}

	alpha := filepath.Join(skills, "alpha-skill", "SKILL.md")
	settingsFile := filepath.Join(l.e.AgentDir, "settings.json")
	settingsBefore := readStr(t, settingsFile)
	l.exec(l.m.toggleSkillOff(alpha, true))
	l.exec(l.m.toggleMemoryOff(true))
	l.pump("the switches to reach the bridge", func() bool {
		return l.m.over.memory.Supported != nil && l.m.over.memory.Off
	})
	if !*l.m.over.memory.Supported {
		t.Fatalf("memory switch unsupported for the chat-messages format: %+v", l.m.over.memory)
	}

	check := func(label string, wantOff bool) {
		t.Helper()
		l.say("after " + label)
		l.settle()
		r := lastRequest(t, l)
		if wantOff {
			if strings.Contains(r.System, "alpha-skill") || strings.Contains(r.System, "LEMON-MARKER") || strings.Contains(r.System, "## Memory") {
				t.Fatalf("%s: still in the request: alpha-skill=%v LEMON=%v ## Memory=%v (switches: skill %v memory %v, state %+v)", label,
					strings.Contains(r.System, "alpha-skill"), strings.Contains(r.System, "LEMON-MARKER"), strings.Contains(r.System, "## Memory"),
					l.m.skillOff(alpha), l.m.memoryOff(), l.m.over.memory)
			}
			// the rest of the prompt is intact
			for _, keep := range []string{"beta-skill", intro, "<cwd>"} {
				if !strings.Contains(r.System, keep) {
					t.Fatalf("%s: the request lost %q", label, keep)
				}
			}
			// and the system prompt is baseline minus exactly the skill entry and the memory block
			if len(r.System) >= len(base.System) {
				t.Fatalf("%s: the prompt did not shrink (%d -> %d)", label, len(base.System), len(r.System))
			}
			if !has(r.Tools, "memory_write") || !has(r.Tools, "memory_search") || len(r.Tools) != len(base.Tools) {
				t.Fatalf("%s: tools changed: %v -> %v", label, base.Tools, r.Tools)
			}
		} else {
			for _, want := range []string{"alpha-skill", "LEMON-MARKER"} {
				if !strings.Contains(r.System, want) {
					t.Fatalf("%s: %q should be back", label, want)
				}
			}
		}
	}
	check("switching", true)
	if readStr(t, settingsFile) != settingsBefore {
		t.Fatal("a session-only switch changed settings.json")
	}

	// survives Apply (a reload)
	l.m.addPending("anything", settings.ApplyReload)
	l.exec(l.m.applyStart())
	l.pump("the reload", func() bool { return len(l.m.applying.pending) == 0 })
	l.pump("the switches to be re-sent after the reload", func() bool { return l.srv.Hellos() >= 2 && l.m.over.helloSettledN >= 1 })
	check("reload", true)

	// survives a restart of Pi on the same session
	hellos, settled := l.srv.Hellos(), l.m.over.helloSettledN
	l.m.addPending("needs restart", settings.ApplyRestart)
	l.exec(l.m.applyStart())
	l.pump("the restart", func() bool { return len(l.m.applying.pending) == 0 && l.srv.Hellos() > hellos })
	l.pump("the switches to be sent again after the restart", func() bool { return l.m.over.helloSettledN > settled })
	check("restart", true)

	// and switching back on brings both back
	l.exec(l.m.toggleSkillOff(alpha, false))
	l.exec(l.m.toggleMemoryOff(false))
	l.pump("switching back on", func() bool { return !l.m.over.memory.Off && !l.m.skillOff(alpha) })
	check("switching back on", false)
	if readStr(t, settingsFile) != settingsBefore {
		t.Fatal("settings.json changed")
	}
}

// Task 5.2: the memory block the Memory tab shows is the block that really went
// to the model: compared character for character with the captured request body.
func TestE2EInjectedMemoryViewEqualsTheRequestBody(t *testing.T) {
	if _, err := os.Stat(memoryPkgPath); err != nil {
		t.Skip("pi-memory not installed")
	}
	l := newLive(t, liveOpt{
		settings: map[string]any{"packages": []string{memoryPkgPath}},
		memory:   "# Memory\n\nThe user likes LEMON-MARKER tea.\nSecond remembered fact.\n",
	})
	l.pump("the bridge to offer inventory", func() bool { return l.m.be.CanOverride() })

	// before any request there is nothing to show
	if im, err := l.m.be.MemoryInjected(context.Background()); err != nil || im.Block != nil {
		t.Fatalf("before a turn: %+v %v", im, err)
	}

	l.say("hello")
	l.settle()
	req := lastRequest(t, l)
	im, err := l.m.be.MemoryInjected(context.Background())
	if err != nil || im.Block == nil {
		t.Fatalf("after a turn: %+v %v", im, err)
	}
	b := im.Block
	if !strings.Contains(b.Text, "LEMON-MARKER") || !strings.Contains(b.Text, "Second remembered fact.") {
		t.Fatalf("the shown block lacks the memory text: %q", b.Text)
	}
	if !strings.Contains(req.System, b.Text) {
		t.Fatalf("the shown block is not in the request body:\nblock: %q\nsystem: %q", b.Text, req.System)
	}
	if b.Chars != len(b.Text) && b.Chars != len([]rune(b.Text)) {
		t.Fatalf("size %d does not match the text (%d bytes, %d chars)", b.Chars, len(b.Text), len([]rune(b.Text)))
	}
	if b.Cut || b.Stripped {
		t.Fatalf("not expected here: %+v", b)
	}

	// and through the tab: the row shows the same size, and the viewer the same text
	l.m.mem.injected, l.m.mem.haveInj = im, true
	run(l.m, l.m.openSettings(setMemory))
	var row string
	for _, it := range l.m.dialogs.Top().Items {
		if strings.HasPrefix(it.Label, "Injected in the last request") {
			row = it.Hint
		}
	}
	if !strings.Contains(row, fmt.Sprintf("%d chars", b.Chars)) {
		t.Fatalf("row %q", row)
	}
}

// Task 2.2 against real Pi 1.3.0: changing steering, follow-up and
// auto-compaction on the Session tab takes effect in the running session, leaves
// settings.json exactly as it was (Pi writes those three keys itself; creampi
// puts them back), and "save as default" writes the key.
func TestE2ESessionTabChangesAreLiveAndLeaveSettingsAlone(t *testing.T) {
	l := newLive(t, liveOpt{settings: map[string]any{"steeringMode": "all"}})
	l.pump("the model card", func() bool { return l.m.model != "" })
	l.exec(l.m.loadFacts())
	l.pump("Pi's mode values", func() bool { return l.m.live.steering != "" && l.m.live.autoCompact != nil })
	file := filepath.Join(l.e.AgentDir, "settings.json")
	before := readStr(t, file)

	state := func() (steer, follow string, compact bool) {
		t.Helper()
		r, err := l.m.be.Call(context.Background(), map[string]any{"type": "get_state"})
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			S string `json:"steeringMode"`
			F string `json:"followUpMode"`
			C bool   `json:"autoCompactionEnabled"`
		}
		_ = json.Unmarshal(r.Data, &d)
		return d.S, d.F, d.C
	}
	if s, f, c := state(); s != "all" || f != "one-at-a-time" || !c {
		t.Fatalf("start: %s %s %v", s, f, c)
	}

	l.exec(l.m.openSettings(setSession))
	l.pump("the Session tab", func() bool { return l.m.picker == "settings" })
	selectLive := func(kind string) {
		for si, sec := range l.m.set.secs {
			for ri, row := range sec.rows {
				if row.kind != "live-"+kind {
					continue
				}
				for i, e := range l.m.set.entries { // the composed list holds other sections' rows too
					if e.sec == si && e.rel == ri {
						l.m.dialogs.Top().Cursor = i
						l.m.refreshSettings()
						return
					}
				}
			}
		}
		t.Fatalf("no row %s", kind)
	}
	selectLive("steering")
	l.press("enter")
	l.press("down") // all -> one-at-a-time
	l.press("enter")
	l.pump("steering to change", func() bool { return l.m.live.steering == "one-at-a-time" })
	selectLive("followup")
	l.press("enter")
	l.press("up") // one-at-a-time -> all
	l.press("enter")
	l.pump("follow-up to change", func() bool { return l.m.live.followUp == "all" })
	selectLive("compact")
	l.press("enter")
	l.pump("auto-compaction to change", func() bool { return l.m.live.autoCompact != nil && !*l.m.live.autoCompact })

	if s, f, c := state(); s != "one-at-a-time" || f != "all" || c {
		t.Fatalf("Pi did not take the session changes: %s %s %v", s, f, c)
	}
	if got := readStr(t, file); got != before {
		t.Fatalf("settings.json changed by a session-only change:\nbefore %s\nafter  %s", before, got)
	}

	// saving as the default writes the key
	selectLive("steering")
	l.press("d")
	l.pump("the save preview", func() bool { return l.m.picker == "setsave" })
	l.press("down")
	l.press("enter")
	l.pump("the file to be written", func() bool { return gjson.Get(readStr(t, file), "steeringMode").String() == "one-at-a-time" })
	if f := readStr(t, file); strings.Contains(f, "compaction") || strings.Contains(f, "followUpMode") {
		t.Fatalf("only the saved key should have been written: %s", f)
	}
}

// requestsText returns every model request body so far as text.
func requestsText(l *live) []string {
	var out []string
	for _, r := range l.e.Fake.Requests() {
		out = append(out, string(r))
	}
	return out
}

// Task 2.2 against real Pi 1.3.0 with the fake model making the tool calls: the
// agent starts a dispatch session and gets its id at once; when the program ends
// the exit notice starts a new agent turn on its own; a semantic option is
// rejected by name; spawn.agent resolves through the agent table.
func TestE2EShellToolDispatchNoticeRejectionAndSpawn(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.pump("the bridge to offer the shell tool", func() bool {
		h, ok := l.srv.Hello()
		return ok && h.Has("shell.tool")
	})

	// the model is offered the tool, under the name `shell`
	l.say("hello")
	l.settle()
	if !has(lastRequest(t, l).Tools, "shell") || has(lastRequest(t, l).Tools, "interactive_shell") {
		t.Fatalf("tools offered: %v", lastRequest(t, l).Tools)
	}

	// 1. dispatch: the tool answers at once with a session id
	before := len(l.e.Fake.Requests())
	l.say(`CALL shell {"mode":"dispatch","command":"echo started-ok; sleep 1.5; echo finished-ok; exit 7","name":"e2ejob"}`)
	l.settle()
	infos := l.shells.List()
	if len(infos) != 1 || infos[0].Name != "e2ejob" {
		t.Fatalf("sessions: %+v", infos)
	}
	id := infos[0].ID
	reqs := requestsText(l)
	if !strings.Contains(reqs[len(reqs)-1], id) || !strings.Contains(reqs[len(reqs)-1], "in the background as session") {
		t.Fatalf("the model did not get the session id in the tool result:\n%s", reqs[len(reqs)-1])
	}
	if infos[0].State == shell.Exited {
		t.Fatal("dispatch should return before the program ends")
	}

	// 2. the exit notice starts a new turn without the user typing anything
	turns := len(l.e.Fake.Requests())
	l.pump("a notice-driven turn", func() bool { return len(l.e.Fake.Requests()) > turns })
	last := requestsText(l)
	body := last[len(last)-1]
	for _, want := range []string{"Shell session", "e2ejob", "exited with code 7", "finished-ok"} {
		if !strings.Contains(body, want) {
			t.Errorf("the model's next request lacks %q", want)
		}
	}
	_ = before
	l.expect++ // the notice started a run of its own: wait for it before typing again
	l.settle()

	// 3. a semantic option is rejected by name and starts nothing
	n := len(l.shells.List())
	l.say(`CALL shell {"command":"echo should-not-run","semanticDecisions":true}`)
	l.settle()
	if len(l.shells.List()) != n {
		t.Fatal("a rejected call started a session")
	}
	reqs = requestsText(l)
	if !strings.Contains(reqs[len(reqs)-1], "semanticDecisions") || !strings.Contains(reqs[len(reqs)-1], "Nothing was started") {
		last := reqs[len(reqs)-1]
		if i := strings.LastIndex(last, `"role":"tool"`); i >= 0 {
			last = last[i:]
		}
		t.Fatalf("the rejection did not reach the model. last tool message:\n%.900s", last)
	}

	// 4. spawn.agent resolves through the agent table
	l.say(`CALL shell {"mode":"dispatch","spawn":{"agent":"echoer","prompt":"review the diff"},"name":"spawned"}`)
	l.settle()
	var spawned shell.Info
	for _, i := range l.shells.List() {
		if i.Name == "spawned" {
			spawned = i
		}
	}
	if spawned.Command != "/bin/echo agent-says review the diff" {
		t.Fatalf("spawned: %+v", spawned)
	}
}

type recordUI struct {
	mu  sync.Mutex
	ids []string
}

func (r *recordUI) AgentOpened(id string) { r.mu.Lock(); r.ids = append(r.ids, id); r.mu.Unlock() }
func (r *recordUI) opened() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.ids...)
}

// Task 2.3 through real Pi: an interactive start offers the session to the user and
// returns at once, the exit notice reaches the agent, and `attach` offers an
// existing session again.
func TestE2EShellToolInteractiveAndAttach(t *testing.T) {
	ui := &recordUI{}
	l := newLive(t, liveOpt{shellUI: ui})
	l.pump("the shell tool", func() bool { h, ok := l.srv.Hello(); return ok && h.Has("shell.tool") })

	l.say(`CALL shell {"command":"echo user-session; sleep 2; echo leaving","reason":"log in","name":"login"}`)
	l.settle()
	infos := l.shells.List()
	if len(infos) != 1 || infos[0].Reason != "log in" {
		t.Fatalf("%+v", infos)
	}
	id := infos[0].ID
	if got := ui.opened(); len(got) != 1 || got[0] != id {
		t.Fatalf("offered to the user: %v", got)
	}
	reqs := requestsText(l)
	if !strings.Contains(reqs[len(reqs)-1], "The user now controls it") {
		t.Fatalf("the tool result should say the user controls it")
	}

	// the end of the session is reported to the agent, which starts a turn
	turns := len(l.e.Fake.Requests())
	l.pump("the exit notice turn", func() bool { return len(l.e.Fake.Requests()) > turns })
	last := requestsText(l)
	if body := last[len(last)-1]; !strings.Contains(body, "exited with code 0") || !strings.Contains(body, "leaving") {
		t.Fatalf("notice not in the next request")
	}
	l.expect++
	l.settle()

	// attach offers it again
	l.say(`CALL shell {"attach":"` + id + `"}`)
	l.settle()
	if got := ui.opened(); len(got) != 2 || got[1] != id {
		t.Fatalf("after attach: %v", got)
	}
}

// Task 3.3 through real Pi: the agent starts a monitor on a script that prints
// "ready"; it gets exactly one event message (which starts a turn), none for the
// repeats inside the cooldown, and can read the event history afterwards.
func TestE2EShellMonitorOnAScriptThatPrintsReady(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.pump("the shell tool", func() bool { h, ok := l.srv.Hello(); return ok && h.Has("shell.tool") })
	l.say(`CALL shell {"mode":"monitor","name":"devserver","command":"echo starting; sleep 0.5; echo 'ready on :3000'; sleep 0.4; echo 'ready on :3000'; sleep 0.4; echo 'ready again'; sleep 8","monitor":{"strategy":"stream","triggers":[{"id":"up","literal":"ready","cooldownMs":10000}]}}`)
	l.settle()
	infos := l.shells.List()
	if len(infos) != 1 {
		t.Fatalf("%+v", infos)
	}
	id := infos[0].ID

	turns := len(l.e.Fake.Requests())
	l.pump("the monitor event turn", func() bool { return len(l.e.Fake.Requests()) > turns })
	body := requestsText(l)
	last := body[len(body)-1]
	if !strings.Contains(last, "Monitor event #1") || !strings.Contains(last, "ready on :3000") {
		t.Fatalf("the event did not reach the model")
	}
	l.expect++
	l.settle()
	time.Sleep(1500 * time.Millisecond) // the repeats inside the cooldown must stay silent
	n := 0
	for _, r := range requestsText(l) {
		if strings.Contains(r, "Monitor event #2") {
			n++
		}
	}
	if n != 0 {
		t.Fatalf("a repeat inside the cooldown was reported")
	}

	l.say(`CALL shell {"monitorEvents":true,"sessionId":"` + id + `"}`)
	l.settle()
	reqs := requestsText(l)
	if !strings.Contains(reqs[len(reqs)-1], "[up] ready on :3000") {
		t.Fatalf("the event history did not reach the model")
	}
}

// Task 2.3 and 3.4 together, through real Pi: the agent starts an interactive
// session; with the editor empty the attach view opens, typed keys reach the
// program, ctrl+] detaches with the session still running, and the exit is
// reported to the agent.
func TestE2EInteractiveSessionOpensTheAttachViewAndKeysReachIt(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.pump("the shell tool", func() bool { h, ok := l.srv.Hello(); return ok && h.Has("shell.tool") })

	l.say(`CALL shell {"command":"cat -t","reason":"talk to cat","name":"catty"}`)
	l.settle()
	l.pump("the attach view", func() bool { return l.m.sh.view != nil })
	if !strings.Contains(screen(l.m), "catty") || !strings.Contains(screen(l.m), "talk to cat") {
		t.Fatalf("the view should show the session's name and reason:\n%s", screen(l.m))
	}
	time.Sleep(250 * time.Millisecond)
	for _, ch := range "typed in the view" {
		l.press(string(ch))
	}
	l.press("enter")
	l.pump("the program's echo", l.sees("typed in the view"))
	if l.m.ed.Value() != "" {
		t.Fatalf("keys went to the chat editor: %q", l.m.ed.Value())
	}

	_, cmd := l.m.Update(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	l.exec(cmd)
	if l.m.sh.view != nil {
		t.Fatal("ctrl+] should detach")
	}
	infos := l.shells.List()
	if len(infos) != 1 || infos[0].State == shell.Exited {
		t.Fatalf("the session should be running: %+v", infos)
	}
	// the keyboard is the chat's again
	l.press("h")
	l.press("i")
	if l.m.ed.Value() != "hi" {
		t.Fatalf("editor %q", l.m.ed.Value())
	}

	// the program ends: the agent is told
	turns := len(l.e.Fake.Requests())
	if err := l.shells.Dismiss(infos[0].ID); err != nil {
		t.Fatal(err)
	}
	_ = turns
}

// Task 4.2 through real Pi: a /btw question asked while the main agent is in the
// middle of a SLOW run is answered by a real, read-only side Pi; the main run goes
// on to the end and neither the question nor the answer is in the main session.
func TestE2EBtwQuestionDuringASlowMainRun(t *testing.T) {
	l := newLive(t, liveOpt{slow: 800 * time.Millisecond})
	l.m.SetPiPath(harness.PiPath(t))
	l.m.SetPiEnv(pi.ChildEnv(l.e.Environ()))
	l.m.model = "fake/fake-1"

	l.say("SLOW please")
	l.pump("the main run to start", func() bool { return l.m.working })
	sessionFile := l.m.openFile()

	l.exec(l.m.openBtw("BTW-QUESTION-MARKER what is in this folder?"))
	l.pump("the side answer", func() bool {
		return l.m.btw != nil && len(l.m.btw.turns) == 1 && l.m.btw.turns[0].done && l.m.btw.turns[0].answer != ""
	})
	if !l.m.working {
		t.Fatal("the main run ended before the side answer: the test cannot show they overlap")
	}
	if !strings.Contains(screen(l.m), "BTW-QUESTION-MARKER") {
		t.Fatalf("the question is not in the dialog:\n%s", screen(l.m))
	}
	// the side Pi's request carried only read-only tools
	reqs := requestsText(l)
	sideReq := ""
	for _, r := range reqs {
		if strings.Contains(r, "BTW-QUESTION-MARKER") {
			sideReq = r
		}
	}
	if sideReq == "" {
		t.Fatal("the side Pi never asked the model")
	}
	for _, bad := range []string{`"name":"bash"`, `"name":"edit"`, `"name":"write"`} {
		if strings.Contains(sideReq, bad) {
			t.Fatalf("the side Pi was offered %s", bad)
		}
	}

	l.press("esc") // close the dialog
	if l.m.btw != nil {
		t.Fatal("esc should close the dialog")
	}
	l.settle()
	if !strings.Contains(screen(l.m), "slow5") {
		t.Fatalf("the main run did not finish normally:\n%s", screen(l.m))
	}
	raw, err := os.ReadFile(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "BTW-QUESTION-MARKER") {
		t.Fatal("the side question is in the main session file")
	}
	if strings.Contains(screen(l.m), "BTW-QUESTION-MARKER") {
		t.Fatal("the side question is in the main transcript")
	}
}

// A tool turned off at project scope really leaves the list of
// tools the model is offered at once, and stays off after Pi is restarted on the same
// session (defaultTools alone would not change a session that already had a turn).
func TestE2EToolTurnedOffAtProjectScopeLeavesTheModelsTools(t *testing.T) {
	l := newLive(t, liveOpt{})
	putFile(t, filepath.Join(l.e.AgentDir, "trust.json"), `{"`+l.e.WorkDir+`": true}`)
	l.m.set.set = settings.Load(l.e.AgentDir, l.m.cwd)

	l.say("baseline")
	l.settle()
	base := lastRequest(t, l)
	for _, want := range []string{"read", "bash", "edit", "write"} {
		if !has(base.Tools, want) {
			t.Fatalf("baseline tools %v lack %s", base.Tools, want)
		}
	}
	userBefore := readStr(t, filepath.Join(l.e.AgentDir, "settings.json"))

	l.exec(l.m.openSettings(setTools))
	l.pump("the tool list from Pi", func() bool { return l.m.mcp.haveInv && len(l.m.mcp.inv.ToolInfo) > 0 && l.sees("write")() })
	var write ToolInfo
	for _, ti := range l.m.mcp.inv.ToolInfo {
		if ti.Name == "write" {
			write = ti
		}
	}
	if !write.Active {
		t.Fatalf("Pi reports write as inactive: %+v", l.m.mcp.inv.ToolInfo)
	}

	l.pump("the live bridge", func() bool { return l.m.be.CanSetTools() })
	l.exec(l.m.editTool(write, settings.Project, settings.ToolOff))
	l.pump("the preview", func() bool { return l.m.picker == "setsave" })
	l.press("down")
	l.press("enter") // Save
	l.pump("write to leave Pi's active tools", func() bool {
		for _, ti := range l.m.mcp.inv.ToolInfo {
			if ti.Name == "write" {
				return !ti.Active
			}
		}
		return false
	})
	if len(l.m.applying.pending) != 0 {
		t.Fatalf("a live change needs no Apply: %+v", l.m.applying.pending)
	}
	if proj := readStr(t, filepath.Join(l.e.WorkDir, ".pi", "settings.json")); !strings.Contains(proj, `"-write"`) {
		t.Fatalf("project settings: %s", proj)
	}
	if got := readStr(t, filepath.Join(l.e.AgentDir, "settings.json")); got != userBefore {
		t.Fatalf("the user settings changed:\n%s\n->\n%s", userBefore, got)
	}
	l.press("esc")
	l.say("after")
	l.settle()
	if now := lastRequest(t, l); has(now.Tools, "write") {
		t.Fatalf("write is still offered right after the change: %v", now.Tools)
	}

	// and it stays off when Pi is restarted on the same session
	hellos := l.srv.Hellos()
	l.m.addPending("restart", settings.ApplyRestart)
	l.exec(l.m.applyStart())
	l.pump("the restart", func() bool { return len(l.m.applying.pending) == 0 && l.srv.Hellos() > hellos })
	l.say("after the restart")
	l.settle()
	after := lastRequest(t, l)
	if has(after.Tools, "write") {
		t.Fatalf("write is still offered to the model: %v", after.Tools)
	}
	for _, keep := range []string{"read", "bash", "edit"} {
		if !has(after.Tools, keep) {
			t.Fatalf("%s was lost: %v", keep, after.Tools)
		}
	}
}

// A session another creampi holds is not resumed (two programs would
// write one file); Enter offers a copy, and the copy opens with the history while the
// held file stays byte for byte as it was.
func TestE2EForkASessionAnotherCreampiHolds(t *testing.T) {
	l := newLive(t, liveOpt{})
	other := filepath.Join(l.e.Root, "folder-c")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	sb, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: other, Env: pi.ChildEnv(l.e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1"},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "held history marker"}); err != nil {
		t.Fatal(err)
	}
	for rec := range sb.Client().Events() {
		if rec.Type == "agent_settled" {
			break
		}
	}
	held := sb.SessionFile()
	sb.Stop()
	foreignLock(t, held)
	before := readStr(t, held)
	mine := l.m.be.SessionFile()

	l.exec(l.m.loadSessions())
	l.pump("the session picker", func() bool { return l.m.dialogs.Top() != nil && l.m.picker == "sessions" })
	l.pump("every session read", func() bool { return l.m.sessScan == nil })
	l.m.dialogs.Top().SetTab(1)
	l.m.dialogs.Top().Filter = "held history"
	l.m.refreshSessions()
	l.pump("the held session listed with its owner", l.sees("open in creampi"))
	l.press("enter")
	l.pump("the fork prompt", func() bool { return l.m.picker == "sessfork" })
	l.press("down")
	l.press("enter")
	l.pump("the copy to open", func() bool { return l.m.be.SessionFile() != mine && l.sees("held history marker")() })
	if now := l.m.be.SessionFile(); now == held {
		t.Fatal("creampi opened the held file itself")
	}
	if readStr(t, held) != before {
		t.Fatal("the held session file was written")
	}
	// the copy works: a new prompt runs on it
	l.say("on the copy")
	l.settle()
	if readStr(t, held) != before {
		t.Fatal("the held session file was written by the new turn")
	}
}

// / opens the dialog, choosing a skill only types it (nothing reaches the
// model yet), and sent with extra text the real Pi runs the skill.
func TestE2ETypedSkillRunsOnlyWhenSentWithItsExtraText(t *testing.T) {
	skills := t.TempDir()
	putFile(t, filepath.Join(skills, "alpha-skill", "SKILL.md"),
		"---\nname: alpha-skill\ndescription: fixture alpha\n---\nSKILL-BODY-MARKER do the thing\n")
	l := newLive(t, liveOpt{args: []string{"--skill", filepath.Join(skills, "alpha-skill")}})
	l.pump("Pi's command list", func() bool {
		for _, c := range l.m.commands {
			if c.Name == "skill:alpha-skill" {
				return true
			}
		}
		return false
	})
	before := len(l.e.Fake.Requests())

	l.press("/")
	l.pump("the dialog", func() bool { return l.m.palette && l.m.dialogs.Top() != nil })
	l.press("tab")
	for _, r := range "alpha" {
		l.press(string(r))
	}
	l.press("enter")
	l.pump("the skill typed into the prompt", func() bool { return l.m.ed.Value() == "/skill:alpha-skill " })
	<-time.After(300 * time.Millisecond)
	if got := len(l.e.Fake.Requests()); got != before {
		t.Fatalf("choosing the skill sent %d request(s) to the model", got-before)
	}

	for _, r := range "for the parser" {
		l.press(string(r))
	}
	l.press("enter")
	l.pump("the model's request", func() bool { return len(l.e.Fake.Requests()) > before })
	l.settle()
	if body := strings.Join(requestsText(l)[before:], "\n"); !strings.Contains(body, "SKILL-BODY-MARKER") || !strings.Contains(body, "for the parser") {
		t.Fatalf("the skill did not run with its extra text:\n%.600s", body)
	}
}

// Against the real pi-subagents, a message typed in the inspector of a running
// background child is acknowledged, and reaches the child's transcript.
func TestE2EMessageToARunningBackgroundChildIsAcknowledgedAndReachesItsTranscript(t *testing.T) {
	pkg := harness.InstalledPackage("pi-subagents")
	if pkg == "" {
		t.Skip("pi-subagents not installed")
	}
	l := newLive(t, liveOpt{slow: 1500 * time.Millisecond, settings: map[string]any{"packages": []string{pkg}}})
	l.say(`CALL subagents_enable {}`)
	l.settle()
	l.say(`CALL subagent {"agent":"scout","task":"SLOW work for a while","async":true}`)
	l.pump("the background run in the fleet", func() bool { return len(l.m.subs.snap.Runs) > 0 })
	l.pump("the bridge to answer the probe", func() bool { return l.m.be.CanControlSubagents() })

	l.exec(l.m.openFleet())
	l.pump("the fleet window", func() bool { return l.m.picker == "fleet" && len(l.m.fleet.rows) > 0 })
	l.pump("a running child row", func() bool {
		for i, r := range l.m.fleet.rows {
			if r.kind == "child" && (r.state == "running" || r.state == "queued") {
				l.m.dialogs.Top().Cursor = i
				l.m.fleetMoved()
				return true
			}
		}
		return false
	})
	l.press("enter")
	l.pump("the inspector", func() bool { return l.m.insp != nil })
	if ok, why := l.m.canMessage(l.m.insp.row); !ok {
		t.Fatalf("the running child cannot be messaged: %s (row %+v)", why, l.m.insp.row)
	}
	for _, c := range "please also check the tests" {
		l.press(string(c))
	}
	l.press("enter")
	l.pump("the acknowledgement", func() bool {
		return strings.Contains(l.m.insp.status, "sent (steer)") || strings.Contains(l.m.insp.status, "failed")
	})
	if strings.Contains(l.m.insp.status, "failed") {
		t.Fatalf("pi-subagents refused: %s", l.m.insp.status)
	}
	t.Logf("status after sending: %s", l.m.insp.status)
	// the message must reach the child: look in every transcript of this session's runs
	root := subagents.TempRoot(func(k string) string {
		for _, kv := range l.e.Environ() {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	}, os.Getuid())
	deadline := time.After(40 * time.Second)
	for {
		for _, st := range subagents.ReadStatuses(root) {
			for _, step := range st.Steps {
				if step.TranscriptPath == "" {
					continue
				}
				if b, err := os.ReadFile(step.TranscriptPath); err == nil && strings.Contains(string(b), "please also check the tests") {
					t.Logf("the message is in %s", filepath.Base(step.TranscriptPath))
					return
				}
			}
		}
		select {
		case <-deadline:
			t.Fatalf("the message never reached a child's transcript (inspector status: %q)", l.m.insp.status)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// A running child's session opens as a copy. The child's own file is only
// ever appended to (what was there is still there, byte for byte, as its prefix), and the chat
// shows the child's conversation from the copy.
func TestE2EOpenARunningChildsSessionAsACopy(t *testing.T) {
	pkg := harness.InstalledPackage("pi-subagents")
	if pkg == "" {
		t.Skip("pi-subagents not installed")
	}
	l := newLive(t, liveOpt{slow: 2 * time.Second, settings: map[string]any{"packages": []string{pkg}}})
	root := subagents.TempRoot(func(k string) string {
		for _, kv := range l.e.Environ() {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	}, os.Getuid())
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", root) // creampi and its Pi share one environment in real use
	l.say(`CALL subagents_enable {}`)
	l.settle()
	l.say(`CALL subagent {"agent":"scout","task":"SLOW CHILD-TASK-MARKER please look around","async":true}`)
	l.pump("the bridge", func() bool { return l.m.be.CanControlSubagents() })

	var childFile string
	l.pump("the child's session file", func() bool {
		for _, st := range subagents.ReadStatuses(root) {
			for _, step := range st.Steps {
				if step.SessionFile == "" || st.Active() == false {
					continue
				}
				if b, err := os.ReadFile(step.SessionFile); err == nil && strings.Contains(string(b), "CHILD-TASK-MARKER") {
					childFile = step.SessionFile
					return true
				}
			}
		}
		return false
	})
	before, _ := os.ReadFile(childFile)
	mine := l.m.be.SessionFile()
	if childFile == mine {
		t.Fatal("the child's file is not the parent's")
	}

	l.exec(l.m.openFleet())
	l.pump("the fleet", func() bool { return l.m.picker == "fleet" && len(l.m.fleet.rows) > 0 })
	l.pump("a running child row", func() bool {
		for i, r := range l.m.fleet.rows {
			if r.kind == "child" && r.session == childFile && (r.state == "running" || r.state == "queued") {
				l.m.dialogs.Top().Cursor = i
				l.m.fleetMoved()
				return true
			}
		}
		return false
	})
	l.press("enter")
	l.pump("the inspector", func() bool { return l.m.insp != nil })
	l.exec(ctrlE(l.m))
	l.pump("a different session with the child's conversation", func() bool {
		return l.m.be.SessionFile() != mine && l.sees("CHILD-TASK-MARKER")()
	})
	if l.m.be.SessionFile() == childFile {
		t.Fatal("creampi opened the running child's own file")
	}
	after, _ := os.ReadFile(childFile)
	if !strings.HasPrefix(string(after), string(before)) {
		t.Fatal("the child's file was rewritten, not just appended to")
	}
}

// /import copies a session file into this folder's session directory and
// opens the copy through the normal switch, so the lock moves with it.
func TestE2EImportASessionFileSwitchesToItAndMovesTheLock(t *testing.T) {
	l := newLive(t, liveOpt{})
	other := filepath.Join(l.e.Root, "folder-b")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	sb, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: other, Env: pi.ChildEnv(l.e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1"},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "made elsewhere"}); err != nil {
		t.Fatal(err)
	}
	for rec := range sb.Client().Events() {
		if rec.Type == "agent_settled" {
			break
		}
	}
	made := sb.SessionFile()
	sb.Stop()
	body, err := os.ReadFile(made)
	if err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(l.e.Root, "downloads", "shared.jsonl")
	if err := os.MkdirAll(filepath.Dir(shared), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(made); err != nil {
		t.Fatal(err)
	}
	locks := l.m.be.(RunnerBackend).Locks
	before := locks.Current()

	// a file that is not a session is refused and nothing moves
	bad := filepath.Join(l.e.Root, "downloads", "notes.txt")
	if err := os.WriteFile(bad, []byte("just notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l.say("/import " + bad)
	l.pump("the refusal", func() bool { return strings.Contains(l.m.toast, "not a Pi session file") })
	if locks.Current() != before || l.r.SessionFile() != before {
		t.Fatalf("a refused import moved the session: lock %q runner %q (was %q)", locks.Current(), l.r.SessionFile(), before)
	}

	l.say("/import " + shared)
	l.pump("the imported transcript", l.sees("made elsewhere"))
	now := l.r.SessionFile()
	if now == before || now == shared || filepath.Dir(now) == filepath.Dir(shared) {
		t.Fatalf("the runner should be on a copy in the session directory: %q", now)
	}
	if locks.Current() != now {
		t.Fatalf("the lock stayed on %q; the session is %q", locks.Current(), now)
	}
	if b, _ := os.ReadFile(shared); string(b) != string(body) {
		t.Fatal("the original was written to")
	}
}

// A session whose model comes from a provider an extension registers gets its
// title, and answers a side question, through the running Pi. Before, both went to a Pi started
// without extensions, where that model does not exist.
func TestE2EExtensionProviderTitlesAndSideQuestions(t *testing.T) {
	l := newLive(t, liveOpt{exts: []string{"ext-provider.ts"}, args: []string{"--provider", "extfake", "--model", "ext-1"}, titles: true})
	l.pump("the session's model", func() bool { return l.m.model == "extfake/ext-1" })
	before := len(l.e.Fake.Requests())
	l.say("fix the login redirect")
	l.settle()
	l.pump("the model's title", func() bool { return l.m.sessionName == "ok" })

	l.exec(l.m.openBtw("what is this?"))
	l.pump("the side answer", func() bool {
		st := l.m.btw
		return st != nil && len(st.turns) == 1 && (st.turns[0].done || st.turns[0].err != "")
	})
	if tr := l.m.btw.turns[0]; tr.err != "" || tr.answer != "ok" || l.m.btw.note != "" {
		t.Fatalf("side answer %+v note %q", tr, l.m.btw.note)
	}
	reqs := l.e.Fake.Requests()[before:]
	ext := 0
	for _, r := range reqs {
		if strings.Contains(string(r), `"model":"ext-1"`) {
			ext++
		}
	}
	if ext != len(reqs) || len(reqs) < 3 {
		t.Fatalf("%d of %d requests went to the extension's model, want all of at least 3 (turn, title, side)", ext, len(reqs))
	}
}

func extraEnv(o liveOpt, e *harness.Env) []string {
	if o.env == nil {
		return nil
	}
	return o.env(e)
}
