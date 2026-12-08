package app

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// recordedWidgets are the real setWidget events of pi-subagents 0.73.1.
func recordedWidgets(t *testing.T) []string {
	t.Helper()
	f, err := os.Open("../../../testdata/subagents/async-widgets.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

func TestSubagentWidgetIsParsedAsDataAndNeverDrawn(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 45)
	maxRunning := 0
	for _, line := range recordedWidgets(t) {
		var e map[string]any
		_ = json.Unmarshal([]byte(line), &e)
		e["type"] = "extension_ui_request"
		b, _ := json.Marshal(e)
		m.Update(ev("extension_ui_request", string(b)))
		r, _ := m.subCounts()
		maxRunning = max(maxRunning, r)
		if strings.Contains(screen(m), "PI_SUBAGENT_ASYNC_JSON") || len(m.widgets) != 0 {
			t.Fatalf("the snapshot widget was drawn:\n%s", screen(m))
		}
	}
	if maxRunning < 2 {
		t.Fatalf("running count peaked at %d", maxRunning)
	}
	if r, a := m.subCounts(); r != 0 || a != 0 || !m.subs.seen {
		t.Fatalf("at the end: %d running, %d attention, seen %v", r, a, m.subs.seen)
	}
}

func TestClearedSubagentWidgetEmptiesTheSnapshot(t *testing.T) {
	m := newModel(&fakeBackend{})
	lines := recordedWidgets(t)
	var e map[string]any
	_ = json.Unmarshal([]byte(lines[3]), &e)
	b, _ := json.Marshal(e)
	m.Update(ev("extension_ui_request", string(b)))
	if len(m.subs.snap.Runs) == 0 {
		t.Fatal("no runs parsed")
	}
	m.Update(ev("extension_ui_request", `{"id":"x","method":"setWidget","widgetKey":"subagent-async"}`))
	if len(m.subs.snap.Runs) != 0 {
		t.Fatal("a cleared widget must clear the runs")
	}
}

func TestOtherExtensionsWidgetsStillDrawAlongsideTheSnapshot(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 45)
	m.Update(ev("extension_ui_request", `{"id":"w","method":"setWidget","widgetKey":"mine","widgetLines":["MY-WIDGET-LINE"],"widgetPlacement":"aboveEditor"}`))
	if !strings.Contains(screen(m), "MY-WIDGET-LINE") {
		t.Fatal("another extension's widget disappeared")
	}
}

func TestSubTempRootUsesTheEnvironment(t *testing.T) {
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", "/state/pi/subagents-runtime")
	m := newModel(&fakeBackend{})
	if got := m.subTempRoot(); got != "/state/pi/subagents-runtime" {
		t.Fatal(got)
	}
}

// ---- counts, notices, attention (task 5.5) ----

func widgetEv(runs string) PiEvent {
	snap := `{"kind":"pi-subagents.async-status-snapshot","version":1,"generatedAt":9,"runs":[` + runs + `]}`
	b, _ := json.Marshal(map[string]any{"id": "w", "method": "setWidget", "widgetKey": "subagent-async", "widgetLines": []string{"PI_SUBAGENT_ASYNC_JSON:" + snap}})
	return ev("extension_ui_request", string(b))
}

func runJSON(id, state string, extra string) string {
	return `{"id":"` + id + `","kind":"subagent","label":"` + id + `","state":"` + state + `","startedAt":1` + extra + `}`
}

func subModel() *Model {
	m := newModel(&fakeBackend{})
	m.Resize(140, 45)
	return m
}

