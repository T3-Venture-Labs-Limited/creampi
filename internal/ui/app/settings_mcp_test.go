package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

const mcpUserJSON = `{"mcpServers":{
 "echo":{"command":"/usr/bin/python3","args":["/x/server.py","--key","sk-abc"],"env":{"API_TOKEN":"supersecret"}},
 "docs":{"url":"https://u:pw@docs.example.com/mcp?token=qq","headers":{"Authorization":"Bearer abc123"},"exposure":"deferred"},
 "off":{"command":"x","enabled":false}
}}`

func mcpRig(t *testing.T, project string) *setRig {
	t.Helper()
	r := newSetRig(t, true, ``, ``)
	putFile(t, filepath.Join(r.agent, "mcp.json"), mcpUserJSON)
	if project != "" {
		putFile(t, filepath.Join(r.project, ".pi", "mcp.json"), project)
	}
	r.be.inventory = Inventory{Tools: []string{"mcp__echo__a", "mcp__echo__b", "mcp__docs__q", "read"}}
	r.m.mcp.inv, r.m.mcp.haveInv = r.be.inventory, true
	run(r.m, r.m.openSettings(setMCP))
	return r
}

func (r *setRig) mcpText() string {
	return r.labels() + "\n" + strings.Join(r.m.dialogs.Top().Preview, "\n") + "\n" + r.dialogText2()
}

func (r *setRig) dialogText2() string { return screen(r.m) }

func (r *setRig) mcpKeyCmd(t *testing.T, k string) tea.Cmd {
	t.Helper()
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
	return cmd
}

func notifyMsg(t *testing.T, text string) PiEvent {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "extension_ui_request", "id": "n", "method": "notify", "message": text})
	return ev("extension_ui_request", string(b))
}

func TestMCPTabListsServersWithCountsAndNoSecret(t *testing.T) {
	r := mcpRig(t, "")
	got := r.labels()
	for _, want := range []string{"✓ docs | http · deferred · 1 tools · user", "✓ echo | stdio · codemode · 2 tools · user", "× off | stdio · codemode · 0 tools · user"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	// look at every server's detail pane and the whole screen
	var all strings.Builder
	for i := range r.m.mcp.servers {
		r.m.dialogs.Top().Cursor = i
		r.m.refreshSettings()
		all.WriteString(r.mcpText())
	}
	text := all.String()
	if !strings.Contains(text, "headers: set (••• (set))") || !strings.Contains(text, "env: set") {
		t.Errorf("secrets not marked as set:\n%s", text)
	}
	for _, secret := range []string{"supersecret", "sk-abc", "abc123", "pw@", "token=qq", "API_TOKEN", "Authorization", "server.py"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q is visible in the MCP tab", secret)
		}
	}
}

func TestMCPProjectOverrideShowsAsOffWithItsSource(t *testing.T) {
	r := mcpRig(t, `{"mcpServers":{"echo":{"enabled":false}}}`)
	if !strings.Contains(r.labels(), "× echo | stdio · codemode · 2 tools · project override") {
		t.Fatalf("%s", r.labels())
	}
}

func (r *setRig) selectMCP(t *testing.T, name string) {
	t.Helper()
	for i, s := range r.m.mcp.servers {
		if s.Name == name {
			r.m.dialogs.Top().Cursor = i
			r.m.refreshSettings()
			return
		}
	}
	t.Fatal("no server " + name)
}

func TestDisableAtProjectScopeWritesAnOverrideOnlyAndOffersApply(t *testing.T) {
	r := mcpRig(t, "")
	before := readStr(t, filepath.Join(r.agent, "mcp.json"))
	r.selectMCP(t, "echo")
	r.press("p")
	if r.m.picker != "setsave" {
		t.Fatalf("no preview: %q", r.m.picker)
	}
	if strings.Contains(screen(r.m), "supersecret") {
		t.Fatal("secret in the preview")
	}
	r.press("down", "enter")
	if readStr(t, filepath.Join(r.agent, "mcp.json")) != before {
		t.Fatal("user mcp.json changed")
	}
	p := readStr(t, filepath.Join(r.project, ".pi", "mcp.json"))
	if !strings.Contains(p, `"enabled": false`) || strings.Contains(p, "command") {
		t.Fatalf("%s", p)
	}
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "mcp echo off (project)") {
		t.Fatalf("%v", r.m.applying.pending)
	}
	if !strings.Contains(r.labels(), "× echo | stdio · codemode · 2 tools · project override") {
		t.Fatalf("%s", r.labels())
	}
}

