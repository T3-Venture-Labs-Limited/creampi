package rpc

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Under creampi's launch (normal discovery, ORCA scrubbed, interactive_shell
// excluded) the built-in codemode and tool_search tools are available, and
// commands of replaced-UI extensions are filtered from the visible list.
func TestDiscoveryKeepsBuiltinsAndFiltersReplacedUI(t *testing.T) {
	for _, p := range []string{npm + "pi-powerline-footer", npm + "pi-image-view"} {
		if _, err := os.Stat(p); err != nil {
			t.Skip("extension not installed: " + p)
		}
	}
	e := harness.New(t, harness.Settings(map[string]any{
		"packages":     []string{npm + "pi-powerline-footer", npm + "pi-image-view"},
		"defaultTools": []string{"+codemode", "+tool_search"},
	}))
	env := append(pi.ChildEnv(e.Environ()), "ORCA_AGENT_HOOK_PORT=1") // must not matter
	env = pi.ChildEnv(env)
	c, err := Start(Config{Path: harness.PiPath(t), Args: harness.PiArgs("--exclude-tools", "interactive_shell"), Dir: e.WorkDir, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(2 * time.Second)

	r, err := c.Call(context.Background(), map[string]any{"type": "get_commands"})
	if err != nil {
		t.Fatal(err)
	}
	var cm struct{ Commands []pi.Command }
	json.Unmarshal(r.Data, &cm)
	all := map[string]bool{}
	for _, x := range cm.Commands {
		all[x.Name] = true
	}
	if !all["powerline"] || !all["pi-image-view"] {
		t.Fatalf("expected replaced-UI commands to exist in Pi's list: %v", all)
	}
	visible := map[string]bool{}
	for _, x := range pi.NewMatcher().FilterCommands(cm.Commands) {
		visible[x.Name] = true
	}
	if visible["powerline"] || visible["cd"] || visible["pi-image-view"] {
		t.Errorf("replaced-UI commands leaked: %v", visible)
	}
	if !visible["mcp"] {
		t.Errorf("builtin mcp should stay visible: %v", visible)
	}

	// Built-in tools: calling them must not yield "Tool … not found".
	call(t, c, map[string]any{"type": "prompt", "message": `CALL tool_search {"query":"bash"};;codemode {"code":"return 1"}`})
	var res []string
	deadline := time.After(60 * time.Second)
loop:
	for {
		select {
		case rec, ok := <-c.Events():
			if !ok {
				break loop
			}
			if rec.Type == "tool_execution_end" {
				res = append(res, string(rec.Raw))
			}
			if rec.Type == "agent_settled" {
				break loop
			}
		case <-deadline:
			t.Fatal("timeout")
		}
	}
	if len(res) != 2 {
		t.Fatalf("expected 2 tool results, got %d", len(res))
	}
	for _, s := range res {
		if strings.Contains(s, "not found") {
			t.Errorf("builtin tool missing: %.200s", s)
		}
	}
}
