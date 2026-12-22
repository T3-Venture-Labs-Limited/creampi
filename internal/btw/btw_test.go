package btw

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

func msg(role, text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"role": role, "content": []map[string]any{{"type": "text", "text": text}}})
	return b
}

func TestRecentKeepsTheLastFourTextMessagesAndNothingElse(t *testing.T) {
	in := []json.RawMessage{
		msg("user", "one"), msg("assistant", "two"),
		json.RawMessage(`{"role":"toolResult","content":[{"type":"text","text":"TOOL OUTPUT"}]}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"SECRET THOUGHT"},{"type":"toolCall","name":"bash"},{"type":"text","text":"three"}]}`),
		msg("user", "four"), msg("assistant", "five"),
		json.RawMessage(`{"role":"user","content":"plain string six"}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"toolCall","name":"read"}]}`), // no text: skipped
	}
	got := Recent(in)
	var texts []string
	for _, m := range got {
		texts = append(texts, m.Role+":"+m.Text)
	}
	want := "assistant:three|user:four|assistant:five|user:plain string six"
	if strings.Join(texts, "|") != want {
		t.Fatalf("%v", texts)
	}
	all := SystemText(got)
	for _, leak := range []string{"TOOL OUTPUT", "SECRET THOUGHT", "bash"} {
		if strings.Contains(all, leak) {
			t.Errorf("%q leaked into the context", leak)
		}
	}
}

func TestRecentIsCappedAt4000CharactersKeepingTheNewest(t *testing.T) {
	big := strings.Repeat("x", 3000)
	got := Recent([]json.RawMessage{msg("user", "OLD"+big), msg("assistant", big+"NEW"), msg("user", big+"NEWEST")})
	total := 0
	for _, m := range got {
		total += len(m.Text)
	}
	if total > ContextChars+len("…")*len(got) {
		t.Fatalf("%d characters", total)
	}
	last := got[len(got)-1].Text
	if !strings.HasSuffix(last, "NEWEST") {
		t.Fatalf("the newest message must survive: %q", last[len(last)-10:])
	}
	for _, m := range got {
		if strings.Contains(m.Text, "OLD") {
			t.Fatal("the oldest text should be the first to go")
		}
	}
	if len(Recent(nil)) != 0 {
		t.Fatal("no messages, no context")
	}
}

func TestArgsAreReadOnlyAndSessionless(t *testing.T) {
	a := strings.Join(Args(Options{Model: "anthropic/claude"}, "/ctx.md", "/g.ts"), " ")
	for _, want := range []string{"--mode rpc", "--no-session", "-ne", "--no-skills", "--tools read,grep,find,ls", "--exclude-tools bash,edit,write,mcp__*", "--model anthropic/claude", "--append-system-prompt /ctx.md"} {
		if !strings.Contains(a, want) {
			t.Errorf("args lack %q: %s", want, a)
		}
	}
	if strings.Count(a, " -e ") != 1 || !strings.Contains(a, "-ne -e /g.ts") {
		t.Errorf("the side Pi loads its guard and no other extension: %s", a)
	}
	if b := strings.Join(Args(Options{}, "/c", "/g"), " "); strings.Contains(b, "--model") {
		t.Errorf("no model: %s", b)
	}
}

