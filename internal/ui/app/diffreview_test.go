package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func typeIn(m *Model, s string) {
	typeText(m, s)
}

// ---- search ----

func TestSearchFindsStepsAndWraps(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40) // unified: one stop per line
	pressRun(m, "/")
	if got := m.mode(); got.Name != "SEARCH" || m.dv.input == nil {
		t.Fatalf("/ did not open the input: mode %+v", got)
	}
	if !strings.Contains(screen(m), "/") || !strings.Contains(screen(m), "enter search") {
		t.Errorf("the input row is not drawn:\n%s", screen(m))
	}
	typeIn(m, "AT THE BOTTOM") // lower and upper case: smart case makes a capital exact, so this finds nothing
	pressRun(m, "enter")
	if len(m.dv.res.Matches) != 0 || !strings.Contains(m.dv.note, "no match") {
		t.Fatalf("a capital must match exactly: matches %v note %q", m.dv.res.Matches, m.dv.note)
	}
	pressRun(m, "/")
	typeIn(m, "at the bottom")
	pressRun(m, "enter")
	ms := m.dv.res.Matches
	if len(ms) != 11 {
		t.Fatalf("matches %v, want the 11 changed lines at the bottom", ms)
	}
	if m.dv.cursor != ms[0] {
		t.Fatalf("the cursor is on %d, want the first match %d", m.dv.cursor, ms[0])
	}
	if m.mode().Name != "DIFF" {
		t.Errorf("after Enter the mode is %s", m.mode().Name)
	}
	pressRun(m, "n")
	if m.dv.cursor != ms[1] {
		t.Fatalf("n: cursor %d, want %d", m.dv.cursor, ms[1])
	}
	pressRun(m, "N")
	pressRun(m, "N") // before the first match: wraps to the last
	if m.dv.cursor != ms[len(ms)-1] || !strings.Contains(screen(m), "wrapped") {
		t.Fatalf("N past the first: cursor %d note %q", m.dv.cursor, m.dv.note)
	}
	pressRun(m, "n") // after the last: wraps to the first
	if m.dv.cursor != ms[0] || !strings.Contains(m.dv.note, "wrapped to the top") {
		t.Fatalf("n past the last: cursor %d note %q", m.dv.cursor, m.dv.note)
	}
}

func TestSearchMarksEveryMatch(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "/")
	typeIn(m, "at the top")
	pressRun(m, "enter")
	raw := m.Render()
	marked := 0
	for _, r := range strings.Split(raw, "\n") {
		if strings.Contains(ansi.Strip(r), "changed at the top") && strings.Contains(r, "48;2;") {
			marked++
		}
	}
	if marked < 2 {
		t.Fatalf("%d rows with a marked match, want every visible match marked:\n%s", marked, screen(m))
	}
}

func TestEscClearsTheSearchBeforeItClosesTheViewer(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "/")
	typeIn(m, "line")
	pressRun(m, "enter")
	if m.dv.search != "line" {
		t.Fatalf("search %q", m.dv.search)
	}
	pressRun(m, "esc")
	if m.dv == nil || m.dv.search != "" {
		t.Fatalf("the first Esc must clear the search and keep the viewer: dv %v", m.dv != nil)
	}
	pressRun(m, "esc")
	if m.dv != nil {
		t.Fatal("the second Esc must close the viewer")
	}
}

func TestEscInTheSearchInputCancelsIt(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "/")
	typeIn(m, "abc")
	pressRun(m, "esc")
	if m.dv == nil || m.dv.input != nil || m.dv.search != "" {
		t.Fatalf("Esc in the input: viewer %v input %v search %q", m.dv != nil, m.dv != nil && m.dv.input != nil, m.dv.search)
	}
}

