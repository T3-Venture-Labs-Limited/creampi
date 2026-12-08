package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

var lensPkg = harness.InstalledPackage("pi-lens")

type lensEnv struct {
	Name    string          `json:"name"`
	Seq     int             `json:"seq"`
	Payload json.RawMessage `json:"payload"`
}

// LensDiag is one entry of a pi-lens diagnostics payload (pinned from 4.4.3).
type lensDiag struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Tool     string `json:"tool"`
	RuleID   string `json:"ruleId"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Fixable  bool   `json:"fixable"`
}

// waitLens reads bridge events until one named name arrives (or the timeout).
func waitLens(t *testing.T, g *rig, name string, d time.Duration) (lensEnv, bool) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case ev := <-g.srv.Events():
			if ev.Topic != "lens" {
				continue
			}
			var e lensEnv
			if json.Unmarshal(ev.Data, &e) == nil && e.Name == name {
				return e, true
			}
		case <-deadline:
			return lensEnv{}, false
		}
	}
}

// With pi-lens 4.4.3 loaded, a file the agent writes that has problems is
// reported on Pi's in-process bus; the bridge forwards it to creampi with a
// running number. The problem is a shell script with unquoted variables, found
// by shellcheck, because TypeScript needs a language server that a throwaway
// profile does not have; pi-lens finds its tools in <home>/.pi-lens/bin, which
// is linked (read-only use) from the real one.
func TestLensDiagnosticsAreForwardedFromPiLens(t *testing.T) {
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(lensPkg); err != nil {
		t.Skip("pi-lens is not installed")
	}
	bin := filepath.Join(home, ".pi-lens", "bin")
	if _, err := os.Stat(filepath.Join(bin, "shellcheck")); err != nil {
		t.Skip("pi-lens has no shellcheck on this machine")
	}
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"packages": []string{lensPkg}})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(g.e.Home, ".pi-lens"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bin, filepath.Join(g.e.Home, ".pi-lens", "bin")); err != nil {
		t.Fatal(err)
	}
	script := `CALL write {"path":"bad.sh","content":"#!/bin/bash\nfoo=$1\nrm -rf $foo/*\ncd $foo\n"}`
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": script}); err != nil {
		t.Fatal(err)
	}
	ev, ok := waitLens(t, g, "pilens:diagnostics", 90*time.Second)
	if !ok {
		t.Fatal("no pilens:diagnostics forwarded for a script with problems")
	}
	var p struct {
		V      int    `json:"v"`
		Source string `json:"source"`
		Seq    int    `json:"seq"`
		Cwd    string `json:"cwd"`
		Files  []struct {
			Path        string     `json:"path"`
			Diagnostics []lensDiag `json:"diagnostics"`
			Truncated   bool       `json:"truncated"`
		} `json:"files"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.V != 1 || p.Source != "pi-lens" || p.Seq < 1 || p.Cwd == "" || len(p.Files) != 1 {
		t.Fatalf("payload %s", ev.Payload)
	}
	f := p.Files[0]
	if !strings.HasSuffix(f.Path, "/bad.sh") || len(f.Diagnostics) == 0 {
		t.Fatalf("file entry %+v", f)
	}
	d := f.Diagnostics[0]
	if d.Severity == "" || d.Message == "" || d.Tool != "shellcheck" || d.Line < 1 {
		t.Fatalf("diagnostic %+v", d)
	}
	if ev.Seq < 1 {
		t.Fatal("the bridge did not number the event")
	}
}

// The forwarding itself does not depend on pi-lens: any extension that emits
// the channel is forwarded, each event numbered, in order.
func TestLensTopicForwardsEventsInOrderWithRunningNumbers(t *testing.T) {
	ext := filepath.Join(t.TempDir(), "fakelens.ts")
	src := `export default function (pi: any) {
	pi.registerCommand("emitlens", {
		description: "test",
		handler: async () => {
			pi.events.emit("pilens:files:touched", { v: 1, source: "pi-lens", reason: "format", paths: ["/x/a.go"], cwd: "/x" });
			pi.events.emit("pilens:diagnostics", { v: 1, source: "pi-lens", cwd: "/x", seq: 1, ts: 1, files: [{ path: "/x/a.go", diagnostics: [] }] });
			pi.events.emit("pilens:diagnostics", { v: 1, source: "pi-lens", cwd: "/x", seq: 2, ts: 2, files: [] });
		},
	});
}
`
	if err := os.WriteFile(ext, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	g := start(t, true, "-e", ext)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/emitlens"}); err != nil {
		t.Fatal(err)
	}
	var got []lensEnv
	deadline := time.After(20 * time.Second)
	for len(got) < 3 {
		select {
		case ev := <-g.srv.Events():
			var e lensEnv
			if ev.Topic == "lens" && json.Unmarshal(ev.Data, &e) == nil {
				got = append(got, e)
			}
		case <-deadline:
			t.Fatalf("only %d events", len(got))
		}
	}
	names := []string{"pilens:files:touched", "pilens:diagnostics", "pilens:diagnostics"}
	for i, e := range got {
		if e.Name != names[i] || e.Seq != i+1 {
			t.Fatalf("event %d: %+v", i, e)
		}
	}
}

// After a reload the extension is imported again: events must not arrive twice.
func TestLensTopicIsNotDuplicatedAfterAReload(t *testing.T) {
	ext := filepath.Join(t.TempDir(), "fakelens2.ts")
	src := `export default function (pi: any) {
	pi.registerCommand("emitone", {
		description: "test",
		handler: async () => { pi.events.emit("pilens:files:touched", { v: 1, paths: [] }); },
	});
	pi.registerCommand("reloadme", { description: "test", handler: async (_a: string, ctx: any) => { await ctx.reload(); } });
}
`
	if err := os.WriteFile(ext, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	g := start(t, true, "-e", ext)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	before := g.srv.Hellos()
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/reloadme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), before); err != nil {
		t.Fatal(err)
	}
	for len(g.srv.Events()) > 0 { // drain anything from the reload itself
		<-g.srv.Events()
	}
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/emitone"}); err != nil {
		t.Fatal(err)
	}
	n := 0
	end := time.After(3 * time.Second)
loop:
	for {
		select {
		case ev := <-g.srv.Events():
			if ev.Topic == "lens" {
				n++
			}
		case <-end:
			break loop
		}
	}
	if n != 1 {
		t.Fatalf("one emit arrived %d times after a reload", n)
	}
}