func TestStatusLineCountsRunningAndAttentionAndHidesAtZero(t *testing.T) {
	m := subModel()
	if strings.Contains(screen(m), "running") {
		t.Fatal("counts shown with no runs")
	}
	m.Update(widgetEv(runJSON("a", "running", "") + "," + runJSON("b", "running", "") + "," + runJSON("c", "queued", "")))
	if out := screen(m); !strings.Contains(out, subMark+" 3 running") || strings.Contains(out, "need attention") {
		t.Fatalf("\n%s", out)
	}
	m.Update(widgetEv(runJSON("a", "running", "") + "," + runJSON("b", "running", `,"activity":{"state":"needs_attention"}`)))
	out := screen(m)
	if !strings.Contains(out, subMark+" 1 running") || !strings.Contains(out, "! 1 need attention") {
		t.Fatalf("\n%s", out)
	}
	m.Update(widgetEv(runJSON("a", "complete", "") + "," + runJSON("b", "complete", "")))
	if strings.Contains(screen(m), "running") || strings.Contains(screen(m), "need attention") {
		t.Fatalf("counts must hide when both are zero:\n%s", screen(m))
	}
}

func TestAttentionCountUsesAWarningColour(t *testing.T) {
	m := subModel()
	m.Update(widgetEv(runJSON("a", "running", `,"activity":{"state":"needs_attention"}`) + "," + runJSON("b", "running", "")))
	raw := m.Render()
	i := strings.Index(raw, "need attention")
	j := strings.Index(raw, "1 running")
	if i < 0 || j < 0 {
		t.Fatal("counts missing")
	}
	// each count is wrapped in its own colour sequence, and they differ
	colour := func(at int) string {
		k := strings.LastIndex(raw[:at], "\x1b[")
		return raw[k:at]
	}
	if colour(i) == colour(j) {
		t.Fatalf("running and attention share a colour: %q", colour(i))
	}
}

func customEv(typ string, display bool, text string, details string) PiEvent {
	m := map[string]any{"role": "custom", "customType": typ, "display": display, "content": text}
	if details != "" {
		m["details"] = json.RawMessage(details)
	}
	b, _ := json.Marshal(map[string]any{"message": m})
	return ev("message_start", string(b))
}

func TestHiddenSuccessfulCompletionOnlyDropsTheCount(t *testing.T) {
	m := subModel()
	m.Update(widgetEv(runJSON("a", "running", "")))
	m.Update(customEv("subagent-notify", false, "scout finished: all good", `{"status":"completed"}`))
	m.Update(widgetEv(runJSON("a", "complete", "")))
	if out := screen(m); strings.Contains(out, "scout finished") || strings.Contains(out, "[subagent") {
		t.Fatalf("a hidden completion became a row:\n%s", out)
	}
	if r, _ := m.subCounts(); r != 0 {
		t.Fatalf("running %d", r)
	}
}

func TestDisplayedFailureShowsALabelledErrorRow(t *testing.T) {
	// pi-subagents 0.73.1 sends a failure as text only: no details field
	m := subModel()
	m.Update(customEv("subagent-notify", true, "Background task failed: **worker**\n\nworker:\ntests did not pass", ""))
	out := screen(m)
	if !strings.Contains(out, "[subagent]") || !strings.Contains(out, "tests did not pass") {
		t.Fatalf("\n%s", out)
	}
	var row *chat.Notice
	for _, it := range m.list.Items() {
		if n, ok := it.(*chat.Notice); ok {
			row = n
		}
	}
	if row == nil || !row.IsErr() {
		t.Fatal("the failure row is not marked as a failure")
	}
	// a status field still works when a pi-subagents sends one
	if _, failed := noticeLabel("subagent-notify", json.RawMessage(`{"status":"failed"}`), "worker done"); !failed {
		t.Fatal("details.status is ignored")
	}
	if _, failed := noticeLabel("subagent-notify", nil, "Background task completed: **worker**"); failed {
		t.Fatal("a success marked as a failure")
	}
}

