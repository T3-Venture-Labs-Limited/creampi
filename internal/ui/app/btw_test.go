package app

import (
	"context"
	"errors"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// fakeSide answers questions from a script, streaming word by word.
type fakeSide struct {
	mu      sync.Mutex
	asked   []string
	closed  bool
	release chan struct{} // when set, an answer waits for it before it finishes
	answers map[string]string
}

func (f *fakeSide) Ask(_ context.Context, q string) (<-chan btw.Update, error) {
	f.mu.Lock()
	f.asked = append(f.asked, q)
	f.mu.Unlock()
	ans := f.answers[q]
	if ans == "" {
		ans = "The RPC framer lives in **internal/rpc/client.go**."
	}
	ch := make(chan btw.Update, 32)
	go func() {
		defer close(ch)
		words := strings.Fields(ans)
		for i := range words {
			ch <- btw.Update{Text: strings.Join(words[:i+1], " ")}
		}
		if f.release != nil {
			<-f.release
		}
		ch <- btw.Update{Text: ans, Done: true}
	}()
	return ch, nil
}

func (f *fakeSide) Close() { f.mu.Lock(); f.closed = true; f.mu.Unlock() }
func (f *fakeSide) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func btwModel(t *testing.T, f *fakeSide) (*Model, *fakeBackend) {
	t.Helper()
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(120, 40)
	m.model = "fake/fake-1"
	var opts []btw.Options
	_ = opts
	m.SetBtwStarter(func(btw.Options) (side, error) { return f, nil })
	return m, be
}

// pump runs a command and feeds its message back, until nothing is left to wait for.
func pumpBtw(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	for i := 0; cmd != nil && i < 200; i++ {
		done := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { done <- c() }(cmd)
		select {
		case msg := <-done:
			if msg == nil {
				return
			}
			_, cmd = m.Update(msg)
		case <-time.After(5 * time.Second):
			t.Fatal("a btw command never answered")
		}
	}
}

func TestBtwWithAQuestionStreamsAnAnswerAndLeavesTheMainRunAlone(t *testing.T) {
	f := &fakeSide{}
	m, be := btwModel(t, f)
	// the main agent is busy
	m.Update(ev("agent_start", `{}`))
	m.working = true
	callsBefore := len(be.calls)
	cmd := m.openBtw("what file holds the RPC framer?")
	if m.btw == nil {
		t.Fatal("the dialog should open")
	}
	pumpBtw(t, m, cmd)
	out := screen(m)
	for _, want := range []string{"btw", "side question", "what file holds the RPC framer?", "internal/rpc/client.go"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if !m.working {
		t.Fatal("the main run was disturbed")
	}
	for _, c := range be.calls[callsBefore:] {
		if c["type"] != "get_messages" {
			t.Errorf("the dialog sent %v to the main Pi: it may only read the conversation", c["type"])
		}
	}
	if len(f.asked) != 1 {
		t.Fatalf("asked %v", f.asked)
	}
}

func TestBtwDialogOwnsTheKeyboardAndFollowUpsStayInTheSameSidePi(t *testing.T) {
	f := &fakeSide{answers: map[string]string{"first?": "answer one", "and then?": "answer two"}}
	m, _ := btwModel(t, f)
	pumpBtw(t, m, m.openBtw(""))
	if m.btw.side == nil {
		t.Fatal("not started")
	}
	typeText(m, "first?")
	if m.ed.Value() != "" {
		t.Fatalf("typing went to the chat editor: %q", m.ed.Value())
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pumpBtw(t, m, cmd)
	typeText(m, "and then?")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pumpBtw(t, m, cmd)
	out := screen(m)
	for _, want := range []string{"first?", "answer one", "and then?", "answer two"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Join(f.asked, "|") != "first?|and then?" {
		t.Fatalf("both questions go to the same side Pi: %v", f.asked)
	}
}

func TestBtwAskingWhileAnAnswerIsRunningIsRefused(t *testing.T) {
	f := &fakeSide{release: make(chan struct{})}
	m, _ := btwModel(t, f)
	cmd := m.openBtw("slow one")
	go func() { time.Sleep(300 * time.Millisecond); close(f.release) }()
	// before it finishes, a second question is refused
	startedMsg := cmd()
	_, next := m.Update(startedMsg)
	typeText(m, "impatient")
	_, again := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if again != nil {
		pumpBtw(t, m, again)
	}
	if !strings.Contains(m.toast, "wait for the answer") {
		t.Fatalf("toast %q", m.toast)
	}
	pumpBtw(t, m, next)
	if len(f.asked) != 1 {
		t.Fatalf("%v", f.asked)
	}
}

func TestBtwInsertAppendsTheAnswerToTheEditorAndCloses(t *testing.T) {
	f := &fakeSide{answers: map[string]string{"q": "use the framer in client.go"}}
	m, _ := btwModel(t, f)
	m.ed.SetValue("my draft")
	pumpBtw(t, m, m.openBtw("q"))
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // focus the answer
	typeText(m, "i")
	if m.btw != nil || !f.isClosedSoon() {
		t.Fatalf("insert should close the dialog and end the side Pi (btw=%v)", m.btw != nil)
	}
	if m.ed.Value() != "my draft\nuse the framer in client.go" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func (f *fakeSide) isClosedSoon() bool {
	for i := 0; i < 100; i++ {
		if f.isClosed() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestBtwCopyAndCloseEndsTheSidePi(t *testing.T) {
	f := &fakeSide{answers: map[string]string{"q": "copy me"}}
	m, _ := btwModel(t, f)
	var copied []string
	m.copier = clipRecorder(&copied)
	pumpBtw(t, m, m.openBtw("q"))
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	pumpBtw(t, m, cmd)
	if len(copied) != 1 || copied[0] != "copy me" {
		t.Fatalf("copied %v", copied)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.btw != nil || !f.isClosedSoon() {
		t.Fatal("esc should close the dialog and the side Pi")
	}
	// the keyboard is the chat's again
	typeText(m, "hi")
	if m.ed.Value() != "hi" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func TestBtwClosedWhileStartingEndsTheLateSidePi(t *testing.T) {
	f := &fakeSide{}
	m, _ := btwModel(t, f)
	cmd := m.openBtw("q")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) // closed before the side Pi is up
	pumpBtw(t, m, cmd)
	if !f.isClosedSoon() {
		t.Fatal("a side Pi that finished starting after the dialog closed must be ended")
	}
	if m.btw != nil {
		t.Fatal("dialog should stay closed")
	}
}

func TestBtwStartFailureIsShownInTheDialog(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.SetBtwStarter(func(btw.Options) (side, error) { return nil, context.DeadlineExceeded })
	pumpBtw(t, m, m.openBtw("q"))
	if !strings.Contains(screen(m), "could not start the side Pi") {
		t.Fatalf("%s", screen(m))
	}
}

func TestBtwKeysCommandAndPalette(t *testing.T) {
	f := &fakeSide{}
	m, _ := btwModel(t, f)
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if m.btw == nil {
		t.Fatal("alt+b opens the dialog")
	}
	m.closeBtw()
	cmd, ok := m.runLocal("btw", "what is this?")
	if !ok || m.btw == nil || m.btw.pending != "what is this?" {
		t.Fatalf("/btw <question>: ok=%v", ok)
	}
	pumpBtw(t, m, cmd)
	if len(f.asked) != 1 || f.asked[0] != "what is this?" {
		t.Fatalf("%v", f.asked)
	}
	found := false
	for _, e := range localActions() {
		found = found || e.action == "btw"
	}
	if !found {
		t.Fatal("palette entry missing")
	}
}

func TestBtwDialogGolden(t *testing.T) {
	// the usual case: the running Pi answers through the companion, so there is no note
	m, be := btwModel(t, &fakeSide{})
	m.SetBtwStarter(func(btw.Options) (side, error) { t.Fatal("no separate Pi with the companion"); return nil, nil })
	be.complete = func(_ context.Context, _ bridge.ModelCall, onText func(string)) (string, error) {
		ans := "It is in `internal/rpc/client.go`.\n\n- `readStdout` splits lines\n- `pump` coalesces deltas"
		onText(ans[:10])
		return ans, nil
	}
	m.Resize(100, 30)
	m.list.Append(chat.NewUser("u0", "hello")) // no landing screen behind the dialog
	pumpBtw(t, m, m.openBtw("what file holds the RPC framer?"))
	golden.RequireEqual(t, []byte(screen(m)))
}

func clipRecorder(into *[]string) clip.Copier {
	return clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { *into = append(*into, in); return nil },
	}
}

// With the companion the running Pi answers, with Pi's read-only tools and the conversation
// so far; a follow-up carries the earlier question and answer.
func TestBtwAsksTheRunningPiWithReadOnlyToolsAndTheConversation(t *testing.T) {
	m, be := btwModel(t, &fakeSide{})
	m.SetBtwStarter(func(btw.Options) (side, error) { t.Fatal("no separate Pi with the companion"); return nil, nil })
	be.respond = func(cmd map[string]any) (rpc.Response, error) {
		if cmd["type"] == "get_messages" {
			return rpc.Response{Data: []byte(`{"messages":[{"role":"user","content":"we are fixing the login loop"}]}`)}, nil
		}
		return rpc.Response{}, nil
	}
	var calls []bridge.ModelCall
	be.complete = func(_ context.Context, call bridge.ModelCall, onText func(string)) (string, error) {
		calls = append(calls, call)
		onText("partial")
		return "answer " + call.Messages[len(call.Messages)-1].Text, nil
	}
	pumpBtw(t, m, m.openBtw("first?"))
	pumpBtw(t, m, m.btwAsk("second?"))
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[1]
	if !c.Tools || c.Model != "fake/fake-1" || !strings.Contains(c.System, "we are fixing the login loop") {
		t.Fatalf("call %+v", c)
	}
	var got []string
	for _, msg := range c.Messages {
		got = append(got, msg.Role+":"+msg.Text)
	}
	if strings.Join(got, "|") != "user:first?|assistant:answer first?|user:second?" {
		t.Fatalf("history %v", got)
	}
	if out := screen(m); !strings.Contains(out, "answer second?") || strings.Contains(out, "not available") {
		t.Fatalf("screen:\n%s", out)
	}
}

func TestBtwWithoutTheCompanionSaysExtensionProvidersAreMissing(t *testing.T) {
	m, _ := btwModel(t, &fakeSide{}) // no model calls: a separate Pi answers
	pumpBtw(t, m, m.openBtw("what is this?"))
	if out := screen(m); !strings.Contains(out, "providers and sign-ins from extensions are not available") {
		t.Fatalf("screen:\n%s", out)
	}
}

func TestBtwAnswerErrorFromTheRunningPiIsShown(t *testing.T) {
	m, be := btwModel(t, &fakeSide{})
	be.complete = func(context.Context, bridge.ModelCall, func(string)) (string, error) {
		return "", errors.New("model not found: x/y")
	}
	pumpBtw(t, m, m.openBtw("q"))
	if out := screen(m); !strings.Contains(out, "model not found: x/y") {
		t.Fatalf("screen:\n%s", out)
	}
}
