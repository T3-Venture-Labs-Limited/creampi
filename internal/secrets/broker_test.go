package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeUI struct {
	mu     sync.Mutex
	asked  []string
	reason []string
	answer func(ctx context.Context, name string) (string, Answer)
}

func (f *fakeUI) AskSecret(ctx context.Context, name, reason string) (string, Answer) {
	f.mu.Lock()
	f.asked = append(f.asked, name)
	f.reason = append(f.reason, reason)
	f.mu.Unlock()
	return f.answer(ctx, name)
}

type fakeBridge struct {
	mu    sync.Mutex
	calls []map[string]any
	err   error
}

func (f *fakeBridge) Call(_ context.Context, method string, params any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if method == "env.sync" {
		raw, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		f.calls = append(f.calls, m)
	}
	return []byte("{}"), f.err
}

func newBroker(t *testing.T, answer func(ctx context.Context, name string) (string, Answer)) (*Broker, *fakeUI, *fakeBridge) {
	t.Helper()
	v := NewVault(filepath.Join(t.TempDir(), "k.env"))
	br := &fakeBridge{}
	ui := &fakeUI{answer: answer}
	b := &Broker{V: v, UI: ui, Sync: &Syncer{V: v, C: br, Base: []string{"FOO=user"}, Guard: "/g"}}
	return b, ui, br
}

func ask(b *Broker, name, reason string) map[string]any {
	raw, _ := json.Marshal(map[string]string{"name": name, "reason": reason})
	out, err := b.Handle(context.Background(), "secret.request", raw)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return out.(map[string]any)
}

func TestARequestIsAskedSavedSentAndOnlyThenAnsweredSet(t *testing.T) {
	b, ui, br := newBroker(t, func(context.Context, string) (string, Answer) { return "rw-token-123456", Saved })
	got := ask(b, "RAILWAY_TOKEN", "deploy\x1b[31m the app\u202e")
	if got["status"] != StatusSet {
		t.Fatalf("%v", got)
	}
	if ui.reason[0] != "deploy the app" {
		t.Errorf("the reason shown: %q", ui.reason[0])
	}
	if !b.V.Has("RAILWAY_TOKEN") {
		t.Error("not saved")
	}
	if len(br.calls) != 1 {
		t.Fatalf("env.sync calls: %d", len(br.calls))
	}
	set := br.calls[0]["set"].(map[string]any)
	if set["RAILWAY_TOKEN"] != "rw-token-123456" || br.calls[0]["guard"] != "/g" {
		t.Errorf("%v", br.calls[0])
	}
	if again := ask(b, "RAILWAY_TOKEN", "x"); again["status"] != StatusExists || len(ui.asked) != 1 {
		t.Errorf("a variable that is set is not asked for again: %v", again)
	}
}

func TestRefusedNamesAndLimits(t *testing.T) {
	b, ui, _ := newBroker(t, func(context.Context, string) (string, Answer) { return "", Declined })
	for _, n := range []string{"LD_PRELOAD", "lower", "PATH", "X"} {
		if got := ask(b, n, "r"); got["status"] != StatusDeclined || len(ui.asked) != 0 {
			t.Errorf("%s: %v asked=%v", n, got, ui.asked)
		}
	}
	// two declines, then everything is declined without asking
	ask(b, "A_TOKEN", "r")
	ask(b, "B_TOKEN", "r")
	if len(ui.asked) != 2 {
		t.Fatalf("asked %v", ui.asked)
	}
	if got := ask(b, "C_TOKEN", "r"); got["status"] != StatusDeclined || len(ui.asked) != 2 {
		t.Errorf("after two declines: %v asked=%v", got, ui.asked)
	}
}

func TestOnlyEightRequestsPerSession(t *testing.T) {
	b, ui, _ := newBroker(t, func(context.Context, string) (string, Answer) { return "value-value-1", Saved })
	for i := 0; i < MaxRequests; i++ {
		if got := ask(b, "VAR_"+strings.Repeat("A", i+1), "r"); got["status"] != StatusSet {
			t.Fatalf("%d: %v", i, got)
		}
	}
	if got := ask(b, "ONE_MORE", "r"); got["status"] != StatusDeclined || len(ui.asked) != MaxRequests {
		t.Errorf("%v %d", got, len(ui.asked))
	}
}

