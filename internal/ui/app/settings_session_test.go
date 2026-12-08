package app

import (
	"fmt"
	"strings"
	"testing"
)

func sessionRig(t *testing.T, user string) *setRig {
	t.Helper()
	r := newSetRig(t, true, user, ``)
	r.m.model, r.m.modelName, r.m.provider, r.m.thinking = "fake/fake-1", "fake-1", "fake", "medium"
	r.m.live.steering, r.m.live.followUp = "all", "one-at-a-time"
	on := true
	r.m.live.autoCompact = &on
	run(r.m, r.m.openSettings(setSession))
	return r
}

func (r *setRig) lastCall() string {
	if len(r.be.calls) == 0 {
		return ""
	}
	c := r.be.calls[len(r.be.calls)-1]
	out := fmt.Sprint(c["type"])
	for _, k := range []string{"level", "mode", "enabled", "modelId"} {
		if v, ok := c[k]; ok {
			out += " " + fmt.Sprint(v)
		}
	}
	return out
}

func TestSessionTabShowsLiveValuesWithTheirSource(t *testing.T) {
	r := sessionRig(t, `{"steeringMode":"all"}`)
	got := r.labels()
	for _, want := range []string{"Model | fake/fake-1 · this session", "Thinking level | medium · default", "Steering mode | all · user", "Follow-up mode | one-at-a-time · default", "Auto-compaction | on · default"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestEachLiveChangeSendsItsRPCAndLeavesSettingsAlone(t *testing.T) {
	r := sessionRig(t, `{"keep":1}`)
	before := r.userFile(t)
	cases := []struct {
		row   string
		keys  []string
		wants string
	}{
		{"Thinking level", []string{"down", "enter"}, "set_thinking_level"},
		{"Steering mode", []string{"down", "enter"}, "set_steering_mode one-at-a-time"},
		{"Follow-up mode", []string{"up", "enter"}, "set_follow_up_mode all"},
		{"Auto-compaction", nil, "set_auto_compaction false"},
	}
	for _, c := range cases {
		r.selectRowLabel(t, c.row)
		r.press("enter")
		for _, k := range c.keys {
			r.press(k)
		}
		if got := r.lastCall(); !strings.HasPrefix(got, c.wants) {
			t.Errorf("%s: last call %q, want %q", c.row, got, c.wants)
		}
	}
	if r.userFile(t) != before || len(r.m.applying.pending) != 0 {
		t.Fatalf("a session change touched settings or needs Apply: %s", r.userFile(t))
	}
	got := r.labels()
	for _, want := range []string{"Steering mode | one-at-a-time · session", "Auto-compaction | off · session"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestSaveAsDefaultWritesTheKeyAtTheChosenScopeAfterPreview(t *testing.T) {
	r := sessionRig(t, `{"keep":1}`)
	r.m.live.steering = "one-at-a-time"
	r.selectRowLabel(t, "Steering mode")
	r.press("d")
	if r.m.picker != "setsave" {
		t.Fatalf("no preview: %q", r.m.picker)
	}
	if strings.Contains(r.userFile(t), "steeringMode") {
		t.Fatal("written before Save")
	}
	r.press("down", "enter")
	if f := r.userFile(t); !strings.Contains(f, `"steeringMode":"one-at-a-time"`) || !strings.Contains(f, `"keep":1`) {
		t.Fatalf("%s", f)
	}
	r.selectRowLabel(t, "Auto-compaction")
	r.m.live.autoCompact = func() *bool { b := false; return &b }()
	r.press("d", "down", "enter")
	if f := r.userFile(t); !strings.Contains(f, `"enabled":false`) {
		t.Fatalf("%s", f)
	}
	r.selectRowLabel(t, "Thinking level")
	r.m.thinking = "high"
	r.press("d", "down", "enter")
	if f := r.userFile(t); !strings.Contains(f, `"defaultThinkingLevel":"high"`) {
		t.Fatalf("%s", f)
	}
}

func TestModelRowSwitchesTheSessionModelAndReturnsToSettings(t *testing.T) {
	r := sessionRig(t, `{"keep":1}`)
	r.m.models = []modelInfo{{ID: "fake-1", Name: "fake-1", Provider: "fake"}, {ID: "gpt-5", Name: "GPT-5", Provider: "openai"}}
	before := r.userFile(t)
	r.selectRowLabel(t, "Model")
	r.press("enter")
	if r.m.picker != "model" || r.m.modelPickFor != "session" {
		t.Fatalf("picker %q for %q", r.m.picker, r.m.modelPickFor)
	}
	r.press("down", "enter")
	if r.m.picker != "settings" || r.m.modelPickFor != "" {
		t.Fatalf("should be back on Settings: picker %q", r.m.picker)
	}
	sent := false
	for _, c := range r.be.calls {
		sent = sent || (c["type"] == "set_model" && c["modelId"] == "gpt-5")
	}
	if !sent {
		t.Fatalf("set_model for gpt-5 was not sent: %v", r.be.calls)
	}
	if r.userFile(t) != before {
		t.Fatal("a session model change touched settings.json")
	}
	// esc from the picker also returns to Settings
	r.selectRowLabel(t, "Model")
	r.press("enter")
	r.press("esc")
	if r.m.picker != "settings" || r.m.modelPickFor != "" {
		t.Fatalf("esc: picker %q for %q", r.m.picker, r.m.modelPickFor)
	}
}

// Found in the live run: typing in a prompt above the Settings screen rewrote
// that prompt's help line with the tab's.
func TestAPromptAboveSettingsKeepsItsOwnHelpLine(t *testing.T) {
	r := sessionRig(t, ``)
	run(r.m, r.m.openSettings(setModels))
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "fake/*")
	top := r.m.dialogs.Top()
	if !top.Input || !strings.Contains(top.Help, "enter save · esc cancel") {
		t.Fatalf("input=%v help=%q", top.Input, top.Help)
	}
}

// Found in the live run: after "save as default" the row kept saying "session".
func TestSavingADefaultUpdatesTheRowSourceAtOnce(t *testing.T) {
	r := sessionRig(t, `{}`)
	r.m.thinking = "high"
	r.m.set.set.SetSession("defaultThinkingLevel", "high")
	r.m.refreshSettings()
	if !strings.Contains(r.labels(), "Thinking level | high · session") {
		t.Fatalf("setup: %s", r.labels())
	}
	r.selectRowLabel(t, "Thinking level")
	r.press("d", "down", "enter")
	if !strings.Contains(r.labels(), "Thinking level | high · user") {
		t.Fatalf("%s", r.labels())
	}
}

// Found under full CPU load: a get_state refresh issued before a Session-tab
// change arrived after it and put the old value back.
func TestAStaleStateRefreshDoesNotUndoALiveChange(t *testing.T) {
	r := sessionRig(t, `{}`)
	m := r.m
	m.loadFacts() // refresh #1 is on its way ...
	stale := factsMsg{seq: m.factsSeq, thinking: "medium", steering: "all", followUp: "one-at-a-time"}
	m.liveSet(liveSetMsg{key: "steeringMode", value: "one-at-a-time"}) // ... the user changes steering ...
	m.applyFacts(stale)                                                // ... and the old answer lands
	if m.live.steering != "one-at-a-time" {
		t.Fatalf("the stale refresh put %q back", m.live.steering)
	}
	// thinking too
	m.thinking = "high"
	m.liveFloor = m.factsSeq
	m.applyFacts(factsMsg{seq: m.factsSeq, thinking: "off"})
	if m.thinking != "high" {
		t.Fatalf("thinking %q", m.thinking)
	}
	// a refresh issued after the change is believed
	m.loadFacts()
	m.applyFacts(factsMsg{seq: m.factsSeq, thinking: "low", steering: "all"})
	if m.thinking != "low" || m.live.steering != "all" {
		t.Fatalf("a fresh refresh should win: %q %q", m.thinking, m.live.steering)
	}
}
