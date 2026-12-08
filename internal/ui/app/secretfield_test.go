package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
	"github.com/charmbracelet/x/ansi"
)

const sentinel = "sk-live-0123456789abcdef"

// secretRig is a model with a request already handed to it, as the broker would.
type secretRig struct {
	m     *Model
	req   *secretReq
	reply chan secretReply
}

func newSecretRig(t *testing.T, name, reason string) *secretRig {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	conversation(m, 2)
	m.sec.lastKey = time.Now().Add(-time.Minute) // nothing typed for a while
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req := &secretReq{name: name, reason: reason, ctx: ctx, reply: make(chan secretReply, 1)}
	return &secretRig{m: m, req: req, reply: req.reply}
}

func (r *secretRig) ask() { r.m.Update(secretAskMsg{r.req}) }

// past skips the field's grace period.
func (r *secretRig) past() { r.m.sec.sf.opened = time.Now().Add(-time.Second) }

func (r *secretRig) paste(s string) { r.m.Update(tea.PasteMsg{Content: s}) }

func (r *secretRig) answered() (secretReply, bool) {
	select {
	case a := <-r.reply:
		return a, true
	default:
		return secretReply{}, false
	}
}

func TestARequestOpensTheFieldAtOnceWhenNothingIsBeingTyped(t *testing.T) {
	r := newSecretRig(t, "RAILWAY_TOKEN", "deploy the app")
	r.ask()
	if r.m.sec.sf == nil {
		t.Fatal("the field did not open")
	}
	if got := r.m.mode(); got.Name != "SECRET" || got.Kind != KindSecret {
		t.Errorf("mode %+v", got)
	}
	s := screen(r.m)
	for _, want := range []string{"RAILWAY_TOKEN", "“deploy the app”", "every command the agent runs will see this value", "enter saves", "esc declines"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is not on the screen:\n%s", want, s)
		}
	}
	if !strings.Contains(ansi.Strip(r.m.Render()), "SECRET") {
		t.Error("the mode line does not say SECRET")
	}
}

func TestTypingAndPastingShowOnlyDotsAndEnterSavesAndTheDraftIsUntouched(t *testing.T) {
	r := newSecretRig(t, "RAILWAY_TOKEN", "r")
	r.ask()
	r.past()
	typeText(r.m, sentinel[:10])
	r.paste(sentinel[10:] + "\n")
	s := screen(r.m)
	if strings.Contains(s, sentinel) || strings.Contains(s, sentinel[:6]) {
		t.Fatalf("the value is on the screen:\n%s", s)
	}
	if !strings.Contains(s, strings.Repeat("•", len(sentinel))) {
		t.Errorf("one dot per character expected:\n%s", s)
	}
	r.m.sec.sf.lastChar = time.Now().Add(-time.Second)
	pressRun(r.m, "enter")
	got, ok := r.answered()
	if !ok || !got.ok || got.value != sentinel {
		t.Fatalf("answer %+v %v", got, ok)
	}
	if r.m.sec.sf != nil || r.m.sec.sq != nil || r.m.mode().Name == "SECRET" {
		t.Error("the field is still open")
	}
	if strings.Contains(r.m.ed.Value(), sentinel[:6]) || r.m.ed.Value() != "" {
		t.Errorf("the prompt holds %q", r.m.ed.Value())
	}
	for i := 0; i < 3; i++ { // the prompt's history: Up walks back through what was sent
		pressRun(r.m, "up")
		if strings.Contains(r.m.ed.Value(), sentinel) {
			t.Fatalf("the secret is in the prompt history: %q", r.m.ed.Value())
		}
	}
}

func TestEscDeclinesAndDoesNotAbortARunningTurn(t *testing.T) {
	be := &fakeBackend{}
	r := newSecretRig(t, "X_TOKEN", "r")
	r.m = newModel(be)
	conversation(r.m, 2)
	r.m.sec.lastKey = time.Now().Add(-time.Minute)
	r.m.working = true
	r.m.Update(secretAskMsg{r.req})
	if r.m.sec.sf == nil {
		t.Fatal("not open")
	}
	r.past()
	typeText(r.m, "abc")
	pressRun(r.m, "esc")
	if got, ok := r.answered(); !ok || got.ok || got.value != "" {
		t.Fatalf("answer %+v %v", got, ok)
	}
	for _, c := range be.types() {
		if c == "abort" {
			t.Errorf("Esc in the field aborted the turn: %v", be.types())
		}
	}
	if !r.m.working {
		t.Error("the turn is no longer running")
	}
}

