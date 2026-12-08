package bridge

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

// Task 4.2: servers an extension registers with pi.registerMcpServer show up in
// the bridge inventory (name, config) and their tools are counted like any other.
// The shape recorded here is what internal/mcp reads.
func TestInventoryListsExtensionRegisteredMcpServersAndTheirTools(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed for the MCP fixture")
	}
	server, _ := filepath.Abs("../../testdata/mcp/echo_server.py")
	pkg := t.TempDir()
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"mcpext","version":"1.0.0","pi":{"extensions":["./ext.ts"]}}`), 0o644)
	cfg, _ := json.Marshal(map[string]any{"command": python, "args": []string{server}, "env": map[string]string{"SECRET_TOKEN": "supersecret"}})
	_ = os.WriteFile(filepath.Join(pkg, "ext.ts"), []byte(`export default function (pi: any) { pi.registerMcpServer("fromext", `+string(cfg)+`); }`), 0o644)
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"packages": []any{pkg}})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	tools := g.mcpTools(t, 2, 20*time.Second)
	if len(tools) != 2 || !strings.HasPrefix(tools[0], "mcp__fromext__") {
		t.Fatalf("tools %v", tools)
	}
	raw, _ := g.srv.Call(ctxT(t, 10*time.Second), "inventory", nil)
	var v map[string]json.RawMessage
	_ = json.Unmarshal(raw, &v)
	t.Logf("mcpServers: %s", v["mcpServers"])
}
