package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// fakeBackend records what the UI asks of Pi.
type fakeBackend struct {
	renameOther       bool // CanRenameOther
	canMove           bool // CanMove
	canReload         bool // CanReload
	canOverride       bool // CanOverride
	overrideCalls     []string
	overrideErr       error
	injected          InjectedMemory
	injectedErr       error // what MemoryInjected fails with
	paused, resumed   int   // PausePi and ResumePi calls
	resumeErr         error
	onPause, onResume func()
	ctxSupport        ContextSupport // ContextSupport
	ctxSizes          ContextSizes
	ctxErr            error
	inventory         Inventory
	canSetTools       bool
	forkSrcs          []string // RestartFork sources
	forkErr           error
	toolsSet          [][]string // every SetTools call
	onOverride        func()     // called by SetSessionOverrides, for ordering tests
	reloads           int        // Reload calls
	reloadErr         error
	subCtl            bool     // CanControlSubagents
	subCalls          []string // Subagents calls as "method params"
	subErr            error
	subReply          string   // the JSON a Subagents call answers with (default {})
	moved             []string // MoveSession targets
	fileRenames       []string // RenameFile calls as file=name
	mu                sync.Mutex
	calls             []map[string]any
	writes            []any
	restarts          int
	shutdowns         int
	reopens           int
	clones            int
	switches          []string
	navigate          bool
	moves             []string
	moveCancelled     bool
	news              int
	forks             []string
	renames           []string
	file              string
	switchErr         error
	respond           func(cmd map[string]any) (rpc.Response, error)

	// sign-in (the bridge's auth.login feature)
	canLogin     bool
	authProvs    []AuthProvider
	authProvsErr error
	loginErr     error
	loginCalls   []string // "provider/method"
	loginAnswers []string // "loginId/promptId=value": only the fake ever holds a value
	loginCancels []string
	logoutCalls  []string
	logoutErr    error

	// model calls through the companion (nil: not available)
	complete func(ctx context.Context, call bridge.ModelCall, onText func(string)) (string, error)
}

func (f *fakeBackend) Call(_ context.Context, cmd map[string]any) (rpc.Response, error) {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	f.mu.Unlock()
	if f.respond != nil {
		return f.respond(cmd)
	}
	return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
}
func (f *fakeBackend) Write(v any) error {
	f.mu.Lock()
	f.writes = append(f.writes, v)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) Restart(_ context.Context, onWait func()) error {
	f.mu.Lock()
	f.restarts++
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) PausePi(onWait func()) {
	f.mu.Lock()
	f.paused++
	f.mu.Unlock()
	if f.onPause != nil {
		f.onPause()
	}
	if onWait != nil {
		onWait()
	}
}
func (f *fakeBackend) ResumePi(context.Context) error {
	f.mu.Lock()
	f.resumed++
	f.mu.Unlock()
	if f.onResume != nil {
		f.onResume()
	}
	return f.resumeErr
}
func (f *fakeBackend) Shutdown(onWait func()) {
	f.mu.Lock()
	f.shutdowns++
	f.mu.Unlock()
	if onWait != nil {
		onWait()
	}
}
func (f *fakeBackend) SessionFile() string { return f.file }
func (f *fakeBackend) Reopen(context.Context) error {
	f.mu.Lock()
	f.reopens++
	f.mu.Unlock()
	return f.switchErr
}
func (f *fakeBackend) Clone(context.Context) error {
	f.mu.Lock()
	f.clones++
	f.mu.Unlock()
	return f.switchErr
}
func (f *fakeBackend) Switch(_ context.Context, path string) error {
	f.mu.Lock()
	f.switches = append(f.switches, path)
	err := f.switchErr
	f.mu.Unlock()
	return err
}
func (f *fakeBackend) NewSession(context.Context) error {
	f.mu.Lock()
	f.news++
	f.mu.Unlock()
	return f.switchErr
}
func (f *fakeBackend) Fork(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	f.forks = append(f.forks, id)
	err := f.switchErr
	f.mu.Unlock()
	return "forked text", err
}
func (f *fakeBackend) CanNavigate() bool    { return f.navigate }
func (f *fakeBackend) CanRenameOther() bool { return f.renameOther }
func (f *fakeBackend) CanMove() bool        { return f.canMove }
func (f *fakeBackend) CanReload() bool      { return f.canReload }
func (f *fakeBackend) CanOverride() bool    { return f.canOverride }
func (f *fakeBackend) SetSessionOverrides(_ context.Context, skillsOff []string, memoryOff bool) (MemoryState, error) {
	f.mu.Lock()
	f.overrideCalls = append(f.overrideCalls, fmt.Sprintf("%v/%v", skillsOff, memoryOff))
	f.mu.Unlock()
	if f.onOverride != nil {
		f.onOverride()
	}
	yes := true
	return MemoryState{Off: memoryOff, Supported: &yes, Shape: "chat-messages"}, f.overrideErr
}
func (f *fakeBackend) Inventory(context.Context) (Inventory, error) {
	return f.inventory, nil
}
func (f *fakeBackend) RestartFork(_ context.Context, src string, _ func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forkSrcs = append(f.forkSrcs, src)
	return f.forkErr
}
func (f *fakeBackend) CanSetTools() bool { return f.canSetTools }
func (f *fakeBackend) SetTools(_ context.Context, names []string) ([]string, error) {
	f.toolsSet = append(f.toolsSet, append([]string(nil), names...))
	return names, nil
}
func (f *fakeBackend) ContextSupport() ContextSupport { return f.ctxSupport }
func (f *fakeBackend) ContextSizes(context.Context) (ContextSizes, error) {
	return f.ctxSizes, f.ctxErr
}
func (f *fakeBackend) MemoryInjected(context.Context) (InjectedMemory, error) {
	return f.injected, f.injectedErr
}
func (f *fakeBackend) Reload(context.Context) error {
	f.mu.Lock()
	f.reloads++
	f.mu.Unlock()
	return f.reloadErr
}
func (f *fakeBackend) CanControlSubagents() bool { return f.subCtl }
func (f *fakeBackend) Subagents(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	f.subCalls = append(f.subCalls, fmt.Sprintf("%s %v", method, params))
	f.mu.Unlock()
	if f.subErr != nil {
		return nil, f.subErr
	}
	if f.subReply != "" {
		return json.RawMessage(f.subReply), nil
	}
	return json.RawMessage(`{}`), nil
}
func (f *fakeBackend) MoveSession(_ context.Context, target string) error {
	f.mu.Lock()
	f.moved = append(f.moved, target)
	f.mu.Unlock()
	return f.switchErr
}
func (f *fakeBackend) RenameFile(_ context.Context, file, name string) error {
	f.mu.Lock()
	f.fileRenames = append(f.fileRenames, file+"="+name)
	f.mu.Unlock()
	return f.switchErr
}
func (f *fakeBackend) Navigate(_ context.Context, id string, summarize bool) (bool, error) {
	f.mu.Lock()
	f.moves = append(f.moves, fmt.Sprintf("%s:%v", id, summarize))
	f.mu.Unlock()
	return f.moveCancelled, f.switchErr
}
func (f *fakeBackend) Rename(_ context.Context, name string) error {
	f.mu.Lock()
	f.renames = append(f.renames, name)
	f.mu.Unlock()
	return f.switchErr
}