func TestASecondRequestWhileOneIsOpenIsBusy(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	b, _, _ := newBroker(t, func(ctx context.Context, _ string) (string, Answer) {
		close(started)
		select {
		case <-release:
			return "value-value-1", Saved
		case <-ctx.Done():
			return "", Declined
		}
	})
	done := make(chan map[string]any)
	go func() { done <- ask(b, "FIRST_TOKEN", "r") }()
	<-started
	if b.Open() != "FIRST_TOKEN" {
		t.Errorf("open %q", b.Open())
	}
	if got := ask(b, "SECOND_TOKEN", "r"); got["status"] != StatusBusy {
		t.Errorf("%v", got)
	}
	close(release)
	if got := <-done; got["status"] != StatusSet {
		t.Errorf("%v", got)
	}
	if b.Open() != "" {
		t.Error("still open")
	}
}

func TestCancelAndAClosedConnectionEndTheRequestWithoutSavingOrCountingADecline(t *testing.T) {
	for _, how := range []string{"cancel", "connection"} {
		started := make(chan struct{})
		b, _, br := newBroker(t, func(ctx context.Context, _ string) (string, Answer) {
			close(started)
			<-ctx.Done()
			return "typed-value-1", Saved // typed just as it was cancelled: must not be saved
		})
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan any)
		go func() {
			raw, _ := json.Marshal(map[string]string{"name": "X_TOKEN", "reason": "r"})
			out, _ := b.Handle(ctx, "secret.request", raw)
			done <- out
		}()
		<-started
		if how == "cancel" {
			b.Cancel("X_TOKEN")
		} else {
			stop()
		}
		select {
		case out := <-done:
			if out.(map[string]any)["status"] != StatusUnavailable {
				t.Errorf("%s: %v", how, out)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the request did not end", how)
		}
		stop()
		if b.V.Has("X_TOKEN") || len(br.calls) != 0 || b.declined != 0 {
			t.Errorf("%s: saved=%v syncs=%d declines=%d", how, b.V.Has("X_TOKEN"), len(br.calls), b.declined)
		}
	}
}

func TestWhenPiCannotBeUpdatedTheValueIsKeptAndTheAnswerIsUnavailable(t *testing.T) {
	b, _, br := newBroker(t, func(context.Context, string) (string, Answer) { return "value-value-1", Saved })
	br.err = errors.New("bridge away")
	got := ask(b, "KEPT_TOKEN", "r")
	if got["status"] != StatusUnavailable || !strings.Contains(got["note"].(string), "next start") && !strings.Contains(got["note"].(string), "saved") {
		t.Errorf("%v", got)
	}
	if !b.V.Has("KEPT_TOKEN") {
		t.Error("the value must stay in the file for the next start")
	}
}

func TestPayloadCarriesTheUsersOwnValueForEveryNameEverHeld(t *testing.T) {
	b, _, _ := newBroker(t, func(context.Context, string) (string, Answer) { return "x", Declined })
	p := os_writeVault(t, b.V, "FOO=shadow\nGONE=1\n")
	_ = p
	pl := b.Sync.Payload()
	base := pl["base"].(map[string]any)
	if base["FOO"] != "user" || base["GONE"] != nil {
		t.Errorf("%v", base)
	}
	os_writeVault(t, b.V, "FOO=shadow\n") // GONE removed from the file
	pl = b.Sync.Payload()
	if _, ok := pl["base"].(map[string]any)["GONE"]; !ok {
		t.Error("a removed name must still be listed so Pi can restore or unset it")
	}
	if _, ok := pl["set"].(Set)["GONE"]; ok {
		t.Error("and not in the set")
	}
}

