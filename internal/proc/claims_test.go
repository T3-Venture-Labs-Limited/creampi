package proc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// sessionManagerExt is the installed session manager extension (read-only).
func sessionManagerExt(t *testing.T) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, ".pi", "agent", "npm", "node_modules", "@vanillagreen", "pi-session-manager", "extensions", "session-manager.ts")
	if _, err := os.Stat(p); err != nil {
		t.Skip("pi-session-manager is not installed on this machine")
	}
	return p
}

func waitClaim(t *testing.T, agentDir, file string) pi.Claim {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c, ok := pi.FindClaim(agentDir, file, ""); ok {
			return c
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no live claim for %s in %s", file, pi.ClaimsDir(agentDir))
	return pi.Claim{}
}

// While creampi's Pi has a session open the session manager extension (loaded
// in that Pi) holds a claim on it, the claim moves when the session changes,
// and it is gone after the Pi exits. creampi only reads claims (core D9).
func TestLiveClaimExistsMovesOnSwitchAndGoesAfterQuit(t *testing.T) {
	ext := sessionManagerExt(t)
	e := harness.New(t)
	s := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	s.Args = append(s.Args, "-e", ext)
	r, err := Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	prompt(t, r, "first session")
	first := r.SessionFile()
	c := waitClaim(t, e.AgentDir, first)
	if c.PID <= 0 || c.SessionFile == "" {
		t.Fatalf("claim %+v", c)
	}

	// a second session: switch to it; the claim moves to the new file
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "new_session"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	prompt(t, r, "second session")
	second := r.SessionFile()
	if second == first {
		t.Fatal("no new session")
	}
	waitClaim(t, e.AgentDir, second)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, still := pi.FindClaim(e.AgentDir, first, ""); !still {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, still := pi.FindClaim(e.AgentDir, first, ""); still {
		t.Fatal("the claim on the first session was not released when the session changed")
	}

	// creampi's own guard sees it: a delete of the open session is refused
	if err := pi.Guard(e.AgentDir, second, "", ""); err == nil {
		t.Fatal("Guard did not refuse a session claimed by a live Pi")
	}
	if err := pi.Guard(e.AgentDir, first, "", ""); err != nil {
		t.Fatalf("the released session should be deletable: %v", err)
	}

	// switch_session back to the first one: the claim follows
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "switch_session", "sessionPath": first}); err != nil {
		t.Fatal(err)
	}
	if err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitClaim(t, e.AgentDir, first)

	r.Stop()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, still := pi.FindClaim(e.AgentDir, first, ""); !still {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the claim outlived the Pi process")
}
