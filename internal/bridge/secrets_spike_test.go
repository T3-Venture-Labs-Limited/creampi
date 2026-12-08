package bridge

import (
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests record what Pi 1.3.0 does with environment variables set inside its process, the
// assumptions behind profile secrets. If Pi changes, they fail first.

const spikeSecret = "sk-spike-0123456789abcdef"

// spikeExt is a small extension: spike_set puts a variable in process.env while Pi runs;
// with redact it also rewrites tool results and finished messages, and it records which hooks fire.
func spikeExt(t *testing.T, redact bool) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "hooks.log")
	src := fmt.Sprintf(`import { Type } from "typebox";
import * as fs from "node:fs";
export default function (pi: any) {
  const SECRET = %q, LOG = %q, REDACT = %v;
  const note = (s: string) => fs.appendFileSync(LOG, s + "\n");
  const hide = (s: string) => s.split(SECRET).join("‹SPIKE_TOKEN›");
  pi.registerTool({
    name: "spike_set", label: "spike", description: "sets SPIKE_TOKEN in the Pi process",
    parameters: Type.Object({}),
    async execute() { process.env.SPIKE_TOKEN = SECRET; return { content: [{ type: "text", text: "set" }], details: {} }; },
  });
  pi.on("tool_result", async (event: any) => {
    note("tool_result " + event.toolName);
    if (!REDACT) return undefined;
    const content = (event.content ?? []).map((c: any) => (c.type === "text" ? { ...c, text: hide(c.text) } : c));
    return { content, details: event.details };
  });
  pi.on("message_end", async (event: any) => {
    note("message_end " + (event.message?.role ?? "?"));
    return undefined;
  });
  pi.on("user_bash", async (event: any) => { note("user_bash " + event.command); return undefined; });
  pi.on("session_before_compact", async (event: any) => {
    const prep = event.preparation ?? {};
    note("session_before_compact keys=" + Object.keys(prep).join(","));
    if (!REDACT) return undefined;
    for (const key of ["messagesToSummarize", "turnPrefixMessages"]) {
      if (Array.isArray(prep[key])) prep[key] = deepRedact(prep[key]);
    }
    return undefined;
  });
  const deepRedact = (x: any): any => (typeof x === "string" ? hide(x) : Array.isArray(x) ? x.map(deepRedact) : x && typeof x === "object" ? Object.fromEntries(Object.entries(x).map(([k, v]) => [k, deepRedact(v)])) : x);
  const deep = (x: any): any => (typeof x === "string" ? hide(x) : Array.isArray(x) ? x.map(deep) : x && typeof x === "object" ? Object.fromEntries(Object.entries(x).map(([k, v]) => [k, deep(v)])) : x);
  pi.on("context", async (event: any) => {
    if (!REDACT) return undefined;
    note("context " + (event.messages?.length ?? 0));
    return { messages: deep(event.messages) };
  });
}
`, spikeSecret, log, redact)
	p := filepath.Join(dir, "spike.ts")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func lastRequests(g *rig) string {
	var b strings.Builder
	for _, r := range g.e.Fake.Requests() {
		b.Write(r)
		b.WriteByte('\n')
	}
	return b.String()
}

func hooks(ext string) string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(ext), "hooks.log"))
	return string(b)
}

// (a) and (b): a variable set in process.env after Pi started is seen by the next bash tool call and by a user `!` command.
func TestAVariableSetInTheProcessLaterReachesTheBashToolAndUserBash(t *testing.T) {
	ext := spikeExt(t, false)
	g := start(t, false, "-e", ext)
	prompt(t, g, `CALL spike_set {}`)
	prompt(t, g, `CALL bash {"command":"printenv SPIKE_TOKEN"}`)
	if !strings.Contains(lastRequests(g), spikeSecret) {
		t.Fatalf("the bash tool did not see a variable set after startup; hooks:\n%s", hooks(ext))
	}
	if got := g.bash(t, "printenv SPIKE_TOKEN"); got != spikeSecret {
		t.Errorf("a user !command printed %q", got)
	}
	t.Logf("hooks seen:\n%s", hooks(ext))
}