func os_writeVault(t *testing.T, v *Vault, text string) string {
	t.Helper()
	if _, err := Ensure(v.Path); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(v.Path, []byte(text)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.Reload(); err != nil {
		t.Fatal(err)
	}
	return v.Path
}

func TestAUserAddingASecretThemselvesIsBusyNotARefusalAndDoesNotCountAgainstTheAgent(t *testing.T) {
	n := 0
	b, _, _ := newBroker(t, func(context.Context, string) (string, Answer) {
		n++
		if n <= 3 {
			return "", Busy
		}
		return "value-value-1", Saved
	})
	for i := 0; i < 3; i++ {
		if got := ask(b, "A_TOKEN", "r"); got["status"] != StatusBusy {
			t.Fatalf("%d: %v", i, got)
		}
	}
	if b.declined != 0 || b.asked != 0 {
		t.Errorf("busy was counted: asked=%d declined=%d", b.asked, b.declined)
	}
	if got := ask(b, "A_TOKEN", "r"); got["status"] != StatusSet {
		t.Errorf("still declined after being busy: %v", got)
	}
}

func TestExistsMeansPiHasItSoTheVaultHitSyncsFirstAndAFailedSyncIsNotExists(t *testing.T) {
	b, ui, br := newBroker(t, func(context.Context, string) (string, Answer) { return "x", Declined })
	os_writeVault(t, b.V, "KNOWN_TOKEN=known-value-123\n")
	if got := ask(b, "KNOWN_TOKEN", "r"); got["status"] != StatusExists || len(br.calls) != 1 || len(ui.asked) != 0 {
		t.Fatalf("%v syncs=%d", got, len(br.calls))
	}
	br.err = errors.New("bridge away")
	if got := ask(b, "KNOWN_TOKEN", "r"); got["status"] != StatusUnavailable {
		t.Errorf("a variable Pi may not have must not be reported as existing: %v", got)
	}
}

func TestACancelForAnotherNameChangesNothingAndASessionChangeResetsTheLimits(t *testing.T) {
	started := make(chan struct{})
	b, _, _ := newBroker(t, func(ctx context.Context, _ string) (string, Answer) {
		close(started)
		<-ctx.Done()
		return "", Declined
	})
	done := make(chan any)
	go func() {
		raw, _ := json.Marshal(map[string]string{"name": "FIRST_TOKEN", "reason": "r"})
		out, _ := b.Handle(context.Background(), "secret.request", raw)
		done <- out
	}()
	<-started
	b.Cancel("SOME_OTHER_TOKEN") // a late cancel for an earlier request
	select {
	case <-done:
		t.Fatal("a cancel for another name ended the open request")
	case <-time.After(100 * time.Millisecond):
	}
	b.Cancel("FIRST_TOKEN")
	if out := <-done; out.(map[string]any)["status"] != StatusUnavailable {
		t.Errorf("%v", out)
	}
	b.mu.Lock()
	b.asked, b.declined = MaxRequests, MaxDeclines
	b.mu.Unlock()
	b.SessionChanged("/sessions/one.jsonl")
	if b.asked != 0 || b.declined != 0 {
		t.Errorf("a new session starts with fresh limits: %d %d", b.asked, b.declined)
	}
	b.mu.Lock()
	b.asked = 5
	b.mu.Unlock()
	b.SessionChanged("/sessions/one.jsonl") // the same session again (a reload): not a reset
	if b.asked != 5 {
		t.Errorf("the same session must keep its count: %d", b.asked)
	}
}

func TestSyncsNeverOverlapSoAnOlderSetCannotArriveAfterANewerOne(t *testing.T) {
	v := NewVault(filepath.Join(t.TempDir(), "k.env"))
	var mu sync.Mutex
	active, most := 0, 0
	c := callerFunc(func() {
		mu.Lock()
		active++
		most = max(most, active)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		active--
		mu.Unlock()
	})
	sy := &Syncer{V: v, C: c}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = sy.Sync(context.Background()) }()
	}
	wg.Wait()
	if most != 1 {
		t.Errorf("%d syncs ran at once", most)
	}
}

type callerFunc func()

func (f callerFunc) Call(context.Context, string, any) (json.RawMessage, error) {
	f()
	return []byte("{}"), nil
}
