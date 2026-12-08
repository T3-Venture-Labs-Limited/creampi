package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func entryLine(typ, id string) string { return `{"type":"` + typ + `","id":"` + id + `"}` + "\n" }

// piWithEntries answers get_entries from `mine` (Pi's memory) and get_messages empty.
func piWithEntries(mine *[]string) func(map[string]any) (rpc.Response, error) {
	return func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_entries" {
			var es []map[string]string
			skip := c["since"] != nil
			for _, id := range *mine {
				if skip {
					skip = id != c["since"]
					continue
				}
				es = append(es, map[string]string{"id": id})
			}
			b, _ := json.Marshal(map[string]any{"entries": es})
			return rpc.Response{Success: true, Data: b}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[]}`)}, nil
	}
}

func appendTo(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

// tick delivers one watch cycle: the poll command and its result.
func tick(m *Model) {
	run(m, func() tea.Msg { return watchTick{m.watchGen} })
}

func watched(t *testing.T) (*Model, *fakeBackend, string, *[]string) {
	t.Helper()
	mine := []string{"a1"}
	f := filepath.Join(t.TempDir(), "s.jsonl")
	appendTo(t, f, entryLine("session", "h")+entryLine("message", "a1"))
	be := &fakeBackend{file: f, respond: piWithEntries(&mine)}
	m := newModel(be)
	run(m, m.Init())
	if m.watch == nil {
		t.Fatal("watcher not started")
	}
	return m, be, f, &mine
}

func TestOwnIdleWriteRaisesNothingAndSubmitStaysEnabled(t *testing.T) {
	m, be, f, mine := watched(t)
	*mine = append(*mine, "custom1") // an extension's message, in Pi's memory first
	appendTo(t, f, entryLine("custom_message", "custom1"))
	tick(m)
	if m.outside != nil || strings.Contains(screen(m), "changed outside") {
		t.Fatal("banner raised for Pi's own write")
	}
	typeText(m, "hello")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	if !contains(be.types(), "prompt") {
		t.Fatalf("submit blocked: %v", be.types())
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestExternalAppendShowsBannerBlocksSubmitAndKeepsDraft(t *testing.T) {
	m, be, f, _ := watched(t)
	appendTo(t, f, entryLine("message", "evil"))
	tick(m)
	out := screen(m)
	if m.outside == nil || !strings.Contains(out, "session changed outside creampi") || !strings.Contains(out, "ctrl+r") {
		t.Fatalf("no banner:\n%s", out)
	}
	typeText(m, "my draft")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
	for _, ty := range []string{"prompt", "steer", "follow_up", "bash"} {
		if contains(be.types(), ty) {
			t.Fatalf("%s was sent while blocked", ty)
		}
	}
	if m.ed.Value() != "my draft" {
		t.Fatalf("draft lost: %q", m.ed.Value())
	}
	if !strings.Contains(screen(m), "ctrl+r re-open") {
		t.Error("help bar should offer the actions")
	}
}

func TestReopenClearsBannerReloadsAndRestartsWatching(t *testing.T) {
	m, be, f, mine := watched(t)
	appendTo(t, f, entryLine("message", "evil"))
	tick(m)
	gen := m.watchGen
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	run(m, cmd)
	if be.reopens != 1 || m.outside != nil || m.watchGen == gen || m.watch == nil {
		t.Fatalf("reopens=%d outside=%v gen %d->%d watch=%v", be.reopens, m.outside, gen, m.watchGen, m.watch != nil)
	}
	*mine = append(*mine, "evil") // Pi now has it
	tick(m)
	if m.outside != nil {
		t.Fatal("re-baselined watcher flagged the entry again")
	}
}

func TestForkClonesAndFailureKeepsBanner(t *testing.T) {
	m, be, f, _ := watched(t)
	appendTo(t, f, entryLine("message", "evil"))
	tick(m)
	be.switchErr = os.ErrPermission
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	run(m, cmd)
	if be.clones != 1 || m.outside == nil || !strings.Contains(m.toast, "fork") {
		t.Fatalf("clones=%d outside=%v toast=%q", be.clones, m.outside, m.toast)
	}
	be.switchErr = nil
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	run(m, cmd)
	if be.clones != 2 || m.outside != nil {
		t.Fatalf("clones=%d outside=%v", be.clones, m.outside)
	}
}

func TestStaleWatchResultsAreIgnored(t *testing.T) {
	m, _, _, _ := watched(t)
	m.Update(watchResult{gen: m.watchGen - 1, foreign: []string{"x"}})
	if m.outside != nil {
		t.Fatal("stale generation accepted")
	}
}
