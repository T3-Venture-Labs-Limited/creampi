package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func writes(be *fakeBackend) []map[string]any {
	be.mu.Lock()
	defer be.mu.Unlock()
	out := make([]map[string]any, len(be.writes))
	for i, w := range be.writes {
		b, _ := json.Marshal(w)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		out[i] = m
	}
	return out
}

func openExt(t *testing.T, m *Model, body string) {
	t.Helper()
	_, cmd := m.Update(ev("extension_ui_request", body))
	run(m, cmd)
}

// skipGrace moves the clock past the 300 ms window so the next keys belong to
// the dialog. Tests of that window do not call this.
func skipGrace(m *Model) {
	if m.graceUntil.IsZero() {
		return
	}
	now := m.graceUntil.Add(time.Millisecond)
	m.now = func() time.Time { return now }
}

func TestSelectSendsTheChosenValueOnce(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	openExt(t, m, `{"id":"uuid-1","method":"select","title":"Allow dangerous command?","options":["Allow","Block"]}`)
	if !strings.Contains(screen(m), "Allow") || !strings.Contains(screen(m), "Block") {
		t.Fatalf("options missing:\n%s", screen(m))
	}
	skipGrace(m)
	pressRun(m, "j")
	pressRun(m, "enter")
	got := writes(be)
	if len(got) != 1 || got[0]["id"] != "uuid-1" || got[0]["value"] != "Block" || got[0]["cancelled"] != nil {
		t.Fatalf("response %+v", got)
	}
	pressRun(m, "enter")
	if len(writes(be)) != 1 {
		t.Fatal("a second response was sent")
	}
}

func TestEscCancelsAnInputDialog(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	typeText(m, "half written")
	openExt(t, m, `{"id":"uuid-3","method":"input","title":"Enter a value","placeholder":"type something..."}`)
	skipGrace(m)
	pressRun(m, "esc")
	got := writes(be)
	if len(got) != 1 || got[0]["id"] != "uuid-3" || got[0]["cancelled"] != true {
		t.Fatalf("cancel %+v", got)
	}
	if m.ed.Value() != "half written" || m.dialogs.Len() != 0 {
		t.Fatalf("draft %q open %d", m.ed.Value(), m.dialogs.Len())
	}
}

func TestTimeoutClosesWithoutAResponse(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	openExt(t, m, `{"id":"uuid-2","method":"confirm","title":"Clear session?","timeout":5000}`)
	if !strings.Contains(screen(m), "5s left") && !strings.Contains(screen(m), "esc cancel") {
		t.Fatalf("countdown missing:\n%s", screen(m))
	}
	now = start.Add(6 * time.Second)
	m.Update(dialogTick{id: "uuid-2"})
	if len(writes(be)) != 0 {
		t.Fatalf("timeout must not send a response: %+v", writes(be))
	}
	if m.dialogs.Len() != 0 {
		t.Fatal("dialog still open after the timeout")
	}
}

func TestQueuedRequestsShowInOrder(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	openExt(t, m, `{"id":"first","method":"select","title":"First","options":["A","B"]}`)
	openExt(t, m, `{"id":"second","method":"confirm","title":"Second"}`)
	if strings.Contains(screen(m), "Second") {
		t.Fatal("the second request showed before the first was answered")
	}
	skipGrace(m)
	pressRun(m, "enter")
	if writes(be)[0]["id"] != "first" || writes(be)[0]["value"] != "A" {
		t.Fatalf("first response %+v", writes(be))
	}
	if !strings.Contains(screen(m), "Second") {
		t.Fatalf("queued dialog did not open:\n%s", screen(m))
	}
	skipGrace(m)
	pressRun(m, "esc")
	got := writes(be)
	if len(got) != 2 || got[1]["id"] != "second" || got[1]["cancelled"] != true {
		t.Fatalf("second response %+v", got)
	}
}

func TestKeysInTheGraceWindowLandInTheEditor(t *testing.T) {
	m := newModel(&fakeBackend{})
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	typeText(m, "hel")
	openExt(t, m, `{"id":"c","method":"confirm","title":"Save?"}`)
	now = start.Add(100 * time.Millisecond)
	typeText(m, "lo")
	now = start.Add(500 * time.Millisecond)
	typeText(m, "X")
	pressRun(m, "esc")
	if m.ed.Value() != "hello" {
		t.Fatalf("draft %q, want hello (X must not have been lost or applied)", m.ed.Value())
	}
}

func TestEditorDialogSendsItsText(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	openExt(t, m, `{"id":"uuid-4","method":"editor","title":"Edit","prefill":"Line 1"}`)
	skipGrace(m)
	pressRun(m, "!")
	pressRun(m, "enter")
	got := writes(be)
	if len(got) != 1 || got[0]["value"] != "Line 1!" {
		t.Fatalf("editor response %+v", got)
	}
}

func TestConfirmYesSendsConfirmed(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	openExt(t, m, `{"id":"c1","method":"confirm","title":"Clear?"}`)
	skipGrace(m)
	pressRun(m, "enter")
	got := writes(be)
	if len(got) != 1 || got[0]["confirmed"] != true {
		t.Fatalf("%+v", got)
	}
	_ = tea.KeyEnter
}