// renamedTo reports whether Rename (the RPC rename of the open session) was
// called with name.
func (f *fakeBackend) renamedTo(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.renames {
		if r == name {
			return true
		}
	}
	return false
}
func (f *fakeBackend) types() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c["type"].(string))
	}
	return out
}

// run executes a command and feeds its message (and any batched ones) back.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch v := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range v {
			run(m, c)
		}
	case toastExpire, quitArmExpire, progressTickMsg:
		// timers are not waited for in tests
	default:
		_, next := m.Update(msg)
		run(m, next)
	}
}

func newModel(be *fakeBackend) *Model {
	m := New()
	m.healthDoctor = func(string) []doctor.Finding { return nil } // the profile's own checks read the real home folder
	m.Resize(120, 40)
	m.SetBackend(be, func(msg tea.Msg) { m.Update(msg) })
	m.after = func(time.Duration, func() tea.Msg) tea.Cmd { return nil }     // never sleep in tests
	m.themesDir = filepath.Join(os.TempDir(), "creampi-test-no-such-themes") // never list the themes of whoever runs the tests
	// never start a real browser from a test: a sign-in event with an https link would
	// otherwise hand https://auth.example/... to xdg-open and open a tab per screen size.
	m.opener = func(string) tea.Cmd { return nil }
	m.upd.check = func(context.Context, []packages.Pkg, packages.UpdateOptions) map[string]packages.Status {
		return nil // never reach the registry in tests
	}
	return m
}

func ev(t string, body string) PiEvent {
	return PiEvent{Rec: rpc.Record{Type: t, Raw: json.RawMessage(body)}}
}

func screen(m *Model) string { return ansi.Strip(m.Render()) }