func TestSlashAndAtAreCharactersAndNoGlobalKeyActs(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	r.ask()
	r.past()
	for _, k := range []string{"/", "@", "p"} {
		typeText(r.m, k)
	}
	for _, k := range []string{"ctrl+p", "ctrl+s", "ctrl+b", "tab", "ctrl+d"} {
		pressRun(r.m, k)
	}
	if r.m.dialogs.Len() != 0 || r.m.palette {
		t.Error("a dialog opened over the field")
	}
	if got := len(r.m.sec.sf.input); got != 3 {
		t.Errorf("the field holds %d characters, want 3 (/ @ p)", got)
	}
}

func TestKeysInTheFirstMomentAreIgnoredAndAnEmptyValueIsNotSaved(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	r.ask()
	typeText(r.m, "typed for the prompt")
	pressRun(r.m, "enter")
	if len(r.m.sec.sf.input) != 0 || r.m.sec.sf == nil {
		t.Fatalf("keys in the grace period reached the field: %q", string(r.m.sec.sf.input))
	}
	r.past()
	pressRun(r.m, "enter")
	if _, ok := r.answered(); ok || r.m.sec.sf == nil {
		t.Error("an empty value was saved")
	}
}

func TestAnEnterRightAfterACharacterIsPartOfAPasteNotASave(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	r.ask()
	r.past()
	typeText(r.m, "first-line")
	pressRun(r.m, "enter") // a terminal without bracketed paste sends the newline as Enter
	if _, ok := r.answered(); ok || r.m.sec.sf == nil {
		t.Fatal("a pasted newline saved half a value")
	}
	typeText(r.m, "-second")
	if string(r.m.sec.sf.input) != "first-line-second" {
		t.Errorf("%q", string(r.m.sec.sf.input))
	}
}

func TestAPasteWithAnEmbeddedNewlineIsRefused(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	r.ask()
	r.past()
	r.paste("line one\nline two")
	if len(r.m.sec.sf.input) != 0 {
		t.Errorf("%q", string(r.m.sec.sf.input))
	}
	r.paste("one line\r\n")
	if string(r.m.sec.sf.input) != "one line" {
		t.Errorf("the trailing newline is dropped: %q", string(r.m.sec.sf.input))
	}
}

func TestADraftOrAnOpenDialogMakesTheRequestWaitAndAltSOpensIt(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "the reason")
	typeText(r.m, "half a prompt")
	r.m.sec.lastKey = time.Now().Add(-time.Minute)
	r.ask()
	if r.m.sec.sf != nil {
		t.Fatal("the field opened over a draft")
	}
	if !strings.Contains(screen(r.m), "the agent asks for X_TOKEN") && !strings.Contains(strings.Join(toastsOf(r.m), "\n"), "X_TOKEN") {
		t.Errorf("nothing tells the user a secret is wanted:\n%s", screen(r.m))
	}
	r.m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
	if r.m.sec.sf == nil {
		t.Fatal("alt+s did not open the field")
	}
	r.past()
	pressRun(r.m, "esc")
	if r.m.ed.Value() != "half a prompt" {
		t.Errorf("the draft was changed: %q", r.m.ed.Value())
	}
}

func TestARequestWaitsWhileADialogIsOpenThenOpens(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	pressRun(r.m, "ctrl+p") // some dialog
	if r.m.dialogs.Len() == 0 {
		t.Skip("no dialog opened by ctrl+p in this build")
	}
	r.m.sec.lastKey = time.Now().Add(-time.Minute)
	r.ask()
	if r.m.sec.sf != nil {
		t.Fatal("the field opened over a dialog")
	}
	pressRun(r.m, "esc")
	r.m.sec.lastKey = time.Now().Add(-time.Minute)
	r.m.Update(secretPollMsg{})
	if r.m.sec.sf == nil {
		t.Error("the field did not open after the dialog closed")
	}
}

