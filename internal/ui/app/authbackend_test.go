package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

// A fake subscription whose login asks for one code and then fails if it is not the right one, so
// the same run covers success, a rejected value and cancel.
const loginExt = `
export default function (pi: any) {
  pi.registerProvider("fakeoauth", {
    baseUrl: "http://127.0.0.1:1/v1", api: "openai-completions",
    models: [{ id: "fo-1", name: "fo-1", reasoning: false, input: ["text"], cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 100000, maxTokens: 1000 }],
    oauth: {
      name: "Fake Subscription", isSubscription: true,
      async login(cb: any) {
        cb.onAuth({ url: "https://example.test/authorize", instructions: "Approve it" });
        const code = await cb.onManualCodeInput?.();
        if (code !== "right-code-1234") throw new Error("the provider rejected " + code);
        return { refresh: "r", access: "a", expires: Date.now() + 3600e3 };
      },
      async refreshToken(c: any) { return c; },
      getApiKey(c: any) { return c.access; },
    },
  });
}
`

func realBackend(t *testing.T) (RunnerBackend, <-chan bridge.Event) {
	t.Helper()
	e := harness.New(t)
	srv, err := bridge.Listen(filepath.Join(e.Root, "run"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	file := filepath.Join(e.Root, "creampi-bridge.ts")
	ext := filepath.Join(e.Root, "login.ts")
	if err := os.WriteFile(file, extension.Bridge, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ext, []byte(loginExt), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: append(pi.ChildEnv(e.Environ()), srv.Env()...),
		Args:     []string{"--no-skills", "--provider", "fake", "--model", "fake-1", "-e", file, "-e", ext},
		Target:   pi.Target{New: true, ID: pi.NewID()},
		QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := srv.WaitHello(ctx, 0); err != nil {
		t.Fatal(err)
	}
	return RunnerBackend{R: r, Bridge: srv}, srv.Events()
}

func nextEvent(t *testing.T, ch <-chan bridge.Event, topic string) map[string]any {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Topic != topic {
				continue
			}
			var m map[string]any
			_ = json.Unmarshal(ev.Data, &m)
			return m
		case <-deadline:
			t.Fatalf("no %s event", topic)
		}
	}
}

func TestTheBackendSignsInThroughTheBridgeAndNoStringHoldsTheAnswer(t *testing.T) {
	be, events := realBackend(t)
	if !be.CanLogin() {
		t.Fatal("the real extension must offer auth.login")
	}
	ctx := context.Background()
	provs, err := be.AuthProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, p := range provs {
		if p.ID == "fakeoauth" {
			found = p.OAuth && p.Subscription && p.Name == "Fake Subscription" && !p.Status.Configured
		}
	}
	if !found {
		t.Fatalf("fakeoauth not listed as expected: %+v", provs)
	}

	// a wrong value is rejected by the provider, and its error text must not repeat it
	const wrong = "wrong-code-SECRET-9876"
	id, err := be.AuthLogin(ctx, "fakeoauth", "oauth")
	if err != nil || id == "" {
		t.Fatalf("login: %q %v", id, err)
	}
	if ev := nextEvent(t, events, "auth.event"); ev["type"] != "auth_url" || ev["loginId"] != id {
		t.Fatalf("event = %v", ev)
	}
	pr := nextEvent(t, events, "auth.prompt")
	if err := be.AuthAnswer(ctx, id, pr["promptId"].(string), wrong); err != nil {
		t.Fatal(err)
	}
	done := nextEvent(t, events, "auth.done")
	if done["ok"] != false {
		t.Fatalf("done = %v", done)
	}
	msg, _ := done["error"].(string)
	if strings.Contains(msg, "SECRET-9876") || !strings.Contains(msg, "rejected") {
		t.Errorf("the error repeats the typed value or lost its reason: %q", msg)
	}

	// the right one works and the provider is then signed in
	id, err = be.AuthLogin(ctx, "fakeoauth", "oauth")
	if err != nil {
		t.Fatal(err)
	}
	pr = nextEvent(t, events, "auth.prompt")
	if err := be.AuthAnswer(ctx, id, pr["promptId"].(string), "right-code-1234"); err != nil {
		t.Fatal(err)
	}
	if done := nextEvent(t, events, "auth.done"); done["ok"] != true {
		t.Fatalf("done = %v", done)
	}
	provs, _ = be.AuthProviders(ctx)
	for _, p := range provs {
		if p.ID == "fakeoauth" && (!p.Status.Configured || !p.Status.OAuth || p.Status.Source != "stored") {
			t.Errorf("after sign-in: %+v", p.Status)
		}
	}

	// cancel, then logout
	id, _ = be.AuthLogin(ctx, "fakeoauth", "oauth")
	nextEvent(t, events, "auth.prompt")
	if err := be.AuthCancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	if done := nextEvent(t, events, "auth.done"); done["cancelled"] != true {
		t.Errorf("done = %v", done)
	}
	if err := be.AuthLogout(ctx, "fakeoauth"); err != nil {
		t.Fatal(err)
	}
	provs, _ = be.AuthProviders(ctx)
	for _, p := range provs {
		if p.ID == "fakeoauth" && p.Status.Configured {
			t.Error("logout left the provider signed in")
		}
	}

	// an answer for nothing is an error whose text never contains the value
	err = be.AuthAnswer(ctx, "L99", "p1", "VALUE-THAT-MUST-NOT-LEAK")
	if err == nil || strings.Contains(err.Error(), "VALUE-THAT-MUST-NOT-LEAK") {
		t.Errorf("err = %v", err)
	}
}

func TestWithoutABridgeEveryAuthCallSaysSo(t *testing.T) {
	be := RunnerBackend{}
	ctx := context.Background()
	if be.CanLogin() {
		t.Error("no bridge, no sign-in")
	}
	if _, err := be.AuthProviders(ctx); err != bridge.ErrNoBridge {
		t.Errorf("providers: %v", err)
	}
	if _, err := be.AuthLogin(ctx, "x", "oauth"); err != bridge.ErrNoBridge {
		t.Errorf("login: %v", err)
	}
	if err := be.AuthAnswer(ctx, "L1", "p1", "SECRET-VALUE"); err != bridge.ErrNoBridge || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("answer: %v", err)
	}
	if be.AuthCancel(ctx, "L1") != bridge.ErrNoBridge || be.AuthLogout(ctx, "x") != bridge.ErrNoBridge {
		t.Error("cancel and logout need the bridge")
	}
}
