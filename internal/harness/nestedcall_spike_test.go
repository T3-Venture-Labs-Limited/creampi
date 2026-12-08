package harness_test

// Spike: does a session whose model comes from an extension-registered provider
// break titles today, and can an extension inside the running Pi make a nested model call with that
// provider while a turn is streaming? Finding: it can, through ctx.modelRegistry inside the running Pi.

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/title"
)

// spikeExtension registers the provider "extfake" (the fake model, but only through an extension) and
// a command that makes one nested call through ctx.modelRegistry.streamSimple and writes the result.
const spikeExtension = `
import { writeFileSync } from "node:fs";
export default function (pi) {
  pi.registerProvider("extfake", {
    name: "Ext Fake", baseUrl: process.env.SPIKE_URL, apiKey: "fake", api: "openai-completions",
    models: [{ type: "chat", id: "ext-1", name: "ext-1", reasoning: false, input: ["text"],
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 100000, maxTokens: 1000 }],
  });
  pi.registerCommand("spike-nested", {
    handler: async (_args, ctx) => {
      const busy = !ctx.isIdle();
      const out = { busy, text: "", stop: "", error: "" };
      try {
        const model = ctx.modelRegistry.find("extfake", "ext-1");
        const stream = ctx.modelRegistry.streamSimple(model, {
          systemPrompt: "spike", messages: [{ role: "user", content: [{ type: "text", text: "hello" }], timestamp: Date.now() }],
        });
        let deltas = "";
        for await (const ev of stream) if (ev.type === "text_delta") deltas += ev.delta;
        const msg = await stream.result();
        out.text = deltas; out.stop = msg.stopReason; out.error = msg.errorMessage || "";
      } catch (e) { out.error = String(e); }
      writeFileSync(process.env.SPIKE_OUT, JSON.stringify(out));
    },
  });
}
`

func spikeEnv(t *testing.T) (*harness.Env, []string, string) {
	e := harness.New(t)
	e.Fake.SlowDelay = 400 * time.Millisecond
	dir := filepath.Join(e.AgentDir, "extensions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spike-provider.ts"), []byte(spikeExtension), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(e.Root, "spike-out.json")
	return e, append(e.Environ(), "SPIKE_URL="+e.Fake.URL(), "SPIKE_OUT="+out), out
}

// Today: a title asked of a model from an extension-registered provider fails, because the title Pi
// runs with -ne. The same model from models.json works (control).
func TestSpikeTitleFailsForAnExtensionProvider(t *testing.T) {
	pi := harness.PiPath(t)
	e, env, _ := spikeEnv(t)
	o := title.Options{PiPath: pi, Cwd: e.WorkDir, Env: env, Timeout: 60 * time.Second}

	o.Model = "fake/fake-1"
	if got, err := title.Generate(context.Background(), o, title.FirstPrompt, "fix the login redirect"); err != nil || got == "" {
		t.Fatalf("control: models.json provider should title: %q %v", got, err)
	}
	o.Model = "extfake/ext-1"
	if got, err := title.Generate(context.Background(), o, title.FirstPrompt, "fix the login redirect"); err == nil {
		t.Fatalf("expected today's title to fail for an extension provider, got %q", got)
	}
}

// Wanted: inside the running Pi, an extension's nested streamSimple call answers with the extension
// provider while a turn is streaming, and the turn still finishes.
func TestSpikeNestedCallDuringAStreamingTurn(t *testing.T) {
	pi := harness.PiPath(t)
	e, env, outFile := spikeEnv(t)
	cmd := exec.Command(pi, "--mode", "rpc", "--no-skills", "--no-session", "--provider", "extfake", "--model", "ext-1")
	cmd.Dir, cmd.Env = e.WorkDir, env
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	lines := make(chan map[string]any, 512)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				lines <- m
			}
		}
		close(lines)
	}()
	io.WriteString(stdin, `{"id":"p","type":"prompt","message":"SLOW"}`+"\n")

	sent, ended := false, false
	deadline := time.After(60 * time.Second)
	for !ended {
		select {
		case m, ok := <-lines:
			if !ok {
				t.Fatal("pi exited early")
			}
			switch m["type"] {
			case "message_update":
				if !sent {
					sent = true
					io.WriteString(stdin, `{"id":"n","type":"prompt","message":"/spike-nested"}`+"\n")
				}
			case "response":
				if m["success"] != true {
					t.Fatalf("command failed: %v", m)
				}
			case "agent_end":
				ended = true
			}
		case <-deadline:
			t.Fatal("timed out")
		}
	}
	var res struct {
		Busy              bool
		Text, Stop, Error string
	}
	for i := 0; i < 100; i++ { // the nested call can finish after the turn
		if b, err := os.ReadFile(outFile); err == nil && json.Unmarshal(b, &res) == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("nested call: %+v", res)
	if !res.Busy || res.Error != "" || !strings.Contains(res.Text, "ok") {
		t.Fatalf("nested call during a streaming turn: %+v", res)
	}
}

// Today: a side question with a model from an extension-registered provider gets no answer, because the
// side Pi runs with -ne. The same question with the models.json provider is answered (control).
func TestSpikeSideQuestionFailsForAnExtensionProvider(t *testing.T) {
	pi := harness.PiPath(t)
	e, env, _ := spikeEnv(t)
	ask := func(model string) (string, error) {
		s, err := btw.Start(btw.Options{PiPath: pi, Cwd: e.WorkDir, Env: env, Model: model, StateDir: e.Root})
		if err != nil {
			return "", err
		}
		defer s.Close()
		ch, err := s.Ask(context.Background(), "hello")
		if err != nil {
			return "", err
		}
		var last btw.Update
		for u := range ch {
			last = u
		}
		return last.Text, last.Err
	}
	if got, err := ask("fake/fake-1"); err != nil || !strings.Contains(got, "ok") {
		t.Fatalf("control: %q %v", got, err)
	}
	got, err := ask("extfake/ext-1")
	t.Logf("extension provider: text=%q err=%v", got, err)
	if err == nil && strings.Contains(got, "ok") {
		t.Fatal("expected today's side question to fail for an extension provider")
	}
}