func TestTheSearchTermStaysWhenAnotherFileIsSelected(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "/")
	typeIn(m, "at the top")
	pressRun(m, "enter")
	pressRun(m, "J") // b.go has no such text
	m.Render()
	if m.dv.search != "at the top" {
		t.Fatalf("the term was lost: %q", m.dv.search)
	}
	pressRun(m, "n")
	if !strings.Contains(m.dv.note, "no match") {
		t.Errorf("n in a file without a match said %q", m.dv.note)
	}
	pressRun(m, "K")
	m.Render()
	if len(m.dv.res.Matches) == 0 {
		t.Error("back in a.go the matches are marked again")
	}
}

// ---- reviewed files ----

func TestMarkingFilesReviewed(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	title := func() string { return strings.Split(screen(m), "\n")[0] }
	if strings.Contains(title(), "reviewed") {
		t.Fatalf("nothing is reviewed yet:\n%s", screen(m))
	}
	pressRun(m, "m")
	out := screen(m)
	if !strings.Contains(title(), "1/2 reviewed") {
		t.Errorf("the title does not count:\n%s", out)
	}
	if !strings.Contains(out, "✓") {
		t.Errorf("the list does not show the mark:\n%s", out)
	}
	if f, _ := m.dv.cur(); f.path != "b.go" {
		t.Errorf("m must select the next file not reviewed, on %s", f.path)
	}
	pressRun(m, "m") // the last one: nothing is left to select
	if !strings.Contains(m.dv.note, "every file is reviewed") || !strings.Contains(title(), "2/2 reviewed") {
		t.Errorf("note %q\n%s", m.dv.note, screen(m))
	}
	pressRun(m, "m") // unmark b.go
	if !strings.Contains(title(), "1/2 reviewed") {
		t.Errorf("m on a reviewed file must unmark it:\n%s", screen(m))
	}
}

func TestOnlyFilesNotYetReviewed(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "m") // a.go reviewed, b.go selected
	pressRun(m, "M")
	if !m.dv.onlyOpen {
		t.Fatal("M did not turn the filter on")
	}
	out := screen(m)
	if !strings.Contains(out, "only not reviewed") {
		t.Errorf("the title does not say it shows only the rest:\n%s", out)
	}
	if rows := strings.Split(out, "\n"); strings.Contains(rows[1], "a.go") {
		t.Errorf("a reviewed file is still in the list:\n%s", out)
	}
	if got := m.dv.shown(m.dv.scope); len(got) != 1 {
		t.Errorf("shown %v, want only b.go", got)
	}
	pressRun(m, "M")
	if m.dv.onlyOpen || len(m.dv.shown(m.dv.scope)) != 2 {
		t.Error("M again shows every file")
	}
}

func TestAMarkEndsWhenTheDiffChanges(t *testing.T) {
	dir := gitRepo(t)
	m := viewerModel(t, dir, 100, 30)
	pressRun(m, "l")
	pressRun(m, "l") // Uncommitted: b.go
	pressRun(m, "m")
	if got := m.dv.reviewedCount(dvUncommitted); got != 1 {
		t.Fatalf("reviewed %d, want 1", got)
	}
	// the agent edits b.go again: the same number of lines changes, but not the same lines
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package b\n\nfunc B() { println(2) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(m, m.dvReload())
	m.Render()
	if got := m.dv.reviewedCount(dvUncommitted); got != 0 {
		t.Fatalf("after b.go changed, %d files still count as reviewed", got)
	}
}

func TestMarksAreNotSavedAnywhere(t *testing.T) {
	dir := gitRepo(t)
	m := viewerModel(t, dir, 100, 30)
	pressRun(m, "m")
	pressRun(m, "esc")
	run(m, m.openDiff())
	m.Render()
	if got := m.dv.reviewedCount(dvAll); got != 0 {
		t.Errorf("a new viewer remembers %d marks", got)
	}
}

// ---- notes ----

func writeNote(m *Model, text string) {
	pressRun(m, "a")
	typeIn(m, text)
	pressRun(m, "enter")
}

func TestANoteIsDrawnUnderItsLineAndCounted(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "a")
	if got := m.mode(); got.Name != "NOTE" {
		t.Fatalf("mode %+v, want NOTE", got)
	}
	typeIn(m, "try the text first?")
	if out := screen(m); !strings.Contains(out, "▎ try the text first?▏") {
		t.Fatalf("the note is not drawn as it is typed:\n%s", out)
	}
	pressRun(m, "enter")
	out := screen(m)
	if !strings.Contains(out, "▎ try the text first?") || strings.Contains(out, "▏") {
		t.Fatalf("the kept note is drawn wrongly:\n%s", out)
	}
	if !strings.Contains(out, "1 note") {
		t.Errorf("the title does not count the note:\n%s", out)
	}
	if !strings.Contains(out, "▎1") {
		t.Errorf("the file list does not show the file's notes:\n%s", out)
	}
	// the note sits under the line the cursor was on, which is the first line of a.go
	rows := strings.Split(out, "\n")
	for i, r := range rows {
		if strings.Contains(r, "line 01 of a.go") {
			if i+1 >= len(rows) || !strings.Contains(rows[i+1], "try the text first?") {
				t.Fatalf("the note is not under its line:\n%s", out)
			}
		}
	}
}

