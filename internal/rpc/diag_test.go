package rpc

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

func TestParseDiagTakesWarningsAndErrorsOnly(t *testing.T) {
	for _, tc := range []struct {
		in, level, text string
		ok              bool
	}{
		{`Warning: Extension package "/a/package.json": Host-provided extension packages must be declared in peerDependencies`, "warning", `Extension package "/a/package.json": Host-provided extension packages must be declared in peerDependencies`, true},
		{`Error: Failed to load extension "/x/boom.ts": boom`, "error", `Failed to load extension "/x/boom.ts": boom`, true},
		{`  Warning: padded  `, "warning", "padded", true},
		{`Hint: Start without extensions using "pi -ne".`, "", "", false},
		{`some plugin chatter`, "", "", false},
		{`warning: lower case is a plugin, not Pi`, "", "", false},
		{`Warning: No project session found with id '6e0de43f-efaf-41b8-8a5b-22cc77553af9'; creating a new session with that id.`, "", "", false},
		{`Warning: No project session found with id 'x'; something else`, "warning", `No project session found with id 'x'; something else`, true},
	} {
		level, text, ok := ParseDiag(tc.in)
		if ok != tc.ok || level != tc.level || text != tc.text {
			t.Errorf("ParseDiag(%q) = %q %q %v", tc.in, level, text, ok)
		}
	}
}

func TestStartupFailureLeadsWithTheErrorLine(t *testing.T) {
	tail := []string{
		`Error: Failed to load extension "/x/boom.ts": Failed to load extension: boom at load`,
		`Warning: Extension package "/p/package.json": something`,
		`Hint: Start without extensions using "pi -ne".`,
	}
	if got := StartupFailure(tail); got != `Failed to load extension "/x/boom.ts": Failed to load extension: boom at load` {
		t.Fatalf("got %q", got)
	}
	if got := StartupFailure([]string{"first", "", "the last real line", " "}); got != "the last real line" {
		t.Fatalf("without an Error line the last line is used: %q", got)
	}
	if StartupFailure(nil) != "" {
		t.Fatal("nothing to say")
	}
}

// startWithFixtures runs the real Pi on the 8.1 fixtures and returns what OnDiag reported.
func startWithFixtures(t *testing.T, boom bool) (diags []string) {
	e := harness.New(t)
	pkg := filepath.Join(e.Root, "pkgs", "badpeer")
	put(t, filepath.Join(pkg, "package.json"), `{"name":"badpeer","version":"1.0.0","pi":{"extensions":["./index.ts"]},"dependencies":{"typebox":"^1.0.0"}}`)
	put(t, filepath.Join(pkg, "index.ts"), `export default function (pi: any) {}`)
	if boom {
		put(t, filepath.Join(e.AgentDir, "extensions", "boom.ts"), `export default function (pi: any) { throw new Error("boom at load"); }`)
	}
	put(t, filepath.Join(e.AgentDir, "settings.json"), `{"defaultProvider":"fake","defaultModel":"fake-1","packages":[`+quote(pkg)+`]}`)
	var mu sync.Mutex
	c, err := Start(Config{Path: harness.PiPath(t), Args: harness.PiArgs(), Dir: e.WorkDir, Env: e.Environ(),
		OnDiag: func(level, text string) { mu.Lock(); diags = append(diags, level+": "+text); mu.Unlock() }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(2 * time.Second)
	deadline := time.After(20 * time.Second)
	for {
		mu.Lock()
		n := len(diags)
		mu.Unlock()
		if n >= 1 && (!boom || n >= 2) {
			break
		}
		select {
		case <-c.done:
			time.Sleep(300 * time.Millisecond)
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), diags...)
		case <-deadline:
			t.Fatalf("no diagnostics after 20s: %v", diags)
		case <-time.After(100 * time.Millisecond):
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), diags...)
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

func TestARealPiReportsAMalformedPackageOnStderrAndOnDiagGetsItOnce(t *testing.T) {
	got := startWithFixtures(t, false)
	n := 0
	for _, d := range got {
		if strings.HasPrefix(d, "warning: Extension package") && strings.Contains(d, "peerDependencies") && strings.Contains(d, "typebox") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected the package warning exactly once, got %d in %q", n, got)
	}
}

func TestARealPiThatCannotLoadAnExtensionReportsTheErrorAndThenExits(t *testing.T) {
	got := startWithFixtures(t, true)
	var sawErr bool
	for _, d := range got {
		if strings.HasPrefix(d, "error: Failed to load extension") && strings.Contains(d, "boom at load") {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatalf("no error notice for the failed extension: %q", got)
	}
}
