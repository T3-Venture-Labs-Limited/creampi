package pi

import (
	"os"
	"path/filepath"
	"testing"
)

func writePkg(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+name+`"}`), 0o644)
	p := filepath.Join(dir, "index.ts")
	os.WriteFile(p, nil, 0o644)
	return p
}

func TestHideCommandsBySourcePackage(t *testing.T) {
	root := t.TempDir()
	m := NewMatcher()
	foot := writePkg(t, filepath.Join(root, "npm/node_modules/pi-powerline-footer"), "pi-powerline-footer")
	sub := writePkg(t, filepath.Join(root, "npm/node_modules/pi-subagents"), "pi-subagents")
	btw := writePkg(t, filepath.Join(root, "share/pi-btw-oauth-20261004"), "@fradser/pi-btw") // renamed dir, name still matches
	other := writePkg(t, filepath.Join(root, "npm/node_modules/pi-memory"), "pi-memory")

	cases := []struct {
		cmd, src string
		hidden   bool
	}{
		{"powerline", foot, true},
		{"cd", foot, true},
		{"btw", btw, true},
		{"subagents", sub, false}, // not replaced until change 2, and commands stay anyway
		{"memory", other, false},
		{"mcp", "builtin:mcp", false},
		{"creampi-run", other, true},
		{"orca-model", filepath.Join(root, "extensions/orca-agent-status.ts"), true},
		{"fff-mode", filepath.Join(root, "x/unknown.ts"), false},
	}
	for _, c := range cases {
		if got := m.HideCommand(c.cmd, c.src); got != c.hidden {
			t.Errorf("%s from %s: hidden=%v want %v", c.cmd, c.src, got, c.hidden)
		}
	}
}

func TestHideKeys(t *testing.T) {
	m := NewMatcher()
	for k, want := range map[string]bool{
		"stash": true, "token-speed": true, "powerline-top": true, "powerline-queue-preview": true,
		"pi-lens-lsp": false, "langfuse": false, "stashed": false,
		"openspec": false, "subagent-async": false, // rows start at change 2
	} {
		got := m.HideStatus(k) || m.HideWidget(k)
		if got != want {
			t.Errorf("key %q hidden=%v want %v", k, got, want)
		}
	}
}

func TestChildEnvDropsOrca(t *testing.T) {
	out := ChildEnv([]string{"PATH=/bin", "ORCA_AGENT_HOOK_PORT=1", "ORCA_X=2", "HOME=/h"})
	if len(out) != 2 || out[0] != "PATH=/bin" || out[1] != "HOME=/h" {
		t.Fatalf("%v", out)
	}
}

func TestListExtensions(t *testing.T) {
	agent := t.TempDir()
	writePkg(t, filepath.Join(agent, "npm/node_modules/pi-notify"), "pi-notify")
	writePkg(t, filepath.Join(agent, "npm/node_modules/@tian.zuo/pi-token-speed"), "@tian.zuo/pi-token-speed")
	writePkg(t, filepath.Join(agent, "npm/node_modules/pi-memory"), "pi-memory")
	writePkg(t, filepath.Join(agent, "..", "..", "local/thing"), "thing")
	os.MkdirAll(filepath.Join(agent, "extensions"), 0o755)
	os.WriteFile(filepath.Join(agent, "extensions", "orca-prefill.ts"), nil, 0o644)
	os.WriteFile(filepath.Join(agent, "extensions", "codex-900k-aliases.ts"), nil, 0o644)
	os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"packages":[
	  "npm:pi-notify", {"source":"npm:@tian.zuo/pi-token-speed@1.2.0","extensions":[]},
	  "npm:pi-memory", "../../local/thing", "git:github.com/x/y"]}`), 0o644)

	got := ListExtensions(agent)
	byName := map[string]Extension{}
	for _, e := range got {
		byName[e.Name] = e
	}
	if len(got) != 7 {
		t.Fatalf("got %d: %+v", len(got), got)
	}
	if byName["pi-notify"].Row == nil || byName["pi-memory"].Row != nil {
		t.Error("replaced marks wrong")
	}
	ts := byName["@tian.zuo/pi-token-speed"]
	if !ts.Disabled || ts.Row == nil || ts.Kind != "npm" {
		t.Errorf("token-speed %+v", ts)
	}
	if byName["thing"].Kind != "local" || byName["orca-prefill.ts"].Row == nil || byName["codex-900k-aliases.ts"].Row != nil {
		t.Errorf("local/file wrong: %+v %+v", byName["thing"], byName["orca-prefill.ts"])
	}
	if byName["git:github.com/x/y"].Kind != "git" {
		t.Error("git source")
	}
}

// Against the real, read-only settings of this machine: every package resolves
// and nothing panics. Skipped when absent.
func TestListExtensionsRealProfileReadOnly(t *testing.T) {
	home, _ := os.UserHomeDir()
	agent := filepath.Join(home, ".pi", "agent")
	if _, err := os.Stat(filepath.Join(agent, "settings.json")); err != nil {
		t.Skip("no real profile")
	}
	got := ListExtensions(agent)
	if len(got) < 5 {
		t.Fatalf("only %d extensions", len(got))
	}
	var replaced int
	for _, e := range got {
		if e.Row != nil {
			replaced++
		}
	}
	t.Logf("%d extensions, %d with replaced UI", len(got), replaced)
}

// Config extensions.keepUI keeps an extension's own commands, statuses and widgets.
func TestKeptExtensionsShowTheirOwnUI(t *testing.T) {
	root := t.TempDir()
	foot := writePkg(t, filepath.Join(root, "npm/node_modules/pi-powerline-footer"), "pi-powerline-footer")
	disp := writePkg(t, filepath.Join(root, "npm/node_modules/pi-tool-display"), "pi-tool-display")
	m := NewMatcher()
	m.Keep([]string{" PI-Powerline-Footer "})
	if m.HideCommand("powerline", foot) || m.HideStatus("stash") || m.HideWidget("powerline-top") {
		t.Fatal("a kept extension's UI is still hidden")
	}
	if !m.HideCommand("display", disp) || !m.HideStatus("token-speed") {
		t.Fatal("keeping one extension shows the others")
	}
	if !m.Kept(m.RowFor(foot)) || m.Kept(m.RowFor(disp)) || m.Kept(nil) {
		t.Fatal("Kept")
	}
	m.Keep(nil)
	if !m.HideCommand("powerline", foot) {
		t.Fatal("an emptied list hides again")
	}
}
