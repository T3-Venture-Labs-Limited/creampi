package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

// The fake providers the sign-in tests use. `fakeoauth` walks every kind of step: a link, a device
// code, progress, a pasted code, a text answer and a choice. `fakebad` fails after a prompt and puts
// the typed code in its error message, as a careless provider might. Their tokens are the strings
// below: none of them may ever appear in an event.
const authExt = `
export default function (pi: any) {
  const model = [{ id: "fo-1", name: "fo-1", reasoning: false, input: ["text"], cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 100000, maxTokens: 1000 }];
  pi.registerProvider("fakeoauth", {
    baseUrl: "http://127.0.0.1:1/v1", api: "openai-completions", models: model,
    oauth: {
      name: "Fake Subscription", isSubscription: true,
      async login(cb: any) {
        cb.onAuth({ url: "https://example.test/authorize?x=1", instructions: "Open the page and approve" });
        cb.onDeviceCode?.({ userCode: "ABCD-1234", verificationUri: "https://example.test/device", secretToken: "LEAK-device-token" });
        cb.onProgress("waiting for the browser");
        const code = await cb.onManualCodeInput?.();
        const name = await cb.onPrompt({ message: "Name?", placeholder: "your name" });
        const pick = await cb.onSelect?.({ message: "Pick one", options: [{ id: "a", label: "Alpha" }, { id: "b", label: "Beta" }] });
        if (pick !== "b") throw new Error("expected the choice b, got " + pick);
        return { refresh: "LEAK-refresh-token", access: "LEAK-access-token-" + String(code).length + String(name).length, expires: Date.now() + 3600e3 };
      },
      async refreshToken(c: any) { return c; },
      getApiKey(c: any) { return c.access; },
    },
  });
  pi.registerProvider("fakebad", {
    baseUrl: "http://127.0.0.1:1/v1", api: "openai-completions", models: [{ ...model[0], id: "fb-1", name: "fb-1" }],
    oauth: {
      name: "Fake Bad", isSubscription: true,
      async login(cb: any) {
        const code = await cb.onManualCodeInput?.();
        throw new Error("the provider rejected the code " + code + " (and echoed it)");
      },
      async refreshToken(c: any) { return c; },
      getApiKey(c: any) { return c.access; },
    },
  });
}
`

// events collects what the extension pushes.
type events struct {
	mu  sync.Mutex
	all []Event
}

func collect(g *rig) *events {
	e := &events{}
	go func() {
		for ev := range g.srv.Events() {
			e.mu.Lock()
			e.all = append(e.all, ev)
			e.mu.Unlock()
		}
	}()
	return e
}

// wait returns the first event of a topic after index from whose data matches.
func (e *events) wait(t *testing.T, topic string, d time.Duration, match func(m map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		e.mu.Lock()
		for _, ev := range e.all {
			if ev.Topic != topic {
				continue
			}
			var m map[string]any
			_ = json.Unmarshal(ev.Data, &m)
			if match == nil || match(m) {
				e.mu.Unlock()
				return m
			}
		}
		e.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no %s event within %v; saw: %s", topic, d, e.dump())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (e *events) dump() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, ev := range e.all {
		out = append(out, ev.Topic+" "+string(ev.Data))
	}
	return strings.Join(out, "\n")
}

