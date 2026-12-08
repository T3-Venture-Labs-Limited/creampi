package app

import (
	tea "charm.land/bubbletea/v2"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func applyModel(canReload bool) (*Model, *fakeBackend) {
	be := &fakeBackend{canReload: canReload}
	m := newModel(be)
	m.Resize(140, 45)
	return m, be
}

func TestPendingListDedupesAndShowsTheFooter(t *testing.T) {
	m, _ := applyModel(true)
	if m.pendingFooter() != "" {
		t.Fatal("footer with nothing pending")
	}
	m.addPending("skill langfuse off", settings.ApplyReload)
	m.addPending("skill langfuse off", settings.ApplyReload)
	m.addPending("model patterns", settings.ApplyReload)
	if got := m.pendingFooter(); got != "2 changes pending: skill langfuse off, model patterns · a Apply" {
		t.Fatalf("%q", got)
	}
	m.addPending("tools: bash removed", settings.ApplyRestart)
	if got := m.pendingFooter(); got != "3 changes pending (1 need a restart): skill langfuse off, model patterns, tools: bash removed · a Apply" {
		t.Fatalf("%q", got)
	}
	m.addPending("model patterns", settings.ApplyRestart) // the same change now needs a restart
	if got := m.pendingFooter(); !strings.Contains(got, "(2 need a restart)") {
		t.Fatalf("%q", got)
	}
}

func TestApplyReloadsInPlaceAndKeepsTheDraftAndTheTranscript(t *testing.T) {
	m, be := applyModel(true)
	m.Update(ev("message_start", `{"message":{"role":"user","content":"earlier question"}}`))
	typeText(m, "half written prompt")
	items := len(m.list.Items())
	m.addPending("package filter", settings.ApplyReload)
	run(m, m.applyStart())
	if be.reloads != 1 || be.restarts != 0 {
		t.Fatalf("reloads %d restarts %d", be.reloads, be.restarts)
	}
	if len(m.applying.pending) != 0 || !strings.Contains(m.toast, "applied") || strings.Contains(m.toast, "restarted") {
		t.Fatalf("pending %v toast %q", m.applying.pending, m.toast)
	}
	if m.ed.Value() != "half written prompt" || len(m.list.Items()) != items || m.rebuilding {
		t.Fatalf("draft %q items %d->%d rebuilding %v", m.ed.Value(), items, len(m.list.Items()), m.rebuilding)
	}
}

func TestApplyRestartsWhenAChangeNeedsIt(t *testing.T) {
	m, be := applyModel(true)
	m.addPending("tools: bash removed", settings.ApplyRestart)
	run(m, m.applyStart())
	if be.restarts != 1 || be.reloads != 0 {
		t.Fatalf("restarts %d reloads %d", be.restarts, be.reloads)
	}
	if !strings.Contains(m.toast, "restarted on the same session") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestApplyRestartsWhenTheBridgeIsMissingAndSaysSo(t *testing.T) {
	m, be := applyModel(false)
	m.addPending("package filter", settings.ApplyReload)
	run(m, m.applyStart())
	if be.restarts != 1 || be.reloads != 0 || !strings.Contains(m.toast, "restarted") {
		t.Fatalf("restarts %d reloads %d toast %q", be.restarts, be.reloads, m.toast)
	}
}

func TestApplyWhileWorkingAsksAndWaitsForTheTurn(t *testing.T) {
	m, be := applyModel(true)
	m.working = true
	m.addPending("package filter", settings.ApplyReload)
	run(m, m.applyStart())
	if m.picker != "applywait" || !strings.Contains(screen(m), "Pi is working") || be.reloads != 0 {
		t.Fatalf("picker %q", m.picker)
	}
	pressRun(m, "enter") // wait for the turn
	if be.reloads != 0 || !m.applying.waiting || m.dialogs.Len() != 0 {
		t.Fatalf("reloads %d waiting %v", be.reloads, m.applying.waiting)
	}
	_, cmd := m.Update(ev("agent_settled", `{}`))
	run(m, cmd)
	if be.reloads != 1 || m.applying.waiting {
		t.Fatalf("after the turn: reloads %d waiting %v", be.reloads, m.applying.waiting)
	}
}

func TestApplyWhileWorkingCanAbortTheTurnFirst(t *testing.T) {
	m, be := applyModel(true)
	m.working = true
	m.addPending("package filter", settings.ApplyReload)
	run(m, m.applyStart())
	pressRun(m, "down")
	pressRun(m, "enter") // abort and apply
	if got := strings.Join(be.types(), ","); !strings.Contains(got, "abort") {
		t.Fatalf("no abort sent: %s", got)
	}
	if be.reloads != 0 {
		t.Fatal("applied before the turn ended")
	}
	_, cmd := m.Update(ev("agent_settled", `{"aborted":true}`))
	run(m, cmd)
	if be.reloads != 1 {
		t.Fatalf("reloads %d", be.reloads)
	}
}

func TestApplyWhileWorkingCancel(t *testing.T) {
	m, be := applyModel(true)
	m.working = true
	m.addPending("x", settings.ApplyReload)
	run(m, m.applyStart())
	pressRun(m, "down")
	pressRun(m, "down")
	pressRun(m, "enter")
	_, cmd := m.Update(ev("agent_settled", `{}`))
	run(m, cmd)
	if be.reloads != 0 || m.applying.waiting || len(m.applying.pending) != 1 {
		t.Fatalf("cancel applied: reloads %d", be.reloads)
	}
}

func TestFailedApplyKeepsThePendingList(t *testing.T) {
	m, be := applyModel(true)
	be.reloadErr = errors.New("the reload was not confirmed in time")
	m.addPending("package filter", settings.ApplyReload)
	run(m, m.applyStart())
	if len(m.applying.pending) != 1 || !strings.Contains(m.toast, "apply failed") || !strings.Contains(m.toast, "not confirmed") {
		t.Fatalf("pending %v toast %q", m.applying.pending, m.toast)
	}
	if m.applying.running {
		t.Fatal("still marked running")
	}
}

func TestApplyResendsSessionOverridesAfterwards(t *testing.T) {
	m, _ := applyModel(true)
	called := 0
	m.resendOverrides = func() tea.Cmd { called++; return nil }
	m.addPending("x", settings.ApplyReload)
	run(m, m.applyStart())
	if called != 1 {
		t.Fatalf("overrides re-sent %d times", called)
	}
}

func TestApplyWithNothingPendingStillReloads(t *testing.T) {
	// /reload applies: it must work even when the list is empty (edits made outside creampi)
	m, be := applyModel(true)
	run(m, m.applyStart())
	if be.reloads != 1 {
		t.Fatalf("reloads %d", be.reloads)
	}
}

// ---- session overrides in the app (task 3.2) ----

func overrideRig(t *testing.T) (*Model, *fakeBackend) {
	t.Helper()
	be := &fakeBackend{canReload: true, canOverride: true, file: "/s/one.jsonl"}
	m := newModel(be)
	m.SetStateDir(t.TempDir())
	return m, be
}

func TestSkillOffIsStoredPerSessionAndSentToTheBridge(t *testing.T) {
	m, be := overrideRig(t)
	run(m, m.toggleSkillOff("/skills/a/SKILL.md", true))
	if !m.skillOff("/skills/a/SKILL.md") || len(be.overrideCalls) != 1 || be.overrideCalls[0] != "[/skills/a/SKILL.md]/false" {
		t.Fatalf("calls %v", be.overrideCalls)
	}
	be.file = "/s/two.jsonl" // another session has its own switches
	if m.skillOff("/skills/a/SKILL.md") {
		t.Fatal("a switch leaked into another session")
	}
	run(m, m.toggleMemoryOff(true))
	if got := be.overrideCalls[len(be.overrideCalls)-1]; got != "[]/true" {
		t.Fatalf("the other session sent %s", got)
	}
	run(m, m.toggleMemoryOff(false))
	be.file = "/s/one.jsonl"
	if !m.skillOff("/skills/a/SKILL.md") || m.memoryOff() {
		t.Fatal("session one lost its state")
	}
}

func TestHelloResendsTheStoredSwitchesForThatSession(t *testing.T) {
	m, be := overrideRig(t)
	run(m, m.toggleSkillOff("/skills/a/SKILL.md", true))
	run(m, m.toggleMemoryOff(true))
	be.overrideCalls = nil
	hello := func(file string) {
		_, cmd := m.Update(BridgeEvent{Topic: "hello", Data: json.RawMessage(`{"sessionFile":"` + file + `"}`)})
		run(m, cmd)
	}
	hello("/s/one.jsonl")
	if len(be.overrideCalls) != 1 || be.overrideCalls[0] != "[/skills/a/SKILL.md]/true" {
		t.Fatalf("after hello: %v", be.overrideCalls)
	}
	hello("/s/other.jsonl") // a session with nothing switched off clears the bridge
	if got := be.overrideCalls[len(be.overrideCalls)-1]; got != "[]/false" {
		t.Fatalf("a different session must clear the switches, sent %s", got)
	}
}

func TestSwitchesWithoutTheBridgeAreExplainedNotSilent(t *testing.T) {
	m, be := overrideRig(t)
	be.canOverride = false
	run(m, m.toggleSkillOff("/x", true))
	if !strings.Contains(m.toast, "creampi extension") || m.skillOff("/x") || len(be.overrideCalls) != 0 {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestSwitchBeforeTheSessionHasAFileIsRefused(t *testing.T) {
	m, be := overrideRig(t)
	be.file = ""
	run(m, m.toggleMemoryOff(true))
	if !strings.Contains(m.toast, "send a message first") || len(be.overrideCalls) != 0 {
		t.Fatalf("toast %q calls %v", m.toast, be.overrideCalls)
	}
}
