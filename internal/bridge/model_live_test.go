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

	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/title"
)

// Model calls through the companion in a real Pi.

// withExtensionProvider registers "extfake/ext-1", the fake model reachable only through an extension.
func withExtensionProvider() harness.Option {
	return func(e *harness.Env) {
		dir := filepath.Join(e.AgentDir, "extensions")
		_ = os.MkdirAll(dir, 0o700)
		src := `export default function (pi) {
  pi.registerProvider("extfake", {
    name: "Ext Fake", baseUrl: "` + e.Fake.URL() + `", apiKey: "fake", api: "openai-completions",
    models: [{ type: "chat", id: "ext-1", name: "ext-1", reasoning: false, input: ["text"],
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 100000, maxTokens: 1000 }],
  });
}
`
		_ = os.WriteFile(filepath.Join(dir, "ext-provider.ts"), []byte(src), 0o600)
	}
}

func messageCount(t *testing.T, g *rig) int {
	t.Helper()
	resp, err := g.r.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Messages []json.RawMessage `json:"messages"`
	}
	_ = json.Unmarshal(resp.Data, &d)
	return len(d.Messages)
}

func TestModelCallStreamsDuringATurnAndLeavesTheSessionAlone(t *testing.T) {
	g := start(t, true)
	g.e.Fake.SlowDelay = 300 * time.Millisecond
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	before := messageCount(t, g)
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "SLOW"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, g.r, "message_update") // the turn is streaming now

	var mu sync.Mutex
	var deltas []string
	text, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "fake/fake-1", System: "be brief",
		Messages: []ModelMessage{{Role: "user", Text: "hello"}}}, func(s string) { mu.Lock(); deltas = append(deltas, s); mu.Unlock() })
	if err != nil || text != "ok" {
		t.Fatalf("answer %q %v", text, err)
	}
	mu.Lock()
	if len(deltas) == 0 || deltas[len(deltas)-1] != "ok" {
		t.Errorf("deltas %q", deltas)
	}
	mu.Unlock()
	waitSettled(t, g.r)
	// Pi records its system prompt when the first turn starts; besides it only the turn's own user and
	// assistant messages are new, and nothing of the side call is in the session
	resp, _ := g.r.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	var d struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(resp.Data, &d)
	var roles []string
	for _, m := range d.Messages[before:] {
		if m.Role != "system" {
			roles = append(roles, m.Role)
		}
	}
	if strings.Join(roles, ",") != "user,assistant" || strings.Contains(string(resp.Data), "be brief") || strings.Contains(string(resp.Data), "hello") {
		t.Fatalf("the session changed beyond the turn: %v %s", roles, resp.Data)
	}
}

func TestModelCallToolsAreOnlyPisReadOnlyOnes(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.e.WorkDir, "notes.txt"), []byte("marker-4721\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(q string) string {
		t.Helper()
		n := len(g.e.Fake.Requests())
		text, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "fake/fake-1", Tools: true,
			Messages: []ModelMessage{{Role: "user", Text: q}}}, nil)
		if err != nil || text != "ok" {
			t.Fatalf("%s: %q %v", q, text, err)
		}
		reqs := g.e.Fake.Requests()[n:]
		if len(reqs) != 2 {
			t.Fatalf("%s: %d model requests, want the call and the answer after the tool", q, len(reqs))
		}
		return string(reqs[1])
	}
	if body := ask(`CALL read {"path":"notes.txt"}`); !strings.Contains(body, "marker-4721") {
		t.Fatalf("read did not run: %s", body)
	}
	if body := ask(`CALL ls {}`); !strings.Contains(body, "notes.txt") {
		t.Fatalf("ls did not run: %s", body)
	}
	for _, q := range []string{`CALL write {"path":"made.txt","content":"x"}`, `CALL bash {"command":"touch made-by-bash"}`, `CALL edit {}`} {
		if body := ask(q); !strings.Contains(body, "only read, grep, find and ls") {
			t.Fatalf("%s was not refused: %s", q, body)
		}
	}
	for _, f := range []string{"made.txt", "made-by-bash"} {
		if _, err := os.Stat(filepath.Join(g.e.WorkDir, f)); err == nil {
			t.Fatalf("%s was created", f)
		}
	}
	// the tools offered to the model are exactly the four
	var req struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	reqs := g.e.Fake.Requests()
	_ = json.Unmarshal(reqs[len(reqs)-1], &req)
	var names []string
	for _, tl := range req.Tools {
		names = append(names, tl.Function.Name)
	}
	if strings.Join(names, ",") != "read,grep,find,ls" {
		t.Fatalf("tools offered: %v", names)
	}
}

func TestTitlesAndSideQuestionsWorkWithAnExtensionProvider(t *testing.T) {
	g := startWith(t, []harness.Option{withExtensionProvider()}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	raw, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "extfake/ext-1",
		Messages: []ModelMessage{{Role: "user", Text: title.Prompt(title.FirstPrompt, "fix the login redirect")}}}, nil)
	if err != nil || title.Clean(raw) == "" {
		t.Fatalf("title: %q %v", raw, err)
	}
	answer, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "extfake/ext-1", System: btw.SystemText(nil), Tools: true,
		Messages: []ModelMessage{{Role: "user", Text: "what is this?"}}}, nil)
	if err != nil || answer != "ok" {
		t.Fatalf("side question: %q %v", answer, err)
	}
	if _, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "nope/none"}, nil); err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("unknown model: %v", err)
	}
}

// The side question's tools get the same protection as the agent's: creampi's state folder (the
// secrets) is refused, and secret values in what a tool returns never reach the model.
func TestModelCallToolsKeepSecretsOut(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	guard := filepath.Join(g.e.Root, "state", "creampi", "secrets")
	if err := os.MkdirAll(guard, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(guard, "default.env"), []byte("MY_API_TOKEN=supersecretvalue123\n"), 0o600)
	_ = os.WriteFile(filepath.Join(g.e.WorkDir, "leak.txt"), []byte("the token is supersecretvalue123\n"), 0o600)
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "env.sync", map[string]any{
		"set": map[string]string{"MY_API_TOKEN": "supersecretvalue123"}, "base": map[string]any{"MY_API_TOKEN": nil}, "guard": guard,
	}); err != nil {
		t.Fatal(err)
	}
	ask := func(q string) string {
		t.Helper()
		n := len(g.e.Fake.Requests())
		if _, err := g.srv.Complete(ctxT(t, 30*time.Second), ModelCall{Model: "fake/fake-1", Tools: true,
			Messages: []ModelMessage{{Role: "user", Text: q}}}, nil); err != nil {
			t.Fatal(err)
		}
		return string(g.e.Fake.Requests()[n+1])
	}
	if body := ask(`CALL read {"path":"` + filepath.Join(guard, "default.env") + `"}`); !strings.Contains(body, "secrets folder is private") || strings.Contains(body, "supersecretvalue123") {
		t.Fatalf("the secrets file was read: %s", body)
	}
	if body := ask(`CALL read {"path":"leak.txt"}`); strings.Contains(body, "supersecretvalue123") || !strings.Contains(body, "MY_API_TOKEN") {
		t.Fatalf("a secret value reached the model: %s", body)
	}
}