func TestTheFourNoticeTypesAreLabelled(t *testing.T) {
	cases := map[string]string{
		"subagent-notify":             "[subagent]",
		"subagent_supervisor_request": "[subagent needs attention]",
		"subagent_control_notice":     "[subagent control]",
		"subagent_steering_notice":    "[subagent steering]",
		"something-else":              "[something-else]",
	}
	for typ, want := range cases {
		m := subModel()
		m.Update(customEv(typ, true, "text for "+typ, ""))
		if out := screen(m); !strings.Contains(out, want) || !strings.Contains(out, "text for "+typ) {
			t.Errorf("%s:\n%s", typ, out)
		}
	}
}

func TestHiddenNoticesOfAnyTypeNeverShow(t *testing.T) {
	m := subModel()
	for _, typ := range []string{"subagent-notify", "subagent_supervisor_request", "subagent_control_notice", "subagent_steering_notice"} {
		m.Update(customEv(typ, false, "SHOULD-NOT-SHOW-"+typ, ""))
	}
	if strings.Contains(screen(m), "SHOULD-NOT-SHOW") {
		t.Fatalf("\n%s", screen(m))
	}
}

func TestAttentionRaisesADesktopNotificationOnlyWhenUnfocusedAndOncePerRise(t *testing.T) {
	m := subModel()
	var sent []string
	m.onNotify = func(title, body string) tea.Cmd { sent = append(sent, title+"|"+body); return nil }
	m.notifyOn = true
	m.Update(tea.BlurMsg{})
	needs := runJSON("a", "running", `,"activity":{"state":"needs_attention"}`)
	_, cmd := m.Update(widgetEv(needs))
	run(m, cmd)
	if len(sent) != 1 || !strings.Contains(sent[0], "needs attention") {
		t.Fatalf("sent %v", sent)
	}
	// the same snapshot again, or an update that keeps it: no new notification
	_, cmd = m.Update(widgetEv(needs))
	run(m, cmd)
	if len(sent) != 1 {
		t.Fatalf("notified again for an unchanged count: %v", sent)
	}
	// it clears, then rises again: notify again
	m.Update(widgetEv(runJSON("a", "running", "")))
	_, cmd = m.Update(widgetEv(needs))
	run(m, cmd)
	if len(sent) != 2 {
		t.Fatalf("a new rise should notify: %v", sent)
	}
	// focused: never
	m.Update(tea.FocusMsg{})
	m.Update(widgetEv(runJSON("a", "running", "")))
	_, cmd = m.Update(widgetEv(needs))
	run(m, cmd)
	if len(sent) != 2 {
		t.Fatalf("notified while focused: %v", sent)
	}
}

func TestFleetPanelMarksTheChildNeedingAttention(t *testing.T) {
	m := subModel()
	m.cwd = t.TempDir()
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", t.TempDir())
	m.Update(widgetEv(`{"id":"r1","kind":"workflow","label":"w","state":"running","startedAt":1,"children":[` +
		`{"id":"a","kind":"step","label":"a","state":"running","startedAt":1,"activity":{"state":"needs_attention"}},` +
		`{"id":"b","kind":"step","label":"b","state":"running","startedAt":1}]}`))
	m.be = &fakeBackend{subCtl: true}
	run(m, m.openFleet())
	if out := screen(m); !strings.Contains(out, "└ ! a") || !strings.Contains(out, "└ ◐ b") || !strings.Contains(out, "1 need attention") {
		t.Fatalf("\n%s", out)
	}
}

// Keeping pi-subagents' own widget shows it, and the fleet still reads it as data.
func TestKeepingTheSubagentWidgetStillFillsTheFleet(t *testing.T) {
	for _, keep := range []bool{false, true} {
		m := subModel()
		if keep {
			m.keepUI = []string{"pi-subagents"}
			m.matcher.Keep(m.keepUI)
		}
		m.Update(widgetEv(runJSON("a", "running", "")))
		if !m.subs.seen {
			t.Fatalf("keep=%v: the fleet did not read the widget", keep)
		}
		if _, shown := m.widgets["subagent-async"]; shown != keep {
			t.Fatalf("keep=%v: widget shown=%v", keep, shown)
		}
	}
}