func TestEscCancelsANoteAndAnEmptyNoteDeletesIt(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "a")
	typeIn(m, "never kept")
	pressRun(m, "esc")
	if len(m.dv.notes) != 0 || m.dv == nil {
		t.Fatalf("Esc must cancel the note and keep the viewer: %d notes", len(m.dv.notes))
	}
	writeNote(m, "one")
	if len(m.dv.notes) != 1 {
		t.Fatalf("notes %d", len(m.dv.notes))
	}
	pressRun(m, "a") // on a line with a note: edits it
	if got := string(m.dv.input.text); got != "one" {
		t.Fatalf("a on a line with a note must edit it, input %q", got)
	}
	pressRun(m, "ctrl+u")
	pressRun(m, "enter") // empty: deletes it
	if len(m.dv.notes) != 0 {
		t.Fatalf("an empty note must delete the note: %d left", len(m.dv.notes))
	}
}

func TestDDeletesTheNoteUnderTheCursor(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	writeNote(m, "one")
	pressRun(m, "d")
	if len(m.dv.notes) != 0 {
		t.Fatalf("d left %d notes", len(m.dv.notes))
	}
	pressRun(m, "d")
	if !strings.Contains(m.dv.note, "no note") {
		t.Errorf("d on a line without a note said %q", m.dv.note)
	}
}

func TestClosingPutsTheNotesInThePromptAndSendsNothing(t *testing.T) {
	be := &fakeBackend{}
	dir := gitRepo(t)
	m := newModel(be)
	m.Resize(100, 40)
	m.cwd = dir
	conversation(m, 2)
	run(m, m.openDiff())
	m.Render()
	writeNote(m, "try the text first?") // the first line: unchanged context, line 1
	pressRun(m, "j")                    // a removed line: line 2 of the old file
	writeNote(m, "why was this dropped?")
	pressRun(m, "A")
	typeIn(m, "say so in the docs")
	pressRun(m, "enter")
	pressRun(m, "esc")
	if m.dv != nil {
		t.Fatal("Esc must close the viewer")
	}
	want := "Notes on the changes (All):\n" +
		"- @a.go:1 — try the text first?\n" +
		"- @a.go (removed line 2: `line 02 of a.go`) — why was this dropped?\n" +
		"- @a.go — say so in the docs"
	if got := m.ed.Value(); got != want {
		t.Fatalf("the draft is\n%q\nwant\n%q", got, want)
	}
	if m.mode().Name != "INSERT" {
		t.Errorf("the keyboard is in %s, want the prompt", m.mode().Name)
	}
	if got := sentToPi(be); len(got) != 0 {
		t.Errorf("closing the viewer sent %v to Pi", got)
	}
}