// Task 4.1 under the harness with real Pi: the side Pi is offered only the
// read-only tools, answers, and leaves the main session file byte for byte as it was.
func TestSidePiIsReadOnlyAndLeavesTheMainSessionUntouched(t *testing.T) {
	e := harness.New(t)
	main, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: pi.ChildEnv(e.Environ()),
		Args:   []string{"--no-skills", "--provider", "fake", "--model", "fake-1"},
		Target: pi.Target{New: true, ID: pi.NewID()}, QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer main.Stop()
	if _, err := main.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "remember MAIN-CONTEXT-MARKER"}); err != nil {
		t.Fatal(err)
	}
	waitSettled(t, main)
	file := main.SessionFile()
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sessions := listDir(t, filepath.Dir(file))
	msgsResp, err := main.Client().Call(context.Background(), map[string]any{"type": "get_messages"})
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Messages []json.RawMessage `json:"messages"`
	}
	_ = json.Unmarshal(msgsResp.Data, &d)

	reqsBefore := len(e.Fake.Requests())
	side, err := Start(Options{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Model: "fake/fake-1",
		Env: pi.ChildEnv(e.Environ()), StateDir: filepath.Join(e.Root, "state"), Messages: d.Messages,
	})
	if err != nil {
		t.Fatal(err)
	}
	// the context file is private
	if st, err := os.Stat(side.ContextFile()); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("context file: %v %v", st, err)
	}
	ch, err := side.Ask(context.Background(), "what did I ask about?")
	if err != nil {
		t.Fatal(err)
	}
	var last Update
	for u := range ch {
		last = u
	}
	if last.Err != nil || !last.Done || last.Text == "" {
		t.Fatalf("answer: %+v", last)
	}

	// what the model was offered by the side Pi
	reqs := e.Fake.Requests()
	if len(reqs) <= reqsBefore {
		t.Fatal("the side Pi made no model request")
	}
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Function struct{ Name string } `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(reqs[len(reqs)-1], &body); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range body.Tools {
		names = append(names, tl.Function.Name)
	}
	if strings.Join(sorted(names), ",") != "find,grep,ls,read" {
		t.Fatalf("the side Pi offers %v", names)
	}
	sys := ""
	for _, m := range body.Messages {
		if m.Role == "system" {
			sys += string(m.Content)
		}
	}
	if !strings.Contains(sys, "MAIN-CONTEXT-MARKER") || !strings.Contains(sys, "side question") {
		t.Fatalf("the side Pi did not get the conversation context")
	}

	ctxFile := side.ContextFile()
	side.Close()
	if _, err := os.Stat(ctxFile); !os.IsNotExist(err) {
		t.Fatal("the context file must be deleted when the dialog closes")
	}
	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Fatal("the main session file changed")
	}
	if now := listDir(t, filepath.Dir(file)); strings.Join(now, ",") != strings.Join(sessions, ",") {
		t.Fatalf("session files changed: %v -> %v", sessions, now)
	}
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func waitSettled(t *testing.T, r *proc.Runner) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case rec, ok := <-r.Client().Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if rec.Type == "agent_settled" {
				return
			}
		case <-deadline:
			t.Fatal("timeout")
		}
	}
}

// The separate Pi has no companion extension, so its own guard keeps it out of creampi's state folder.
func TestTheSidePiCannotReadTheSecretsFile(t *testing.T) {
	e := harness.New(t)
	private := filepath.Join(e.Root, "state", "creampi")
	secret := filepath.Join(private, "secrets", "default.env")
	if err := os.MkdirAll(filepath.Dir(secret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("TOKEN=hush-hush-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(e.WorkDir, "open.txt")
	if err := os.WriteFile(open, []byte("nothing private here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	side, err := Start(Options{PiPath: harness.PiPath(t), Cwd: e.WorkDir, Model: "fake/fake-1", Env: pi.ChildEnv(e.Environ()),
		StateDir: filepath.Join(private, "btw"), Private: private})
	if err != nil {
		t.Fatal(err)
	}
	defer side.Close()
	sent := func(question string) string {
		t.Helper()
		from := len(e.Fake.Requests())
		ch, err := side.Ask(context.Background(), question)
		if err != nil {
			t.Fatal(err)
		}
		for range ch {
		}
		var all strings.Builder
		for _, r := range e.Fake.Requests()[from:] {
			all.Write(r)
		}
		return all.String()
	}
	if got := sent(`CALL read {"path":"` + open + `"}`); !strings.Contains(got, "nothing private here") {
		t.Fatal("setup: an ordinary file is read")
	}
	for _, q := range []string{`CALL read {"path":"` + secret + `"}`, `CALL grep {"pattern":"TOKEN","path":"` + e.Root + `"}`, `CALL grep {"pattern":"TOKEN","path":"` + private + `"}`} {
		if got := sent(q); strings.Contains(got, "hush-hush-value") {
			t.Errorf("%s: the secret went to the model", q)
		} else if !strings.Contains(got, "private and cannot be read") {
			t.Errorf("%s: it was not refused", q)
		}
	}
}
