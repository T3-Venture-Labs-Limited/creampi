package rpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

var memoryPkg = harness.InstalledPackage("pi-memory")

func startPi(t *testing.T, e *harness.Env, extra ...string) *Client {
	t.Helper()
	c, err := Start(Config{Path: harness.PiPath(t), Args: harness.PiArgs(extra...), Dir: e.WorkDir, Env: e.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Shutdown(time.Second) })
	return c
}

func waitSettled(t *testing.T, c *Client) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case r, ok := <-c.Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if r.Type == "agent_settled" {
				return
			}
		case <-deadline:
			t.Fatal("timeout waiting for agent_settled")
		}
	}
}

// With pi-memory loaded, quitting through Shutdown(QuitWait(...)) lets its
// exit summary reach disk; the summary is written to the scratch memory dir.
func TestQuitWritesPiMemoryExitSummary(t *testing.T) {
	if _, err := os.Stat(memoryPkg); err != nil {
		t.Skip("pi-memory not installed")
	}
	e := harness.New(t, harness.Settings(map[string]any{"packages": []string{memoryPkg}}))
	c := startPi(t, e)
	// pi-memory only summarises sessions with enough messages.
	for i := 0; i < 4; i++ {
		if _, err := c.Call(context.Background(), map[string]any{"type": "prompt", "message": "hello"}); err != nil {
			t.Fatal(err)
		}
		waitSettled(t, c)
	}
	before := len(e.Fake.Requests())

	start := time.Now()
	c.Shutdown(pi.QuitWait(true, true, e.Environ()))
	t.Logf("shutdown took %v", time.Since(start))

	if after := len(e.Fake.Requests()); after <= before {
		t.Fatalf("pi-memory made no summary request (%d -> %d)", before, after)
	}
	var found bool
	_ = filepath.Walk(e.MemoryDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".md") {
			b, _ := os.ReadFile(p)
			if len(b) > 0 {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Fatalf("no memory file written under %s", e.MemoryDir)
	}
}

// With no memory extension and an idle session, quit is fast.
func TestQuitIsFastWithoutMemory(t *testing.T) {
	e := harness.New(t)
	c := startPi(t, e)
	start := time.Now()
	c.Shutdown(pi.QuitWait(false, false, e.Environ()))
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("quit took %v", d)
	}
}