func typeText(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestHistoryLoadsUserAssistantAndBash(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_messages" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[
			 {"role":"system","content":""},
			 {"role":"bashExecution","command":"echo hi","output":"hi\n","exitCode":0},
			 {"role":"user","content":[{"type":"text","text":"what is up"}]},
			 {"role":"assistant","content":[{"type":"toolCall","id":"x","name":"read","arguments":{}}]},
			 {"role":"toolResult","toolCallId":"x","content":[{"type":"text","text":"zzz"}]},
			 {"role":"assistant","content":[{"type":"text","text":"**all good**"}]},
			 {"role":"custom","customType":"note","content":"shown","display":true},
			 {"role":"custom","customType":"hid","content":"hidden","display":false}]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"fake-1","provider":"fake"}}`)}, nil
	}}
	m := newModel(be)
	run(m, m.Init())
	out := screen(m)
	for _, want := range []string{"$ echo hi", "hi", "│ what is up", "all good", "[note]", "shown", "fake-1", "✓ read", "1 line"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, bad := range []string{"hidden", "toolCall"} {
		if strings.Contains(out, bad) {
			t.Errorf("should not show %q", bad)
		}
	}
}

func TestStreamingReplyAppearsAndFinalWins(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("agent_start", `{}`))
	if !m.working {
		t.Fatal("working flag")
	}
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"hello"}]}}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	for _, d := range []string{"Hel", "lo **wor", "ld**"} {
		m.Update(ev("message_update", `{"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":`+q(d)+`}}`))
	}
	if !strings.Contains(screen(m), "Hello") {
		t.Errorf("streamed text missing:\n%s", screen(m))
	}
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"text","text":"Final answer."}]}}`))
	out := screen(m)
	if !strings.Contains(out, "Final answer.") || strings.Contains(out, "Hello") {
		t.Errorf("final content must replace the stream:\n%s", out)
	}
	if !strings.Contains(out, "│ hello") {
		t.Error("user message not shown")
	}
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if m.working {
		t.Error("still working after settle")
	}
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestToolOnlyAssistantMessageAddsOnlyTheToolRow(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"toolCall","id":"c","name":"read","arguments":{"path":"a.go"}}]}}`))
	if m.list.Len() != 1 {
		t.Errorf("want exactly the tool row, got %d items", m.list.Len())
	}
}

func TestSubmitRoutesPromptSteerFollowUpAndBash(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "bash" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"output":"files\n","exitCode":0}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)

	typeText(m, "hello pi")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	if got := be.calls[0]; got["type"] != "prompt" || got["message"] != "hello pi" {
		t.Errorf("idle submit: %v", got)
	}
	if m.ed.Value() != "" {
		t.Error("editor not cleared")
	}

	m.working = true
	typeText(m, "change course")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	if got := be.calls[1]; got["type"] != "steer" {
		t.Errorf("working submit: %v", got)
	}
	typeText(m, "later")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	run(m, cmd)
	if got := be.calls[2]; got["type"] != "follow_up" {
		t.Errorf("alt+enter: %v", got)
	}

	m.working = false
	typeText(m, "!!ls")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	got := be.calls[3]
	if got["type"] != "bash" || got["command"] != "ls" || got["excludeFromContext"] != true {
		t.Errorf("bash: %v", got)
	}
	if out := screen(m); !strings.Contains(out, "!! $ ls") || !strings.Contains(out, "files") {
		t.Errorf("bash row missing:\n%s", out)
	}
}

func TestEscAbortsRunAndBash(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	m.working = true
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	run(m, cmd)
	if got := be.types(); len(got) != 2 || got[0] != "clear_queue" || got[1] != "abort" {
		t.Errorf("calls %v (queued text is taken back before the abort)", got)
	}
	m.bashActive = true
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	run(m, cmd)
	if be.types()[2] != "abort_bash" {
		t.Errorf("calls %v", be.types())
	}
	m.working, m.bashActive = false, false
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil {
		t.Error("esc while idle must do nothing")
	}
}

func TestExtensionDialogIsShownAndEscCancelsOnce(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	_, cmd := m.Update(ev("extension_ui_request", `{"id":"u1","method":"select","title":"Allow?","options":["a","b"]}`))
	run(m, cmd)
	if len(be.writes) != 0 {
		t.Fatalf("dialog must not auto-cancel: %v", be.writes)
	}
	if !strings.Contains(screen(m), "Allow?") {
		t.Fatalf("dialog missing:\n%s", screen(m))
	}
	skipGrace(m)
	pressRun(m, "esc")
	if len(be.writes) != 1 {
		t.Fatalf("writes %v", be.writes)
	}
	w := be.writes[0].(map[string]any)
	if w["type"] != "extension_ui_response" || w["id"] != "u1" || w["cancelled"] != true {
		t.Errorf("response %v", w)
	}
	pressRun(m, "esc")
	if len(be.writes) != 1 {
		t.Fatal("esc after close sent another response")
	}
	m.Update(ev("extension_ui_request", `{"id":"u2","method":"notify","message":"heads up","notifyType":"info"}`))
	if len(be.writes) != 1 || !announced(m, "heads up") {
		t.Error("notify should be kept and not respond")
	}
	m.Update(ev("extension_ui_request", `{"id":"u3","method":"set_editor_text","text":"prefilled"}`))
	if m.ed.Value() != "prefilled" {
		t.Error("set_editor_text ignored")
	}
}

func TestCrashBannerThenRestartKeepsTranscriptAndDraft(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"yo"}]}`)}, nil
	}}
	m := newModel(be)
	run(m, m.Init())
	typeText(m, "half written")
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.list.ScrollBy(-1)
	before := m.list.View()

	m.Update(CrashMsg{Err: errors.New("exit status 3"), Stderr: []string{"boom"}})
	out := screen(m)
	if !strings.Contains(out, "Pi exited") || !strings.Contains(out, "boom") || !strings.Contains(out, "ctrl+r") {
		t.Errorf("banner missing:\n%s", out)
	}
	// the crash notice is part of the transcript now; restart reloads history
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	run(m, cmd)
	if be.restarts != 1 {
		t.Fatalf("restarts %d", be.restarts)
	}
	if m.crash != nil {
		t.Error("crash not cleared")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.ed.Value() != "half written" {
		t.Errorf("draft lost: %q", m.ed.Value())
	}
	_ = before
}

