package app

import (
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// The dialogs spec: every list dialog moves the same way, and a search is started with "/".

func openModelPicker(t *testing.T) (*Model, *fakeBackend) {
	t.Helper()
	be := modelBackend(false)
	m := newModel(be)
	m.model = "fake/fake-1"
	run(m, m.loadModels())
	if m.picker != "model" {
		t.Fatalf("picker %q", m.picker)
	}
	return m, be
}

func TestEveryListDialogMovesWithJAndTypesNothing(t *testing.T) {
	m := mgrFixture(t) // the session browser
	top := m.dialogs.Top()
	before := top.Cursor
	pressRun(m, "j")
	if top.Cursor != before+1 || top.Filter != "" || top.Searching {
		t.Errorf("sessions: cursor %d→%d filter %q searching %v", before, top.Cursor, top.Filter, top.Searching)
	}

	mp, _ := openModelPicker(t)
	mt := mp.dialogs.Top()
	mb := mt.Cursor
	pressRun(mp, "j")
	if mt.Cursor != mb+1 || mt.Filter != "" || mt.Searching {
		t.Errorf("models: cursor %d→%d filter %q", mb, mt.Cursor, mt.Filter)
	}

	pal := newModel(&fakeBackend{})
	pal.openPalette()
	pt := pal.dialogs.Top()
	pressRun(pal, "j")
	if pt.Cursor != 1 || pt.Filter != "" {
		t.Errorf("palette: cursor %d filter %q", pt.Cursor, pt.Filter)
	}

	r := newSetRig(t, true, "", "")
	r.m.openSettings(setSession)
	st := r.m.dialogs.Top()
	sb := st.Cursor
	pressRun(r.m, "j")
	if st.Cursor == sb || st.Filter != "" || st.Searching {
		t.Errorf("settings: cursor %d→%d filter %q searching %v", sb, st.Cursor, st.Filter, st.Searching)
	}
}

func TestSearchThenMoveKeepsTheFilterAndAnIdleSearch(t *testing.T) {
	m, _ := openModelPicker(t)
	top := m.dialogs.Top()
	searchText(m, "claude")
	if !top.Searching || top.Filter != "claude" {
		t.Fatalf("searching %v filter %q", top.Searching, top.Filter)
	}
	pressRun(m, "esc")
	if top.Searching || top.Filter != "claude" || m.dialogs.Top() != top {
		t.Fatalf("esc: searching %v filter %q open %v", top.Searching, top.Filter, m.dialogs.Top() == top)
	}
	pressRun(m, "j")
	if top.Cursor != 1 {
		t.Fatalf("j after the search moved to %d", top.Cursor)
	}
	if top.Filter != "claude" {
		t.Fatalf("filter %q", top.Filter)
	}
}

func TestEscClearsAKeptFilterThenClosesTheDialog(t *testing.T) {
	m, _ := openModelPicker(t)
	top := m.dialogs.Top()
	searchText(m, "claude")
	pressRun(m, "esc") // leaves the search
	pressRun(m, "esc") // clears the filter
	if m.dialogs.Top() != top || top.Filter != "" {
		t.Fatalf("second esc: open %v filter %q", m.dialogs.Top() == top, top.Filter)
	}
	if got := screen(m); !strings.Contains(got, "Fake One") {
		t.Fatalf("the list should be unfiltered again:\n%s", got)
	}
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 {
		t.Fatal("the third esc should close the dialog")
	}
}

func TestSearchAndChooseInTheModelPicker(t *testing.T) {
	m, be := openModelPicker(t)
	searchText(m, "sonnet")
	pressRun(m, "enter")
	be.mu.Lock()
	defer be.mu.Unlock()
	var model any
	for _, c := range be.calls {
		if c["type"] == "set_model" {
			model = c["modelId"]
		}
	}
	if model != "claude-sonnet-4" {
		t.Fatalf("set_model %v (calls %v)", model, be.calls)
	}
}

func TestLettersAreNotTypedWhileTheSearchIsIdle(t *testing.T) {
	m, _ := openModelPicker(t)
	top := m.dialogs.Top()
	n := len(top.Selectable())
	pressRun(m, "x")
	pressRun(m, "q")
	if top.Filter != "" || len(top.Selectable()) != n {
		t.Fatalf("filter %q rows %d→%d", top.Filter, n, len(top.Selectable()))
	}
}

func TestPagingKeysInEveryListDialog(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	m.openPalette()
	top := m.dialogs.Top()
	m.Render() // the render tells the list how many rows it shows, which a half page needs
	pressRun(m, "G")
	last := top.Cursor
	if last != len(top.Selectable())-1 || last < 10 {
		t.Fatalf("G: %d of %d", last, len(top.Selectable()))
	}
	pressRun(m, "g")
	if top.Cursor != 0 {
		t.Fatalf("g: %d", top.Cursor)
	}
	pressRun(m, "ctrl+d")
	if top.Cursor < 3 {
		t.Fatalf("ctrl+d moved to %d", top.Cursor)
	}
	d := top.Cursor
	pressRun(m, "ctrl+u")
	if top.Cursor >= d {
		t.Fatalf("ctrl+u: %d then %d", d, top.Cursor)
	}
}

func TestTextFieldsStillTakeEveryLetter(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.OpenDialog(dialog.Frame{Title: "Name", Input: true, Placeholder: "name"})
	typeText(m, "jkhlgG")
	if got := m.dialogs.Top().Text; got != "jkhlgG" {
		t.Fatalf("a text field must take every letter, got %q", got)
	}
}

// ---- panel actions on letters (the dialogs spec: "Panel actions on letters") ----

func TestCtrlDPagesInTheSessionBrowserAndDeletesNothing(t *testing.T) {
	m, _ := largeBrowser(t, 40)
	top := m.dialogs.Top()
	m.Render() // the render tells the list how many rows it shows
	before := top.Cursor
	pressRun(m, "ctrl+d")
	if top.Cursor <= before+1 {
		t.Fatalf("ctrl+d moved %d→%d: it should page", before, top.Cursor)
	}
	if m.picker != "sessions" || m.dialogs.Len() != 1 {
		t.Fatalf("ctrl+d opened something: picker %q dialogs %d", m.picker, m.dialogs.Len())
	}
	pressRun(m, "ctrl+u")
	if top.Cursor != before {
		t.Fatalf("ctrl+u: %d, want %d", top.Cursor, before)
	}
}

func TestTypingDWhileSearchingTheSessionsAddsTextAndDeletesNothing(t *testing.T) {
	m, log, _ := delRig(t, "billing fix")
	searchText(m, "d")
	top := m.dialogs.Top()
	if m.picker != "sessions" || top.Filter != "d" || !top.Searching {
		t.Fatalf("picker %q filter %q searching %v", m.picker, top.Filter, top.Searching)
	}
	if len(log.moved) != 0 {
		t.Fatalf("moved %v", log.moved)
	}
}

func TestLettersTypedIntoTheRenameAndNewWorktreePromptsAreText(t *testing.T) {
	// a rename prompt opened from the session browser: n, s, d and r are letters in it
	m, _ := renameRig(t, "billing fix", &fakeBackend{renameOther: true})
	pressRun(m, "r")
	in := m.dialogs.Top()
	if !in.Input {
		t.Fatalf("r should open the rename prompt, got picker %q", m.picker)
	}
	in.Text = ""
	typeText(m, "nsdr")
	if in.Text != "nsdr" || m.dialogs.Top() != in {
		t.Fatalf("typed %q (top is the prompt: %v)", in.Text, m.dialogs.Top() == in)
	}

	// and the new-worktree prompt
	main, _ := wtRepo(t)
	w := wtModel(t, main)
	openWT(t, w)
	pressRun(w, "n")
	if w.followUp != "wtname" {
		t.Fatalf("n should open the name prompt, follow %q", w.followUp)
	}
	typeText(w, "dnx")
	if got := w.dialogs.Top().Text; got != "dnx" {
		t.Fatalf("typed %q", got)
	}
}

func TestSessionAndWorktreeLettersDoNothingWhileTheSearchIsActive(t *testing.T) {
	main, _ := wtRepo(t)
	w := wtModel(t, main)
	openWT(t, w)
	searchText(w, "nd")
	if w.followUp != "" || w.picker != "worktrees" || w.dialogs.Top().Filter != "nd" {
		t.Fatalf("follow %q picker %q filter %q", w.followUp, w.picker, w.dialogs.Top().Filter)
	}
}

// ---- "/" opens the commands dialog idle, a second "/" searches (command-palette spec) ----

func TestSlashOpensTheCommandsDialogWithTheSearchIdle(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	top := m.dialogs.Top()
	if top == nil || !m.palette || top.Searching || top.Filter != "" {
		t.Fatalf("palette %v searching %v filter %q", m.palette, top != nil && top.Searching, top.Filter)
	}
	pressRun(m, "j")
	if top.Cursor != 1 || top.Filter != "" {
		t.Fatalf("j moves at once: cursor %d filter %q", top.Cursor, top.Filter)
	}
	if m.ed.Value() != "" {
		t.Fatalf("the prompt must stay empty: %q", m.ed.Value())
	}
}

func TestTwoSlashesSearchAndEnterRunsTheHighlightedAction(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/") // opens the dialog
	pressRun(m, "/") // starts the search
	if top := m.dialogs.Top(); !top.Searching {
		t.Fatal("the second / should start the search")
	}
	typeText(m, "comp")
	if got := m.dialogs.Top().Filter; got != "comp" {
		t.Fatalf("filter %q", got)
	}
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "optional instructions") {
		t.Fatalf("Enter should run Compact session, which asks for instructions:\n%s", screen(m))
	}
	if m.ed.Value() != "" {
		t.Fatalf("the prompt must stay empty: %q", m.ed.Value())
	}
}

func TestSpaceWhileTheSearchIsIdleTypesNothingAndKeepsTheDialog(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	searchText(m, "compact") // a complete name in the filter ...
	pressRun(m, "esc")       // ... then the search is idle with it kept
	top := m.dialogs.Top()
	if top == nil || top.Searching || top.Filter != "compact" {
		t.Fatalf("setup: searching %v filter %q", top != nil && top.Searching, top.Filter)
	}
	pressRun(m, "space")
	if m.dialogs.Top() == nil || m.ed.Value() != "" || m.dialogs.Top().Filter != "compact" {
		t.Fatalf("space while idle: dialog open %v prompt %q filter %q", m.dialogs.Top() != nil, m.ed.Value(), m.dialogs.Top().Filter)
	}
}

func TestEscFromTheCommandsDialogLeavesThePromptEmpty(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	pressRun(m, "esc")
	if m.dialogs.Top() != nil || m.ed.Value() != "" {
		t.Fatalf("dialog open %v prompt %q", m.dialogs.Top() != nil, m.ed.Value())
	}
}