func TestTheDraftComesAfterABlankLineWhenThePromptHasText(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	m.ed.SetValue("please look at these")
	writeNote(m, "one")
	pressRun(m, "q")
	if got := m.ed.Value(); !strings.HasPrefix(got, "please look at these\n\nNotes on the changes (All):") {
		t.Fatalf("the draft is %q", got)
	}
}

func TestClosingWithoutNotesLeavesThePromptAlone(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	m.ed.SetValue("a draft")
	pressRun(m, "esc")
	if m.ed.Value() != "a draft" {
		t.Fatalf("the prompt is %q", m.ed.Value())
	}
}

func TestCtrlCClosesWithTheNotesToo(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	writeNote(m, "one")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	run(m, cmd)
	if m.dv != nil || !strings.Contains(m.ed.Value(), "- @a.go:1 — one") {
		t.Fatalf("viewer %v prompt %q", m.dv != nil, m.ed.Value())
	}
}

func TestQDropsTheNotesAfterAnAnswer(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	m.ed.SetValue("keep")
	writeNote(m, "one")
	writeNote(m, "again") // the same line: edits the note
	pressRun(m, "j")
	writeNote(m, "two")
	pressRun(m, "Q")
	if m.dv == nil || !strings.Contains(screen(m), "drop 2 notes and close? y/n") {
		t.Fatalf("Q must ask first:\n%s", screen(m))
	}
	pressRun(m, "n")
	if m.dv == nil || len(m.dv.notes) != 2 {
		t.Fatalf("any other key cancels: viewer %v", m.dv != nil)
	}
	pressRun(m, "Q")
	pressRun(m, "y")
	if m.dv != nil || m.ed.Value() != "keep" {
		t.Fatalf("y drops the notes and closes with the prompt unchanged: viewer %v prompt %q", m.dv != nil, m.ed.Value())
	}
	m2 := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m2, "Q")
	if m2.dv != nil {
		t.Error("Q without notes closes at once")
	}
}

func TestNotesBelongToTheScopeTheyWereWrittenIn(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "l")
	pressRun(m, "l") // Uncommitted: b.go
	writeNote(m, "keep the old name")
	if out := screen(m); !strings.Contains(out, "▎ keep the old name") {
		t.Fatalf("not under its line in its own scope:\n%s", out)
	}
	pressRun(m, "h")
	pressRun(m, "h") // All: a.go first
	pressRun(m, "J") // b.go
	m.Render()
	out := screen(m)
	if !strings.Contains(out, "keep the old name (written in Uncommitted, line") {
		t.Fatalf("in another scope the note goes at the top of the file, marked:\n%s", out)
	}
	pressRun(m, "l")
	pressRun(m, "l")
	out = screen(m)
	if !strings.Contains(out, "▎ keep the old name") || strings.Contains(out, "written in") {
		t.Fatalf("back in its own scope it is under its line again:\n%s", out)
	}
}

func TestTheDraftGroupsNotesByScope(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	writeNote(m, "in all")
	pressRun(m, "l")
	pressRun(m, "l")
	writeNote(m, "in uncommitted")
	pressRun(m, "esc")
	got := m.ed.Value()
	i, j := strings.Index(got, "Notes on the changes (All):"), strings.Index(got, "Notes on the changes (Uncommitted):")
	if i < 0 || j < 0 || i > j || !strings.Contains(got, "in all") || !strings.Contains(got, "in uncommitted") {
		t.Fatalf("the draft does not group by scope:\n%s", got)
	}
}

func TestANoteOnAPairInSideBySideBelongsToTheAddedLine(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 160, 50)
	if !m.dv.split(m.dv.paneW) {
		t.Fatal("fixture: the pane should be side by side")
	}
	pressRun(m, "j") // the first pair: removed line 2 beside added line 2
	writeNote(m, "reword this")
	pressRun(m, "esc")
	if got := m.ed.Value(); !strings.Contains(got, "- @a.go:2 — reword this") {
		t.Fatalf("a note on a pair names the added line: %q", got)
	}
}

