package rpc

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

// Spike: what does Pi send an RPC client at startup when an extension
// package is malformed, an extension throws, extensions raise notices, and two skills
// share a name? Raw stdout and stderr are captured, with no creampi filtering.
// Run: CREAMPI_SPIKE=1 go test -run TestSpikeStartupDiagnostics -v ./internal/rpc

func put(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSpikeStartupDiagnostics(t *testing.T) {
	if os.Getenv("CREAMPI_SPIKE") == "" {
		t.Skip("spike: set CREAMPI_SPIKE=1")
	}
	e := harness.New(t)
	// 1. a package like the one in the screenshot: a host-provided dependency under "dependencies"
	pkg := filepath.Join(e.Root, "pkgs", "badpeer")
	put(t, filepath.Join(pkg, "package.json"), `{"name":"badpeer","version":"1.0.0","pi":{"extensions":["./index.ts"]},"dependencies":{"typebox":"^1.0.0"}}`)
	put(t, filepath.Join(pkg, "index.ts"), `export default function (pi: any) {}`)
	// 2. an extension that throws on load
	put(t, filepath.Join(e.AgentDir, "extensions", "boom.ts"), `export default function (pi: any) { throw new Error("boom at load"); }`)
	// 3. an extension that raises three notices from session_start
	put(t, filepath.Join(e.AgentDir, "extensions", "chatty.ts"), `export default function (pi: any) {
  pi.on("session_start", async (_e: any, ctx: any) => {
    ctx.ui.notify("Chatty loaded: full", "info");
    ctx.ui.notify("Warning: updates-available=7", "warning");
    ctx.ui.notify("Warning: cwd is too large", "warning");
  });
}`)
	// 4. two skills with the same name in different folders
	for _, d := range []string{"skills/one/dup", "skills/two/dup"} {
		put(t, filepath.Join(e.AgentDir, d, "SKILL.md"), "---\nname: dup\ndescription: a duplicate\n---\nbody\n")
	}
	put(t, filepath.Join(e.AgentDir, "settings.json"), fmt.Sprintf(`{"defaultProvider":"fake","defaultModel":"fake-1","packages":[%q],"skills":["%s","%s"]}`,
		pkg, filepath.Join(e.AgentDir, "skills/one"), filepath.Join(e.AgentDir, "skills/two")))

	if os.Getenv("SPIKE_NO_BOOM") != "" {
		os.Remove(filepath.Join(e.AgentDir, "extensions", "boom.ts"))
	}
	cmd := exec.Command(harness.PiPath(t), "--mode", "rpc", "--provider", "fake", "--model", "fake-1")
	cmd.Dir, cmd.Env = e.WorkDir, e.Environ()
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	errp, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var lines []string
	read := func(tag string, r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			mu.Lock()
			lines = append(lines, tag+" "+sc.Text())
			mu.Unlock()
		}
	}
	go read("OUT", out)
	go read("ERR", errp)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		t.Logf("PI EXITED during startup: %v", err)
		exited <- err
	case <-time.After(10 * time.Second):
		t.Log("pi still running after 10s")
	}
	fmt.Fprintln(in, `{"id":"1","type":"get_state"}`)
	fmt.Fprintln(in, `{"id":"2","type":"get_commands"}`)
	time.Sleep(4 * time.Second)
	in.Close()
	cmd.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	for _, l := range lines {
		if strings.Contains(l, `"type":"response"`) && !strings.Contains(l, `"error"`) {
			if i := strings.Index(l, `"data"`); i > 0 && os.Getenv("SPIKE_FULL") == "" {
				l = l[:min(i+120, len(l))] + "…"
			}
		}
		if os.Getenv("SPIKE_FULL") == "" {
			l = l[:min(len(l), 600)]
		}
		t.Log(l)
	}
}
