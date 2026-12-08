package proc

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Task 4.1: what Pi 1.3.0 sends back for `/mcp` over RPC with one working stdio
// server, one that cannot start and one HTTP server that cannot be reached. The
// shapes recorded here decide how the MCP tab's "Check connections" works (design S7).
func TestMcpCommandOverRPCShapes(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 needed")
	}
	server, _ := filepath.Abs("../../testdata/mcp/echo_server.py")
	e := harness.New(t)
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"echo":   map[string]any{"command": python, "args": []string{server}, "env": map[string]string{"SECRET_TOKEN": "supersecret"}},
		"broken": map[string]any{"command": "/nonexistent/binary"},
		"off":    map[string]any{"command": python, "args": []string{server}, "enabled": false, "exposure": "direct"},
		"remote": map[string]any{"url": "http://127.0.0.1:1/mcp", "headers": map[string]string{"Authorization": "Bearer abc123"}},
	}})
	writeFile(t, filepath.Join(e.AgentDir, "mcp.json"), string(b))

	cmd := exec.Command(harness.PiPath(t), "mcp", "list") // nosemgrep
	cmd.Env = pi.ChildEnv(e.Environ())
	cmd.Dir = e.WorkDir
	out, err := cmd.CombinedOutput()
	t.Logf("pi mcp list (err=%v):\n%s", err, out)

	spc := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	r, err := Start(context.Background(), spc)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	time.Sleep(4 * time.Second) // let the servers connect or fail
	var notes []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case rec, ok := <-r.Client().Events():
				if !ok {
					return
				}
				var ev struct {
					Method  string `json:"method"`
					Message string `json:"message"`
				}
				_ = json.Unmarshal(rec.Raw, &ev)
				if rec.Type == "extension_ui_request" && ev.Method == "notify" {
					notes = append(notes, ev.Message)
				}
			case <-time.After(3 * time.Second): // the status text arrives after the response
				return
			}
		}
	}()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/mcp"})
	if err != nil || !resp.Success || !strings.Contains(string(resp.Data), `"handled"`) {
		t.Fatalf("response: err=%v %+v", err, resp)
	}
	<-done
	all := strings.Join(notes, "\n---\n")
	t.Logf("notifications:\n%s", all)
	for _, want := range []string{"off: ", "echo: connected, 2 tools (codemode)", "broken: failed (codemode)", "remote: failed (codemode)"} {
		if !strings.Contains(all, want) {
			t.Errorf("the /mcp status text lacks %q", want)
		}
	}
	// the reason is the JavaScript runtime's own wording: Bun-built Pi says "Unable to connect", the
	// Node one says "fetch failed"
	if !strings.Contains(all, "ENOENT") {
		t.Error("the /mcp status text does not say why the broken server failed (ENOENT)")
	}
	if !strings.Contains(all, "Unable to connect") && !strings.Contains(all, "fetch failed") {
		t.Error("the /mcp status text does not say why the unreachable server failed")
	}
	for _, secret := range []string{"supersecret", "abc123", "SECRET_TOKEN"} {
		if strings.Contains(all, secret) || strings.Contains(string(out), secret) {
			t.Errorf("a secret (%s) appeared in Pi's MCP output", secret)
		}
	}
}
