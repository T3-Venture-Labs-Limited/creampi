package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func toolsRig(t *testing.T, user, project string) *setRig {
	t.Helper()
	r := newSetRig(t, true, user, project)
	r.m.Resize(150, 46)
	r.be.inventory = Inventory{ToolInfo: []ToolInfo{
		{Name: "read", Description: "Read a file", Active: true},
		{Name: "bash", Description: "Run a command", Active: true},
		{Name: "edit", Description: "Edit a file", Active: true},
		{Name: "write", Description: "Write a file", Active: true},
		{Name: "grep", Description: "Search files", Active: false},
		{Name: "subagent", Description: "Run a child agent", Active: true},
		{Name: "mcp__echo__a", Description: "Echo a", Namespace: "mcp", Active: true},
	}}
	r.m.mcp.inv, r.m.mcp.haveInv = r.be.inventory, true
	run(r.m, r.m.openSettings(setTools))
	return r
}

func TestToolsTabListsToolsInGroupsWithTheirState(t *testing.T) {
	r := toolsRig(t, ``, ``)
	txt := r.dialogText(t)
	for _, want := range []string{"Built-in", "● read", "○ grep", "From extensions", "● subagent", "From mcp", "● mcp__echo__a"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q\n%s", want, txt)
		}
	}
	golden.RequireEqual(t, []byte(maskPathLines(screen(r.m))))
}

func TestToolsTurnOnWritesAPlusEntryAndAsksForReloadOnly(t *testing.T) {
	r := toolsRig(t, ``, ``)
	r.selectRowLabel(t, "grep")
	r.press("enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "defaultTools") || !strings.Contains(screen(r.m), "+grep") {
		t.Fatalf("the preview should show the +grep entry (picker %q):\n%s", r.m.picker, screen(r.m))
	}
	if b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json")); strings.Contains(string(b), "grep") {
		t.Fatal("nothing may be written before Save")
	}
	r.press("down", "enter") // Save
	b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json"))
	if !strings.Contains(string(b), `"+grep"`) {
		t.Fatalf("settings.json: %s", b)
	}
	if got := r.m.applying.pending; len(got) != 1 || got[0].Needs != settings.ApplyReload {
		t.Fatalf("pending %+v: without a live bridge, turning a tool on needs a reload, not a restart", got)
	}
}

func TestToolsTurnOffAtProjectScopeNeedsARestartAndLeavesTheUserFileAlone(t *testing.T) {
	r := toolsRig(t, `{"theme":"x"}`, ``)
	r.m.set.scope = settings.Project
	r.selectRowLabel(t, "write")
	r.press("enter")
	r.press("down", "enter") // Save
	pb, _ := os.ReadFile(filepath.Join(r.project, ".pi", "settings.json"))
	if !strings.Contains(string(pb), `"-write"`) {
		t.Fatalf("project settings: %s", pb)
	}
	ub, _ := os.ReadFile(filepath.Join(r.agent, "settings.json"))
	if strings.Contains(string(ub), "write") {
		t.Fatalf("the user file must not change: %s", ub)
	}
	if got := r.m.applying.pending; len(got) != 1 || got[0].Needs != settings.ApplyRestart {
		t.Fatalf("pending %+v: without a live bridge, turning a tool off needs a restart", got)
	}
}

func TestToolsATurnedOnByAnExtensionToolExplainsWhyItCannotBeSwitchedOffHere(t *testing.T) {
	r := toolsRig(t, ``, ``)
	r.selectRowLabel(t, "subagent")
	if !strings.Contains(r.dialogText(t), "on by an extension or MCP server") {
		t.Fatalf("\n%s", r.dialogText(t))
	}
	r.press("enter")
	if !strings.Contains(r.m.toast, "nothing to change") {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestToolsWithALiveBridgeChangeTheRunningSessionAtOnceAndQueueNoApply(t *testing.T) {
	r := toolsRig(t, ``, ``)
	r.be.canSetTools = true
	r.m.set.scope = settings.Project
	r.selectRowLabel(t, "write")
	r.press("enter")
	r.press("down", "enter") // Save
	if len(r.m.applying.pending) != 0 {
		t.Fatalf("a live change needs no Apply: %+v", r.m.applying.pending)
	}
	if len(r.be.toolsSet) != 1 || strings.Join(r.be.toolsSet[0], ",") != "read,bash,edit,subagent,mcp__echo__a" {
		t.Fatalf("SetTools calls: %v (only write should have left the active set)", r.be.toolsSet)
	}
	pb, _ := os.ReadFile(filepath.Join(r.project, ".pi", "settings.json"))
	if !strings.Contains(string(pb), `"-write"`) {
		t.Fatalf("new sessions should also start without write: %s", pb)
	}
}

func TestToolsSessionOnlyKeyChangesNoFile(t *testing.T) {
	r := toolsRig(t, ``, ``)
	r.be.canSetTools = true
	r.selectRowLabel(t, "grep")
	pressRun(r.m, "o")
	if len(r.be.toolsSet) != 1 || !strings.Contains(strings.Join(r.be.toolsSet[0], ","), "grep") {
		t.Fatalf("SetTools calls: %v", r.be.toolsSet)
	}
	if _, err := os.Stat(filepath.Join(r.agent, "settings.json")); err == nil {
		b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json"))
		if strings.Contains(string(b), "grep") {
			t.Fatalf("a session-only change wrote settings: %s", b)
		}
	}
}