func TestCtrlCClearsThenQuitsWithSavingLine(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	typeText(m, "abc")
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if m.ed.Value() != "" {
		t.Fatal("first ctrl+c should clear the editor")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	run(m, cmd) // arms
	if !strings.Contains(screen(m), "press ctrl+c again") || be.shutdowns != 0 {
		t.Fatalf("not armed:\n%s", screen(m))
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok || be.shutdowns != 1 {
		t.Fatalf("expected quit, got %T shutdowns %d", msg, be.shutdowns)
	}
	if !m.saving || !strings.Contains(screen(m), "saving memory") {
		t.Errorf("saving line missing:\n%s", screen(m))
	}
}

func TestSlashQuitQuits(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	typeCmd(m, "/quit")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := cmd().(tea.QuitMsg); !ok || len(be.calls) != 0 {
		t.Error("/quit should quit locally and send nothing to Pi")
	}
}

func TestChatScrollKeys(t *testing.T) {
	m := newModel(&fakeBackend{})
	for i := 0; i < 80; i++ {
		m.Update(ev("message_start", `{"message":{"role":"user","content":"line `+string(rune('A'+i%26))+`"}}`))
	}
	m.Render()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if m.list.Following() {
		t.Error("k should stop following")
	}
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if !m.list.Following() {
		t.Error("G should follow again")
	}
	m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if m.list.Following() {
		t.Error("gg goes to the top")
	}
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.focus.String() != "editor" {
		t.Error("i returns to the editor")
	}
}

func TestBigPasteShowsChipNotText(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(tea.PasteMsg{Content: strings.Repeat("log line\n", 3000)})
	out := screen(m)
	if !strings.Contains(out, "[pasted 3,001 lines]") {
		t.Errorf("chip missing:\n%s", out)
	}
}

func TestCursorIsInsideTheEditor(t *testing.T) {
	m := newModel(&fakeBackend{})
	typeText(m, "abc")
	v := m.View()
	l := m.Layout()
	if v.Cursor == nil || !(image_pt(v.Cursor.Position.X, v.Cursor.Position.Y).In(l.Editor)) {
		t.Errorf("cursor %+v not in editor %v", v.Cursor, l.Editor)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.View().Cursor != nil {
		t.Error("cursor should be hidden when the chat has focus")
	}
}

func (f *fakeBackend) CanLogin() bool { return f.canLogin }
func (f *fakeBackend) AuthProviders(context.Context) ([]AuthProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]AuthProvider(nil), f.authProvs...), f.authProvsErr
}
func (f *fakeBackend) AuthLogin(_ context.Context, provider, method string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginCalls = append(f.loginCalls, provider+"/"+method)
	if f.loginErr != nil {
		return "", f.loginErr
	}
	return fmt.Sprintf("L%d", len(f.loginCalls)), nil
}
func (f *fakeBackend) AuthAnswer(_ context.Context, loginID, promptID, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginAnswers = append(f.loginAnswers, loginID+"/"+promptID+"="+value)
	return nil
}
func (f *fakeBackend) AuthCancel(_ context.Context, loginID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginCancels = append(f.loginCancels, loginID)
	return nil
}
func (f *fakeBackend) AuthLogout(_ context.Context, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logoutCalls = append(f.logoutCalls, provider)
	return f.logoutErr
}

func (f *fakeBackend) CanComplete() bool { return f.complete != nil }

// Complete is the bridge's model call. By default the companion cannot make one.
func (f *fakeBackend) Complete(ctx context.Context, call bridge.ModelCall, onText func(string)) (string, error) {
	if f.complete == nil {
		return "", bridge.ErrNoModelCalls
	}
	return f.complete(ctx, call, onText)
}