func authRig(t *testing.T) (*rig, *events) {
	t.Helper()
	dir := t.TempDir()
	ext := filepath.Join(dir, "authext.ts")
	if err := os.WriteFile(ext, []byte(authExt), 0o600); err != nil {
		t.Fatal(err)
	}
	g := start(t, true, "-e", ext)
	if _, err := g.srv.WaitHello(ctxT(t, 30*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	return g, collect(g)
}

func (g *rig) call(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	raw, err := g.srv.Call(ctxT(t, 15*time.Second), method, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func (g *rig) providerStatus(t *testing.T, id string) map[string]any {
	t.Helper()
	res := g.call(t, "auth.providers", nil)
	for _, p := range res["providers"].([]any) {
		pm := p.(map[string]any)
		if pm["id"] == id {
			return pm
		}
	}
	t.Fatalf("provider %s not listed", id)
	return nil
}

func TestAuthLoginIsAdvertisedAndProvidersAreListed(t *testing.T) {
	g, _ := authRig(t)
	h, _ := g.srv.Hello()
	if !h.Has("auth.login") {
		t.Fatalf("auth.login missing: %v", h.Features)
	}
	p := g.providerStatus(t, "fakeoauth")
	if p["oauth"] != true || p["subscription"] != true || p["apiKey"] == true || p["name"] != "Fake Subscription" {
		t.Errorf("fakeoauth = %v", p)
	}
	st := p["status"].(map[string]any)
	if st["configured"] != false {
		t.Errorf("status = %v", st)
	}
	or := g.providerStatus(t, "openrouter")
	if or["apiKey"] != true {
		t.Errorf("openrouter = %v", or)
	}
	cl := g.providerStatus(t, "anthropic")
	if cl["oauth"] != true || cl["apiKey"] != true || cl["subscription"] != true {
		t.Errorf("anthropic = %v", cl)
	}
}

func TestASubscriptionSignInWalksEveryStepAndNeverLeaksACredential(t *testing.T) {
	g, ev := authRig(t)
	before := g.modelIDs(t)
	start := g.call(t, "auth.login.start", map[string]any{"provider": "fakeoauth", "method": "oauth"})
	lid, _ := start["loginId"].(string)
	if lid == "" {
		t.Fatalf("start = %v", start)
	}
	// the link, the device code and progress arrive as events
	u := ev.wait(t, "auth.event", 10*time.Second, func(m map[string]any) bool { return m["type"] == "auth_url" })
	if u["url"] != "https://example.test/authorize?x=1" || u["instructions"] != "Open the page and approve" || u["loginId"] != lid {
		t.Errorf("auth_url = %v", u)
	}
	d := ev.wait(t, "auth.event", 10*time.Second, func(m map[string]any) bool { return m["type"] == "device_code" })
	if d["userCode"] != "ABCD-1234" || d["verificationUri"] != "https://example.test/device" {
		t.Errorf("device_code = %v", d)
	}
	if _, leaked := d["secretToken"]; leaked {
		t.Error("an unknown field of an event must not be forwarded")
	}
	ev.wait(t, "auth.event", 10*time.Second, func(m map[string]any) bool {
		return m["type"] == "progress" && m["message"] == "waiting for the browser"
	})

	// three prompts, each answered
	answer := func(promptType, value string) {
		p := ev.wait(t, "auth.prompt", 10*time.Second, func(m map[string]any) bool { return m["type"] == promptType })
		g.call(t, "auth.login.answer", map[string]any{"loginId": lid, "promptId": p["promptId"], "value": value})
	}
	answer("manual_code", "the-pasted-code")
	name := ev.wait(t, "auth.prompt", 10*time.Second, func(m map[string]any) bool { return m["type"] == "text" })
	if name["message"] != "Name?" || name["placeholder"] != "your name" {
		t.Errorf("text prompt = %v", name)
	}
	g.call(t, "auth.login.answer", map[string]any{"loginId": lid, "promptId": name["promptId"], "value": "Alice"})
	sel := ev.wait(t, "auth.prompt", 10*time.Second, func(m map[string]any) bool { return m["type"] == "select" })
	opts, _ := sel["options"].([]any)
	if len(opts) != 2 || opts[1].(map[string]any)["id"] != "b" || opts[1].(map[string]any)["label"] != "Beta" {
		t.Errorf("select prompt = %v", sel)
	}
	g.call(t, "auth.login.answer", map[string]any{"loginId": lid, "promptId": sel["promptId"], "value": "b"})

	done := ev.wait(t, "auth.done", 10*time.Second, nil)
	if done["ok"] != true || done["loginId"] != lid {
		t.Fatalf("done = %v", done)
	}
	if st := g.providerStatus(t, "fakeoauth")["status"].(map[string]any); st["configured"] != true || st["source"] != "stored" || st["oauth"] != true {
		t.Errorf("status after = %v", st)
	}
	after := g.modelIDs(t)
	if hasID(before, "fo-1") || !hasID(after, "fo-1") {
		t.Errorf("models did not appear without a restart: before %v after %v", before, after)
	}
	all := ev.dump()
	for _, secret := range []string{"LEAK-", "the-pasted-code", "secretToken"} {
		if strings.Contains(all, secret) {
			t.Errorf("an event carries %q:\n%s", secret, all)
		}
	}
}

func hasID(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestAnAPIKeySignInUsesASecretPromptAndStoresTheKey(t *testing.T) {
	g, ev := authRig(t)
	start := g.call(t, "auth.login.start", map[string]any{"provider": "openrouter", "method": "api_key"})
	lid := start["loginId"].(string)
	p := ev.wait(t, "auth.prompt", 10*time.Second, nil)
	if p["type"] != "secret" {
		t.Fatalf("an API key prompt must be marked secret: %v", p)
	}
	const key = "sk-or-v1-THE-TYPED-KEY-123456"
	g.call(t, "auth.login.answer", map[string]any{"loginId": lid, "promptId": p["promptId"], "value": key})
	if done := ev.wait(t, "auth.done", 10*time.Second, nil); done["ok"] != true {
		t.Fatalf("done = %v", done)
	}
	if st := g.providerStatus(t, "openrouter")["status"].(map[string]any); st["configured"] != true || st["source"] != "stored" || st["oauth"] == true {
		t.Errorf("status = %v", st)
	}
	if strings.Contains(ev.dump(), "THE-TYPED-KEY") {
		t.Errorf("the key came back in an event:\n%s", ev.dump())
	}
	// logout removes it
	g.call(t, "auth.logout", map[string]any{"provider": "openrouter"})
	if st := g.providerStatus(t, "openrouter")["status"].(map[string]any); st["configured"] != false {
		t.Errorf("after logout = %v", st)
	}
}

func TestCancellingWhileAPromptIsWaitingStopsTheFlowAndStoresNothing(t *testing.T) {
	g, ev := authRig(t)
	lid := g.call(t, "auth.login.start", map[string]any{"provider": "fakeoauth", "method": "oauth"})["loginId"].(string)
	ev.wait(t, "auth.prompt", 10*time.Second, func(m map[string]any) bool { return m["type"] == "manual_code" })
	g.call(t, "auth.login.cancel", map[string]any{"loginId": lid})
	done := ev.wait(t, "auth.done", 10*time.Second, nil)
	if done["ok"] != false || done["cancelled"] != true {
		t.Errorf("done = %v", done)
	}
	if st := g.providerStatus(t, "fakeoauth")["status"].(map[string]any); st["configured"] != false {
		t.Errorf("a cancelled sign-in stored something: %v", st)
	}
	// another sign-in may start now
	g.call(t, "auth.login.start", map[string]any{"provider": "fakeoauth", "method": "oauth"})
}

func TestOnlyOneSignInRunsAtATime(t *testing.T) {
	g, ev := authRig(t)
	g.call(t, "auth.login.start", map[string]any{"provider": "fakeoauth", "method": "oauth"})
	ev.wait(t, "auth.prompt", 10*time.Second, nil)
	_, err := g.srv.Call(ctxT(t, 10*time.Second), "auth.login.start", map[string]any{"provider": "fakebad", "method": "oauth"})
	if err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Errorf("err = %v", err)
	}
}

func TestAnErrorMessageHasTheTypedValueBlottedOut(t *testing.T) {
	g, ev := authRig(t)
	lid := g.call(t, "auth.login.start", map[string]any{"provider": "fakebad", "method": "oauth"})["loginId"].(string)
	p := ev.wait(t, "auth.prompt", 10*time.Second, nil)
	g.call(t, "auth.login.answer", map[string]any{"loginId": lid, "promptId": p["promptId"], "value": "TYPED-SECRET-CODE"})
	done := ev.wait(t, "auth.done", 10*time.Second, nil)
	msg, _ := done["error"].(string)
	if done["ok"] != false || !strings.Contains(msg, "rejected the code") || strings.Contains(msg, "TYPED-SECRET-CODE") || !strings.Contains(msg, "•••") {
		t.Errorf("done = %v", done)
	}
}

func TestBadRequestsAreRefusedWithAMessage(t *testing.T) {
	g, _ := authRig(t)
	for name, c := range map[string]struct {
		method string
		params map[string]any
		want   string
	}{
		"no provider":   {"auth.login.start", map[string]any{"method": "oauth"}, "required"},
		"a bad method":  {"auth.login.start", map[string]any{"provider": "fakeoauth", "method": "magic"}, "required"},
		"unknown login": {"auth.login.answer", map[string]any{"loginId": "L99", "promptId": "p1", "value": "x"}, "no sign-in is waiting"},
		"logout nobody": {"auth.logout", map[string]any{}, "required"},
	} {
		_, err := g.srv.Call(ctxT(t, 10*time.Second), c.method, c.params)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	// cancelling a login that is not running is harmless
	g.call(t, "auth.login.cancel", map[string]any{"loginId": "L99"})
}

func TestTheExtensionNeverWritesToStdoutOrLogsAnything(t *testing.T) {
	src, err := os.ReadFile("../../extension/creampi-bridge.ts")
	if err != nil {
		t.Fatal(err)
	}
	// comments may name what is forbidden; code may not use it
	var code []string
	for _, ln := range strings.Split(string(src), "\n") {
		if i := strings.Index(ln, "//"); i >= 0 {
			ln = ln[:i]
		}
		code = append(code, ln)
	}
	src = []byte(strings.Join(code, "\n"))
	for _, bad := range []string{"console.log", "console.info", "console.debug", "console.error", "process.stdout", "process.stderr"} {
		if strings.Contains(string(src), bad) {
			t.Errorf("the extension uses %s: stdout is Pi's protocol stream", bad)
		}
	}
}

// A Pi whose runtime lacks the sign-in internals (or has them under other names) must not be offered
// the feature. This extension takes login away from the runtime before the bridge says hello.
const noLoginExt = `
export default function (pi: any) {
  pi.on("session_start", async (_e: any, ctx: any) => {
    const rt = ctx?.modelRegistry?.runtime;
    Object.defineProperty(Object.getPrototypeOf(rt), "login", { value: undefined, configurable: true, writable: true });
  });
}
`

func TestAPiWithoutTheSignInAPIIsNotOfferedTheFeature(t *testing.T) {
	dir := t.TempDir()
	ext := filepath.Join(dir, "nologin.ts")
	if err := os.WriteFile(ext, []byte(noLoginExt), 0o600); err != nil {
		t.Fatal(err)
	}
	// the patch must land before the bridge's greeting leaves, so the test extension is loaded
	// first: the bridge is added after the extras here
	e := newRigWithExtensionsFirst(t, ext)
	h, err := e.srv.WaitHello(ctxT(t, 30*time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	if h.Has("auth.login") {
		t.Errorf("auth.login must not be offered without runtime.login: %v", h.Features)
	}
	for _, f := range []string{"inventory", "note.add"} {
		if !h.Has(f) {
			t.Errorf("the rest of the bridge must still work: %s missing", f)
		}
	}
	_, err = e.srv.Call(ctxT(t, 10*time.Second), "auth.providers", nil)
	if err == nil || !strings.Contains(err.Error(), "no sign-in API") {
		t.Errorf("a direct call must be refused with a reason: %v", err)
	}
}

// newRigWithExtensionsFirst starts Pi with the given extensions loaded before the bridge, so they
// can change what the bridge sees when it greets.
func newRigWithExtensionsFirst(t *testing.T, exts ...string) *rig {
	t.Helper()
	e := harness.New(t)
	srv, err := Listen(filepath.Join(e.Root, "run"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	file := filepath.Join(e.Root, "creampi-bridge.ts")
	if err := os.WriteFile(file, extension.Bridge, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--no-skills", "--provider", "fake", "--model", "fake-1"}
	for _, x := range exts {
		args = append(args, "-e", x)
	}
	args = append(args, "-e", file)
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: append(pi.ChildEnv(e.Environ()), srv.Env()...), Args: args,
		Target:   pi.Target{New: true, ID: pi.NewID()},
		QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop() })
	return &rig{e: e, srv: srv, r: r}
}