// (c): tool_result and message_end handlers can keep the value out of what the model gets next and out of the session file.
func TestAToolResultHandlerKeepsTheValueOutOfTheNextRequestAndTheSessionFile(t *testing.T) {
	ext := spikeExt(t, true)
	g := start(t, false, "-e", ext)
	prompt(t, g, `CALL spike_set {}`)
	prompt(t, g, `CALL bash {"command":"printenv SPIKE_TOKEN"}`)
	reqs := lastRequests(g)
	if strings.Contains(reqs, spikeSecret) {
		t.Fatal("the value reached the model")
	}
	if !strings.Contains(reqs, "‹SPIKE_TOKEN›") {
		t.Errorf("no placeholder in the requests; hooks:\n%s", hooks(ext))
	}
	time.Sleep(300 * time.Millisecond)
	b, err := os.ReadFile(g.r.SessionFile())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), spikeSecret) {
		t.Errorf("the value is in the session file")
	}
	// the user's own !command output is not a tool result: record what the session holds for it
	_ = g.bash(t, "printenv SPIKE_TOKEN")
	time.Sleep(300 * time.Millisecond)
	b, _ = os.ReadFile(g.r.SessionFile())
	t.Logf("after a user !command the session file holds the value: %v; hooks:\n%s", strings.Contains(string(b), spikeSecret), hooks(ext))
}

// (c2): which RPC events creampi would receive still carry the value when only tool_result/message_end are redacted.
func TestWhichRPCEventsStillCarryTheValueWhenToolResultIsRedacted(t *testing.T) {
	ext := spikeExt(t, true)
	g := start(t, false, "-e", ext)
	prompt(t, g, `CALL spike_set {}`)
	if _, err := g.r.Client().Call(t.Context(), map[string]any{"type": "prompt", "message": `CALL bash {"command":"printenv SPIKE_TOKEN"}`}); err != nil {
		t.Fatal(err)
	}
	leaks := map[string]int{}
	deadline := time.After(30 * time.Second)
loop:
	for {
		select {
		case rec, ok := <-g.r.Client().Events():
			if !ok {
				break loop
			}
			if strings.Contains(string(rec.Raw), spikeSecret) {
				leaks[rec.Type]++
			}
			if rec.Type == "agent_settled" {
				break loop
			}
		case <-deadline:
			t.Fatal("timeout")
		}
	}
	t.Logf("RPC event types that still carried the value: %v", leaks)
	if leaks["message_end"] > 0 || leaks["turn_end"] > 0 || leaks["agent_end"] > 0 {
		t.Errorf("finished messages carry the value: %v", leaks)
	}
}

// (c3): a context handler keeps even a user's own !command output away from the model's next request.
func TestAContextHandlerKeepsAUserBashOutputAwayFromTheModel(t *testing.T) {
	ext := spikeExt(t, true)
	g := start(t, false, "-e", ext)
	prompt(t, g, `CALL spike_set {}`)
	if got := g.bash(t, "printenv SPIKE_TOKEN"); got != spikeSecret {
		t.Fatalf("setup: %q", got)
	}
	before := len(g.e.Fake.Requests())
	prompt(t, g, "say hello")
	reqs := g.e.Fake.Requests()[before:]
	if len(reqs) == 0 {
		t.Fatal("no request reached the model")
	}
	var all strings.Builder
	for _, r := range reqs {
		all.Write(r)
	}
	if strings.Contains(all.String(), spikeSecret) {
		t.Fatalf("the user's !command output reached the model; hooks:\n%s", hooks(ext))
	}
	if !strings.Contains(all.String(), "printenv SPIKE_TOKEN") {
		t.Errorf("the !command should still be in the context (only the value is hidden)")
	}
}

// (c4): whether the compaction request carries a user's !command output, and whether a session_before_compact
// handler that rewrites the preparation can keep it away.
func compactionRequestHolds(t *testing.T, redact bool) (holds bool, hooks string) {
	t.Helper()
	ext := spikeExt(t, redact)
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"compaction": map[string]any{"keepRecentTokens": 200, "reserveTokens": 1000}})}, false, "-e", ext)
	prompt(t, g, `CALL spike_set {}`)
	if got := g.bash(t, "printenv SPIKE_TOKEN"); got != spikeSecret {
		t.Fatalf("setup: %q", got)
	}
	filler := strings.Repeat("padding so the session is big enough to compact. ", 120)
	for i := 0; i < 8; i++ {
		prompt(t, g, "message "+strings.Repeat("x", i)+" "+filler)
	}
	before := len(g.e.Fake.Requests())
	if _, err := g.r.Client().Call(t.Context(), map[string]any{"type": "compact"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	return strings.Contains(requests(g, before), spikeSecret), hooks_(ext)
}

func hooks_(ext string) string { return hooks(ext) }

func TestACompactionCarriesAUserBashOutputUnlessASessionBeforeCompactHandlerRewritesIt(t *testing.T) {
	holds, _ := compactionRequestHolds(t, false)
	if !holds {
		t.Error("Pi 1.3.0 no longer sends a !command's output to the compaction model: the extension's handler may be unnecessary")
	}
	holds, h := compactionRequestHolds(t, true)
	if !strings.Contains(h, "session_before_compact keys=") {
		t.Fatalf("the compaction did not run through the handler:\n%s", h)
	}
	if holds {
		t.Error("a session_before_compact handler that rewrites the preparation did not keep the value out")
	}
}