func TestACancelledRequestClosesTheFieldAndWipesWhatWasTyped(t *testing.T) {
	r := newSecretRig(t, "X_TOKEN", "r")
	r.ask()
	r.past()
	typeText(r.m, "abcdef")
	in := r.m.sec.sf.input
	r.m.Update(secretEndMsg{r.req})
	if r.m.sec.sf != nil || r.m.sec.sq != nil {
		t.Fatal("still open")
	}
	for _, c := range in {
		if c != 0 {
			t.Fatalf("the typed characters were not wiped: %q", string(in))
		}
	}
}

func TestSecretAskerAnswersFromTheFieldAndStopsWhenTheContextEnds(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.sec.lastKey = time.Now().Add(-time.Minute)
	msgs := make(chan tea.Msg, 8) // like Program.Send: the model only ever runs on one goroutine
	asker := SecretAsker{Send: func(msg tea.Msg) { msgs <- msg }}
	pump := func(until func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !until() {
			select {
			case msg := <-msgs:
				m.Update(msg)
			case <-deadline:
				t.Fatal("timed out")
			}
		}
	}
	type answer struct {
		value string
		a     secrets.Answer
	}
	done := make(chan answer, 1)
	go func() {
		v, a := asker.AskSecret(context.Background(), "A_TOKEN", "r")
		done <- answer{v, a}
	}()
	pump(func() bool { return m.sec.sf != nil })
	m.sec.sf.opened = time.Now().Add(-time.Second)
	typeText(m, "value-value-1")
	m.sec.sf.lastChar = time.Now().Add(-time.Second)
	pressRun(m, "enter")
	if got := <-done; got.a != secrets.Saved || got.value != "value-value-1" {
		t.Fatalf("%+v", got)
	}
	// a request whose context ends: the field closes by itself
	m.sec.lastKey = time.Now().Add(-time.Minute) // the keys above were typed a moment ago
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		v, a := asker.AskSecret(ctx, "B_TOKEN", "r")
		done <- answer{v, a}
	}()
	pump(func() bool { return m.sec.sf != nil })
	cancel()
	if got := <-done; got.a == secrets.Saved || got.value != "" {
		t.Errorf("%+v", got)
	}
	pump(func() bool { return m.sec.sf == nil && m.sec.sq == nil })
}

func TestTheFieldFitsEverySmallScreen(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {50, 12}, {80, 24}, {120, 40}, {60, 15}} {
		r := newSecretRig(t, "A_VERY_LONG_VARIABLE_NAME_FOR_A_TOKEN", "a long reason that goes on and on and on and on and on and on")
		r.m.Resize(sz[0], sz[1])
		r.ask()
		if r.m.sec.sf == nil {
			t.Fatalf("%v: not open", sz)
		}
		r.past()
		typeText(r.m, strings.Repeat("x", 200))
		assertFits(t, r.m, sz[0], sz[1])
		if !strings.Contains(screen(r.m), "SECRET") {
			t.Errorf("%v: the mode block does not say SECRET:\n%s", sz, screen(r.m))
		}
	}
}

func toastsOf(m *Model) []string { return []string{m.toast} }

func TestARequestRaisesADesktopNotificationWhenAwayOncePerRequest(t *testing.T) {
	r := newSecretRig(t, "RAILWAY_TOKEN", "deploy the app")
	var sent []string
	r.m.notifyOn = true
	r.m.onNotify = func(title, body string) tea.Cmd { sent = append(sent, title+"|"+body); return nil }
	r.m.Update(tea.BlurMsg{})
	_, cmd := r.m.Update(secretAskMsg{r.req})
	run(r.m, cmd)
	r.m.secretTry() // asked again while it waits: not a new request
	if len(sent) != 1 || sent[0] != "creampi: the agent asks for a secret|RAILWAY_TOKEN" {
		t.Fatalf("sent %v", sent)
	}
	// focused: none
	r2 := newSecretRig(t, "X_TOKEN", "r")
	var sent2 []string
	r2.m.notifyOn = true
	r2.m.onNotify = func(title, body string) tea.Cmd { sent2 = append(sent2, title); return nil }
	r2.m.Update(tea.FocusMsg{})
	_, cmd = r2.m.Update(secretAskMsg{r2.req})
	run(r2.m, cmd)
	if len(sent2) != 0 {
		t.Fatalf("sent while focused: %v", sent2)
	}
}
