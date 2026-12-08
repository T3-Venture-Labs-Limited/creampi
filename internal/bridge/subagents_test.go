package bridge

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

var subagentsPkg = harness.InstalledPackage("pi-subagents")

func startSubagents(t *testing.T) *rig {
	t.Helper()
	if _, err := os.Stat(subagentsPkg); err != nil {
		t.Skip("pi-subagents is not installed")
	}
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"packages": []string{subagentsPkg}})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	return g
}

func prompt(t *testing.T, g *rig, text string) {
	t.Helper()
	if _, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": text}); err != nil {
		t.Fatal(err)
	}
	waitSettled(t, g.r)
}

// runIDs lists the ids of top-level runs in a status reply's async snapshot.
func runStates(t *testing.T, raw json.RawMessage) map[string]string {
	t.Helper()
	var d struct {
		AsyncSnapshot struct {
			Runs []struct {
				ID    string `json:"id"`
				State string `json:"state"`
			} `json:"runs"`
		} `json:"asyncSnapshot"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("%v in %.300s", err, raw)
	}
	out := map[string]string{}
	for _, r := range d.AsyncSnapshot.Runs {
		out[r.ID] = r.State
	}
	return out
}

func TestSubagentControlsAreProbedAndStatusAndStopWork(t *testing.T) {
	g := startSubagents(t)
	// the probe announces the feature after the greeting
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if h, _ := g.srv.Hello(); h.Has("subagents.control") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if h, _ := g.srv.Hello(); !h.Has("subagents.control") {
		t.Fatalf("pi-subagents was not detected; features %v", h.Features)
	}

	prompt(t, g, `CALL subagents_enable {}`)
	g.e.Fake.SlowDelay = 4 * time.Second // keep the child busy while we look
	prompt(t, g, `CALL subagent {"agent":"scout","task":"SLOW work in the background"}`)

	var id string
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && id == "" {
		raw, err := g.srv.Call(ctxT(t, 10*time.Second), "subagents.status", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		for rid, st := range runStates(t, raw) {
			if st == "running" || st == "queued" {
				id = rid
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("status never showed a running background run")
	}

	if _, err := g.srv.Call(ctxT(t, 20*time.Second), "subagents.stop", map[string]any{"id": id}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	deadline = time.Now().Add(20 * time.Second)
	var state string
	for time.Now().Before(deadline) {
		raw, err := g.srv.Call(ctxT(t, 10*time.Second), "subagents.status", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		state = runStates(t, raw)[id]
		if state == "stopped" || state == "cancelled" || state == "complete" || state == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if state != "stopped" {
		t.Fatalf("after stop the run is %q, want stopped", state)
	}
}

func TestSubagentCallsFailCleanlyForAnUnknownMethodOrRun(t *testing.T) {
	g := startSubagents(t)
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "subagents.nope", nil); err == nil {
		t.Fatal("an unknown method was accepted")
	}
	prompt(t, g, `CALL subagents_enable {}`)
	_, err := g.srv.Call(ctxT(t, 20*time.Second), "subagents.stop", map[string]any{"id": "does-not-exist"})
	if err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("stopping a missing run should fail with a message, got %v", err)
	}
}

func TestWithoutPiSubagentsTheFeatureNeverAppearsAndStartIsNotDelayed(t *testing.T) {
	start := time.Now()
	g := start2(t)
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("start took %s", d)
	}
	time.Sleep(2500 * time.Millisecond) // longer than the probe timeout
	if h, _ := g.srv.Hello(); h.Has("subagents.control") {
		t.Fatal("subagents.control announced without pi-subagents")
	}
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "subagents.status", nil); err == nil {
		t.Fatal("a call without pi-subagents should error, not hang")
	}
}

func start2(t *testing.T) *rig {
	t.Helper()
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	return g
}
