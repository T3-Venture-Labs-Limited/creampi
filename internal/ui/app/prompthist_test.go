package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// histRig is a model whose open session has two prompts and whose folder has one earlier session.
func histRig(t *testing.T) *Model {
	t.Helper()
	dir := t.TempDir()
	line := func(text, at string) string {
		return `{"type":"message","id":"x","timestamp":"` + at + `","message":{"role":"user","content":[{"type":"text","text":"` + text + `"}]}}`
	}
	write := func(name string, lines ...string) string {
		p := filepath.Join(dir, name)
		body := `{"type":"session","version":3,"id":"` + name + `","cwd":"/w"}` + "\n" + strings.Join(lines, "\n") + "\n"
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("2026-11-01_old.jsonl", line("deploy the preview branch", "2026-11-01T09:00:00.000Z"), line("run the tests", "2026-11-01T09:05:00.000Z"))
	open := write("2026-12-01_open.jsonl")
	m := newModel(&fakeBackend{file: open})
	m.ed.SetHistory([]string{"fix the fee rounding", "run the tests"})
	return m
}

func ctrlR() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl} }

func histLabels(m *Model) string {
	var out []string
	for _, it := range m.dialogs.Top().Items {
		if it.Header {
			out = append(out, "["+it.Label+"]")
		} else {
			out = append(out, it.Label)
		}
	}
	return strings.Join(out, " | ")
}

func TestCtrlRListsThisSessionsPromptsThenTheFoldersNewestFirstOnceEach(t *testing.T) {
	m := histRig(t)
	_, cmd := m.Update(ctrlR())
	if m.picker != "prompthist" || !m.dialogs.Top().Searching {
		t.Fatalf("picker %q, searching %v", m.picker, m.dialogs.Top() != nil && m.dialogs.Top().Searching)
	}
	if got := histLabels(m); got != "[This session] | run the tests | fix the fee rounding" {
		t.Fatalf("before the other sessions are read: %s", got)
	}
	run(m, cmd) // the other sessions are read off the UI goroutine
	want := "[This session] | run the tests | fix the fee rounding | [Other sessions in this folder] | deploy the preview branch"
	if got := histLabels(m); got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	if out := screen(m); !strings.Contains(out, "Prompt history") || !strings.Contains(out, "deploy the preview branch") {
		t.Fatalf("the window:\n%s", out)
	}
}

func TestTypingSearchesAtOnceAndEnterPutsThePromptBackToEdit(t *testing.T) {
	m := histRig(t)
	_, cmd := m.Update(ctrlR())
	run(m, cmd)
	typeText(m, "preview deploy") // every word, in any order
	if got := histLabels(m); got != "[Other sessions in this folder] | deploy the preview branch" {
		t.Fatalf("filtered: %s", got)
	}
	if pv := strings.Join(m.dialogs.Top().Preview, "\n"); pv != "deploy the preview branch" {
		t.Fatalf("the side pane shows %q", pv)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.picker != "" || m.dialogs.Len() != 0 || m.focus != keys.Editor {
		t.Fatalf("picker %q, dialogs %d, focus %v", m.picker, m.dialogs.Len(), m.focus)
	}
	if got := m.ed.Value(); got != "deploy the preview branch" {
		t.Fatalf("the prompt holds %q", got)
	}
	for _, c := range m.be.(*fakeBackend).calls {
		if c["type"] == "prompt" {
			t.Fatal("choosing a prompt must not send it")
		}
	}
}

func TestWhatIsInThePromptIsTheFirstSearchAndEscLeavesItAsItWas(t *testing.T) {
	m := histRig(t)
	typeText(m, "fee")
	_, cmd := m.Update(ctrlR())
	run(m, cmd)
	if got := histLabels(m); got != "[This session] | fix the fee rounding" {
		t.Fatalf("the draft was not the search: %s", got)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.picker != "" || m.dialogs.Len() != 0 || m.ed.Value() != "fee" {
		t.Fatalf("one esc must close it and keep the draft: picker %q, prompt %q", m.picker, m.ed.Value())
	}
}

func TestCtrlRAgainGoesToTheNextMatchAndNothingMatchingSaysSo(t *testing.T) {
	m := histRig(t)
	_, cmd := m.Update(ctrlR())
	run(m, cmd)
	m.Update(ctrlR())
	if pv := strings.Join(m.dialogs.Top().Preview, "\n"); pv != "fix the fee rounding" {
		t.Fatalf("the second ctrl+r is on %q", pv)
	}
	typeText(m, "zzz")
	if got := histLabels(m); got != "[nothing matches]" {
		t.Fatalf("%s", got)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // nothing to choose: nothing happens
	if m.picker != "prompthist" {
		t.Fatal("enter on an empty list closed the window")
	}
}

func TestCtrlRStillReopensAfterAnOutsideChange(t *testing.T) {
	for _, a := range keys.ForPlace(keys.Editor, keys.State{Outside: true}) {
		if a.Key == "ctrl+r" && strings.Contains(a.Desc, "search") {
			t.Fatal("the overlay offers the search while ctrl+r re-opens the session")
		}
	}
	found := false
	for _, a := range keys.ForPlace(keys.Editor, keys.State{}) {
		found = found || (a.Key == "ctrl+r" && strings.Contains(a.Desc, "search"))
	}
	if !found {
		t.Fatal("the prompt's keys do not list ctrl+r")
	}
}