func TestPastedTextGoesToTheNote(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 40)
	pressRun(m, "a")
	m.Update(tea.PasteMsg{Content: "one\ntwo  three"})
	pressRun(m, "enter")
	if len(m.dv.notes) != 1 || m.dv.notes[0].body != "one two three" {
		t.Fatalf("notes %+v", m.dv.notes)
	}
}

func TestTheNotesGoToThePromptNotTheSecretField(t *testing.T) {
	r := newSecretRig(t, "RAILWAY_TOKEN", "deploy")
	dir := gitRepo(t)
	r.m.cwd = dir
	run(r.m, r.m.openDiff())
	r.m.Render()
	r.ask() // the agent asks for a secret while the viewer is open: the field must wait
	if r.m.sec.sf != nil {
		t.Fatal("the secret field opened over the viewer")
	}
	writeNote(r.m, "one")
	pressRun(r.m, "esc")
	if !strings.Contains(r.m.ed.Value(), "- @a.go:1 — one") {
		t.Fatalf("the prompt holds %q", r.m.ed.Value())
	}
	if r.m.sec.sf != nil {
		t.Fatal("the secret field opened with the notes in the prompt: they could have been taken for the secret")
	}
	if _, answered := r.answered(); answered {
		t.Fatal("the request was answered without a secret")
	}
	time.Sleep(time.Millisecond)
}

func TestReviewingNeverChangesTheRepository(t *testing.T) {
	dir := gitRepo(t)
	status := func() string {
		c := exec.Command("git", "status", "--porcelain=v2", "--branch")
		c.Dir = dir
		out, _ := c.Output()
		return string(out)
	}
	before := status()
	m := viewerModel(t, dir, 160, 40)
	for _, k := range []string{"m", "M", "M", "m", "/", "a", "d"} {
		pressRun(m, k)
		if m.dv != nil && m.dv.input != nil {
			pressRun(m, "esc")
		}
	}
	writeNote(m, "one")
	pressRun(m, "esc")
	if status() != before {
		t.Errorf("git status changed:\nbefore %s\nafter  %s", before, status())
	}
}

func TestReviewingGolden(t *testing.T) {
	dir := gitRepo(t)
	for _, sz := range [][2]int{{160, 50}, {100, 30}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := viewerModel(t, dir, sz[0], sz[1])
			pressRun(m, "/")
			typeIn(m, "at the top")
			pressRun(m, "enter")
			writeNote(m, "does this keep the old name? it reads long enough to wrap over two rows of the pane")
			pressRun(m, "J") // b.go
			pressRun(m, "m") // reviewed (the last file: no next one)
			pressRun(m, "K")
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}

func TestAFileCanBeMarkedWhileItsDiffLoads(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "J")
	f, _ := m.dv.cur()
	if f.path != "b.go" {
		t.Fatalf("on %s", f.path)
	}
	key := dvKey(m.dv.scope, f.path)
	delete(m.dv.patches, key) // as if its diff were still on its way
	pressRun(m, "m")
	if strings.Contains(m.dv.note, "loading") {
		t.Fatalf("m refused while the diff loads: %q", m.dv.note)
	}
	if !m.dv.isReviewed(m.dv.scope, f) || m.dv.reviewed[key].hash != 0 {
		t.Fatalf("the file is not marked, or it already has a fingerprint: %+v", m.dv.reviewed[key])
	}
	// when the diff arrives the mark takes its fingerprint
	pressRun(m, "J") // back to b.go: its diff is asked for and arrives
	if mk := m.dv.reviewed[key]; mk.hash == 0 {
		t.Fatalf("the mark never took its fingerprint: %+v", mk)
	}
	if !m.dv.isReviewed(m.dv.scope, f) {
		t.Fatal("the mark was lost when the diff arrived")
	}
}
