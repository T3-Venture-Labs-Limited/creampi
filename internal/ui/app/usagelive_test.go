package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/usage"
)

// TestLiveUsageWindow is a manual check, skipped unless CREAMPI_LIVE_USAGE=1. It runs the real
// production path with the real `pi` and the credentials Pi holds in the profile of the environment:
// `pi auth`, then each provider's real endpoint, and draws the real usage window from the answers.
// It prints percentages, names and reset times (never a credential) so a person can compare them
// with each service's own page. Run it with:
//
//	CREAMPI_LIVE_USAGE=1 mise exec -- go test ./internal/ui/app -run TestLiveUsageWindow -v -count=1
func TestLiveUsageWindow(t *testing.T) {
	if os.Getenv("CREAMPI_LIVE_USAGE") != "1" {
		t.Skip("set CREAMPI_LIVE_USAGE=1 to read the real usage endpoints")
	}
	bin, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("pi is not on PATH")
	}
	m := newModel(&fakeBackend{})
	m.Resize(100, 36)
	conversation(m, 1)
	m.piPath = bin
	m.cwd = t.TempDir()
	var logs []string
	m.usageProvs = nil
	loader := usage.Loader{Auth: usage.PiAuth{Path: bin, Env: pi.ChildEnv(os.Environ()), Dir: m.cwd,
		Log: func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }}}
	for _, r := range usage.Readers() {
		m.usageProvs = append(m.usageProvs, usageProv{id: r.ID(), name: r.Name(), console: r.Console(),
			load: func(ctx context.Context) usage.Result { return loader.Load(ctx, r) }})
	}
	for _, u := range usage.NoReader {
		m.usageProvs = append(m.usageProvs, usageProv{id: u.PiID, name: u.Label, console: u.URL,
			load: func(ctx context.Context) usage.Result { return loader.LoadUnsupported(ctx, u) }})
	}
	start := time.Now()
	run(m, m.openUsage())
	t.Logf("all providers answered in %v", time.Since(start).Round(time.Millisecond))
	fmt.Println(screen(m))
	for _, l := range logs {
		fmt.Println("log:", l)
	}
}
