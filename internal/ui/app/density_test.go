package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

func bashTurn(m *Model, id string, n int) {
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "out %d\\n", i)
	}
	m.Update(ev("tool_execution_start", `{"toolCallId":"`+id+`","toolName":"bash","args":{"command":"make"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"`+id+`","toolName":"bash","result":{"content":[{"type":"text","text":"`+sb.String()+`"}]},"isError":false,"durationMs":3}`))
}

// The density chosen in Settings applies to the chat at once and is kept in
// creampi's own config, not in Pi's settings.
func TestToolDensityFromSettingsRedrawsTheChatAtOnceAndIsSaved(t *testing.T) {
	r, cfg := cfgRig(t)
	bashTurn(r.m, "c1", 30)
	if out := screen(r.m); !strings.Contains(out, "… 20 more lines") {
		t.Fatalf("balanced shows ten lines:\n%s", out)
	}
	settingsBefore := r.userFile(t)
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Tool density")
	pressRun(r.m, "enter")
	pressRun(r.m, "up") // balanced -> compact
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if r.m.clock.Density != chat.Compact {
		t.Fatalf("density %s", r.m.clock.Density)
	}
	if saved := config.Load(cfg); saved.ToolDensity != "compact" {
		t.Fatalf("config %+v", saved)
	}
	if r.userFile(t) != settingsBefore {
		t.Fatal("density must not touch Pi's settings")
	}
	r.m.closeDialog()
	if out := screen(r.m); !strings.Contains(out, "… 27 more lines") { // three lines now
		t.Fatalf("the chat did not redraw at compact:\n%s", out)
	}
}

func TestZRExpandsEveryToolInTheChatAndZMFoldsThemBack(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 60)
	bashTurn(m, "c1", 30)
	bashTurn(m, "c2", 30)
	pressRun(m, "tab") // chat focus
	if strings.Count(screen(m), "more lines") != 2 {
		t.Fatalf("setup:\n%s", screen(m))
	}
	pressRun(m, "z")
	pressRun(m, "R")
	if out := screen(m); strings.Contains(out, "more lines") || !strings.Contains(out, "out 1") || !strings.Contains(out, "every tool expanded") {
		t.Fatalf("expand all:\n%s", out)
	}
	pressRun(m, "z")
	pressRun(m, "M")
	if out := screen(m); strings.Count(out, "more lines") != 2 || !strings.Contains(out, "tools folded to balanced") {
		t.Fatalf("fold back:\n%s", out)
	}
}

func TestToolDensityIsReadFromTheConfigAtStart(t *testing.T) {
	m := newModel(&fakeBackend{})
	path := t.TempDir() + "/config.json"
	if err := config.Save(path, config.File{ToolDensity: "verbose"}); err != nil {
		t.Fatal(err)
	}
	m.loadConfigFrom(path)
	if m.clock.Density != chat.Verbose {
		t.Fatalf("density %s", m.clock.Density)
	}
}
