package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reasoningModel is a chat on a settings folder with the given settings.json, showing
// a finished reasoning block.
func reasoningModel(t *testing.T, userSettings string) *Model {
	t.Helper()
	dir := t.TempDir()
	if userSettings != "" {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(userSettings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.SetAgentDir(dir)
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	m.Update(upd("thinking_delta", `,"contentIndex":0,"delta":"let me think it through"`))
	m.Update(upd("thinking_end", `,"contentIndex":0,"content":"let me think it through carefully"`))
	return m
}

func TestReasoningIsShownByDefaultLikePlainPiAndHiddenWhenHideThinkingBlockIsOn(t *testing.T) {
	if out := screen(reasoningModel(t, "")); !strings.Contains(out, "let me think it through carefully") {
		t.Fatalf("no setting: Pi shows reasoning:\n%s", out)
	}
	if out := screen(reasoningModel(t, `{"hideThinkingBlock":false}`)); !strings.Contains(out, "carefully") {
		t.Fatalf("false:\n%s", out)
	}
	out := screen(reasoningModel(t, `{"hideThinkingBlock":true}`))
	if strings.Contains(out, "carefully") || !strings.Contains(out, "✻ Thought") {
		t.Fatalf("true: a label only:\n%s", out)
	}
}

func TestExpandingAHiddenBlockStillShowsItsText(t *testing.T) {
	m := reasoningModel(t, `{"hideThinkingBlock":true}`)
	pressRun(m, "tab")
	pressRun(m, "K")
	for i := 0; i < 4 && !strings.Contains(screen(m), "carefully"); i++ {
		pressRun(m, "space")
		if !strings.Contains(screen(m), "carefully") {
			pressRun(m, "K")
		}
	}
	if !strings.Contains(screen(m), "carefully") {
		t.Fatalf("space on the label should open the text:\n%s", screen(m))
	}
}

// Changing it in Settings takes effect on screen at once: creampi draws the reasoning.
func TestHideReasoningInSettingsAppliesToTheChatAtOnce(t *testing.T) {
	r := piRig(t, `{}`)
	r.m.SetAgentDir(r.agent)
	r.m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	r.m.Update(upd("thinking_start", `,"contentIndex":0`))
	r.m.Update(upd("thinking_end", `,"contentIndex":0,"content":"deep thoughts here"`))
	if !strings.Contains(screen(r.m), "deep thoughts here") {
		t.Fatal("setup: shown by default")
	}
	r.searchFor("hide reasoning")
	r.selectRow(t, "pikey", "hideThinkingBlock")
	r.press("enter") // the switch turns on
	r.saveAtPreview(t)
	r.press("esc")
	r.press("esc")
	if out := screen(r.m); strings.Contains(out, "deep thoughts here") || !strings.Contains(out, "✻ Thought") {
		t.Fatalf("hiding applies to the chat at once:\n%s", out)
	}
}

func TestAProjectsHideThinkingBlockOverridesTheUsersForThatFolder(t *testing.T) {
	agent, project := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"hideThinkingBlock":true}`), 0o600)
	os.MkdirAll(filepath.Join(project, ".pi"), 0o755)
	os.WriteFile(filepath.Join(project, ".pi", "settings.json"), []byte(`{"hideThinkingBlock":false}`), 0o600)
	os.WriteFile(filepath.Join(agent, "trust.json"), []byte(`{"`+project+`": true}`), 0o600)
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.SetCwd(project)
	m.SetAgentDir(agent)
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	m.Update(upd("thinking_end", `,"contentIndex":0,"content":"project says show"`))
	if !strings.Contains(screen(m), "project says show") {
		t.Fatalf("the trusted project's false wins over the user's true:\n%s", screen(m))
	}
}