func TestExposureChangeAtUserScopeKeepsSecretsInTheFile(t *testing.T) {
	r := mcpRig(t, "")
	r.selectMCP(t, "echo")
	r.press("e")
	if r.m.picker != "setenum" {
		t.Fatalf("%q", r.m.picker)
	}
	r.press("down", "down", "enter") // codemode, deferred, direct
	r.press("down", "enter")
	f := readStr(t, filepath.Join(r.agent, "mcp.json"))
	if !strings.Contains(f, `"exposure":"direct"`) || !strings.Contains(f, "supersecret") {
		t.Fatalf("%s", f)
	}
}

func TestCheckConnectionsOnlyOnRequestAndShowsPisStatus(t *testing.T) {
	r := mcpRig(t, "")
	if r.m.mcp.checked || len(r.m.mcp.status) != 0 {
		t.Fatal("status was fetched without being asked")
	}
	for _, c := range r.be.calls {
		if strings.Contains(fmt.Sprint(c), "/mcp") {
			t.Fatal("/mcp was sent without being asked")
		}
	}
	run(r.m, r.mcpKeyCmd(t, "c"))
	sent := false
	for _, c := range r.be.calls {
		sent = sent || fmt.Sprint(c["message"]) == "/mcp"
	}
	if !sent {
		t.Fatalf("/mcp was not sent: %v", r.be.calls)
	}
	// Pi's notify arrives, then the answer to the prompt
	r.m.Update(notifyMsg(t, "echo: connected, 2 tools (codemode)\ndocs: failed (deferred)\n    Unable to connect to https://u:pw@h.example.com/mcp?token=abc123\noff: disabled (codemode)"))
	run(r.m, func() tea.Msg { return lensDoneMsg{gen: r.m.lensGen} })
	r.m.Update(lensFinishMsg{gen: r.m.lensGen})
	if !r.m.mcp.checked || r.m.mcp.status["echo"].State != "connected" {
		t.Fatalf("%+v", r.m.mcp.status)
	}
	r.selectMCP(t, "docs")
	pv := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "Pi: failed") || !strings.Contains(pv, "Unable to connect") || strings.Contains(pv, "token=abc123") || strings.Contains(pv, "pw@") {
		t.Fatalf("%s", pv)
	}
	if !strings.Contains(r.labels(), "echo | stdio · codemode · 2 tools · connected · user") {
		t.Fatalf("%s", r.labels())
	}
}

func TestSignInHandsTheTerminalToPiMcpLoginAndNeedsNoRestart(t *testing.T) {
	r := mcpRig(t, "")
	var gotArgs []string
	r.m.execPi = func(args []string, what string) tea.Cmd {
		gotArgs = args
		return func() tea.Msg { return loginDoneMsg{what: what} }
	}
	r.selectMCP(t, "docs")
	cmd := r.mcpKeyCmd(t, "i")
	if strings.Join(gotArgs, " ") != "mcp login docs" {
		t.Fatalf("%v", gotArgs)
	}
	r.drain(t, cmd)
	if len(r.m.applying.pending) != 0 || r.be.restarts != 0 {
		t.Fatalf("pending %v restarts %d: signing in must not restart Pi", r.m.applying.pending, r.be.restarts)
	}
	gotArgs = nil
	r.selectMCP(t, "docs")
	r.mcpKeyCmd(t, "o")
	if strings.Join(gotArgs, " ") != "mcp logout docs" {
		t.Fatalf("%v", gotArgs)
	}
}

func TestSignInIsRefusedWhileWorkingAndForStdioServers(t *testing.T) {
	r := mcpRig(t, "")
	called := false
	r.m.execPi = func([]string, string) tea.Cmd { called = true; return nil }
	r.selectMCP(t, "echo")
	r.mcpKeyCmd(t, "i")
	if called || !strings.Contains(r.m.toast, "stdio") {
		t.Fatalf("called=%v toast=%q", called, r.m.toast)
	}
	r.selectMCP(t, "docs")
	r.m.working = true
	r.mcpKeyCmd(t, "i")
	if called || !strings.Contains(r.m.toast, "idle") {
		t.Fatalf("called=%v toast=%q", called, r.m.toast)
	}
	_ = errors.New
}

func TestMCPTabGolden(t *testing.T) {
	r := mcpRig(t, `{"mcpServers":{"echo":{"enabled":false}}}`)
	r.selectMCP(t, "docs")
	txt := r.dialogText(t)
	txt = strings.ReplaceAll(txt, r.agent, "<agent>")
	txt = strings.ReplaceAll(txt, r.project, "<project>")
	var lines []string
	for _, ln := range strings.Split(txt, "\n") {
		if strings.Contains(ln, "<agent>/mcp.json") { // the padding after a path depends on its length
			ln = "│ <agent>/mcp.json │"
		}
		lines = append(lines, strings.TrimRight(ln, " "))
	}
	golden.RequireEqual(t, []byte(maskPathLines(strings.Join(lines, "\n"))))
}

var _ = settings.User
var _ = mcp.Exposures
var _ rpc.Response
