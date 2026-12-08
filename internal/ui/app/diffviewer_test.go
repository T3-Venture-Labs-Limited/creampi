package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// gitRepo makes a repository on main with a.go and b.go, then a feature branch with two commits
// that change a.go (at its top and its bottom, so the diff has two hunks) and an unstaged change
// to b.go: the feature-branch scenario of the spec.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir := t.TempDir()
	g := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("line %02d of a.go", i))
	}
	body := func(edits map[int]string) string {
		out := append([]string(nil), lines...)
		for n, s := range edits {
			out[n-1] = s
		}
		return strings.Join(out, "\n") + "\n"
	}
	// a run of changed lines at the top and one at the bottom: two hunks, each taller than a
	// small pane, with unchanged lines between that git leaves out
	top, bottom := map[int]string{}, map[int]string{}
	for i := 2; i <= 12; i++ {
		top[i] = fmt.Sprintf("line %02d changed at the top", i)
	}
	for i := 49; i <= 59; i++ {
		bottom[i] = fmt.Sprintf("line %02d changed at the bottom", i)
	}
	both := map[int]string{}
	for k, v := range top {
		both[k] = v
	}
	for k, v := range bottom {
		both[k] = v
	}
	g("init", "-q", "-b", "main")
	write("a.go", body(nil))
	write("b.go", "package b\n\nfunc B() {}\n")
	g("add", "-A")
	g("commit", "-qm", "base")
	g("checkout", "-qb", "feature")
	write("a.go", body(top))
	g("commit", "-qam", "top of a")
	write("a.go", body(both))
	g("commit", "-qam", "bottom of a")
	write("b.go", "package b\n\nfunc B() { println(1) }\n")
	return dir
}

func viewerModel(t *testing.T, dir string, w, h int) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	m.cwd = dir
	conversation(m, 2)
	run(m, m.openDiff())
	m.Render() // the viewer learns its size when it is drawn
	return m
}

func dvNames(m *Model, s dvScope) string {
	var out []string
	for _, f := range m.dv.lists[s].files {
		out = append(out, f.path)
	}
	return strings.Join(out, ",")
}

func TestTheViewerShowsEachScopesFiles(t *testing.T) {
	dir := gitRepo(t)
	m := viewerModel(t, dir, 160, 40)
	if m.mode().Name != "DIFF" {
		t.Fatalf("mode = %s", m.mode().Name)
	}
	if got := dvNames(m, dvAll); got != "a.go,b.go" {
		t.Errorf("All = %s", got)
	}
	pressRun(m, "l")
	if got := dvNames(m, dvCommitted); got != "a.go" {
		t.Errorf("Committed = %s", got)
	}
	pressRun(m, "l")
	if got := dvNames(m, dvUncommitted); got != "b.go" {
		t.Errorf("Uncommitted = %s", got)
	}
	if m.dv.scope != dvUncommitted || !strings.Contains(screen(m), "func B() { println(1) }") {
		t.Errorf("the Uncommitted tab does not show b.go's change:\n%s", screen(m))
	}
}

func TestEscClosesTheViewerAndLeavesThePromptAlone(t *testing.T) {
	dir := gitRepo(t)
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.cwd = dir
	conversation(m, 2)
	m.ed.SetValue("a draft")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	run(m, cmd)
	m.palette = true
	run(m, m.runAction("diff", "", "Diff viewer"))
	if m.dv == nil {
		t.Fatal("the palette action must open the viewer")
	}
	pressRun(m, "esc")
	if m.dv != nil || m.ed.Value() != "a draft" || m.focus != 0 && m.mode().Name != "INSERT" {
		t.Errorf("viewer %v, prompt %q, mode %s", m.dv != nil, m.ed.Value(), m.mode().Name)
	}
	run(m, m.openDiff())
	pressRun(m, "q")
	if m.dv != nil {
		t.Error("q must close it too")
	}
}

func TestSlashDiffOpensTheViewerAndSendsNothingToPi(t *testing.T) {
	dir := gitRepo(t)
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(100, 30)
	m.cwd = dir
	submitLine(m, "/diff")
	if m.dv == nil {
		t.Fatal("/diff must open the viewer")
	}
	if got := sentToPi(be); len(got) != 0 {
		t.Errorf("/diff reached Pi: %v", got)
	}
	if m.ed.Value() != "" {
		t.Errorf("the prompt still holds %q", m.ed.Value())
	}
}

func TestSlashDiffBeatsAPiCommandOfTheSameName(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(100, 30)
	m.cwd = t.TempDir()
	m.commands = append(m.commands, pi.Command{Name: "diff", Source: "extension"})
	submitLine(m, "/diff")
	if m.dv == nil || len(sentToPi(be)) != 0 {
		t.Errorf("viewer open %v, sent %v", m.dv != nil, sentToPi(be))
	}
}

func TestWideTerminalIsSideBySideAndVTogglesToUnified(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 160, 40)
	if !m.dv.split(m.dv.paneW) {
		t.Fatalf("pane of %d columns should be split", m.dv.paneW)
	}
	if !strings.Contains(screen(m), " │ ") {
		t.Error("no split rail")
	}
	pressRun(m, "v")
	if m.dv.split(m.dv.paneW) || strings.Contains(m.dv.note, "needs") {
		t.Errorf("v must switch to unified (note %q)", m.dv.note)
	}
	pressRun(m, "v")
	if !m.dv.split(m.dv.paneW) {
		t.Error("v again must return to side by side")
	}
}

func TestNarrowTerminalIsUnifiedAndVExplainsWhy(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	if m.dv.split(m.dv.paneW) || !m.dv.listShown(100) {
		t.Fatalf("100 columns with the list: pane %d must be unified", m.dv.paneW)
	}
	pressRun(m, "v")
	if !strings.Contains(m.dv.note, "side by side needs") || !strings.Contains(screen(m), "side by side needs") {
		t.Errorf("v said %q", m.dv.note)
	}
	// hiding the list gives the pane the whole width, and then v works
	pressRun(m, "t")
	pressRun(m, "v")
	if m.dv.note != "" {
		t.Errorf("the pane is %d wide now, v should not complain: %q", m.dv.paneW, m.dv.note)
	}
}

func TestSmallTerminalHidesTheListAndFitsExactly(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 60, 15)
	if m.dv.listShown(60) {
		t.Error("the list is hidden by default below 100 columns")
	}
	pressRun(m, "t")
	if !m.dv.listShown(60) {
		t.Error("t shows it")
	}
	assertFits(t, m, 60, 15)
}

func assertFits(t *testing.T, m *Model, w, h int) {
	t.Helper()
	rows := strings.Split(screen(m), "\n")
	if len(rows) != h {
		t.Fatalf("%d rows, want %d", len(rows), h)
	}
	for i, r := range rows {
		if ansi.StringWidth(r) > w {
			t.Fatalf("row %d is %d wide (max %d): %q", i, ansi.StringWidth(r), w, r)
		}
	}
}

func TestNextHunkCrossesIntoTheNextFile(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 15) // short: the two hunks of a.go cannot both show
	if f, _ := m.dv.cur(); f.path != "a.go" {
		t.Fatalf("starts on %s", f.path)
	}
	pressRun(m, "]") // the second hunk of a.go
	if f, _ := m.dv.cur(); f.path != "a.go" || m.dv.scroll == 0 {
		t.Fatalf("]: on %s at %d, want the second hunk of a.go", f.path, m.dv.scroll)
	}
	pressRun(m, "]") // past the last hunk: b.go, its first hunk at the top, the cursor on its first line
	m.Render()
	if f, _ := m.dv.cur(); f.path != "b.go" || m.dv.scroll != 0 || m.dv.cursor != m.dv.res.HunkStops[0] {
		t.Fatalf("]: on %s at %d cursor %d, want b.go at the top with the cursor on its first line", f.path, m.dv.scroll, m.dv.cursor)
	}
	out := screen(m)
	if !strings.Contains(out, "b.go") || !strings.Contains(out, "println(1)") {
		t.Errorf("b.go's hunk is not showing:\n%s", out)
	}
	pressRun(m, "[") // back to the end of a.go
	if f, _ := m.dv.cur(); f.path != "a.go" || m.dv.scroll == 0 {
		t.Errorf("[: on %s at %d, want the last hunk of a.go", f.path, m.dv.scroll)
	}
}

func TestFilesMoveWithJAndKAndNPDoNotChangeTheFile(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "n")
	pressRun(m, "p")
	if f, _ := m.dv.cur(); f.path != "a.go" {
		t.Fatalf("n and p changed the file to %s", f.path)
	}
	pressRun(m, "J")
	if f, _ := m.dv.cur(); f.path != "b.go" {
		t.Errorf("J: %s", f.path)
	}
	pressRun(m, "J")
	if f, _ := m.dv.cur(); f.path != "b.go" {
		t.Errorf("J at the last file stays: %s", f.path)
	}
	pressRun(m, "K")
	if f, _ := m.dv.cur(); f.path != "a.go" {
		t.Errorf("K: %s", f.path)
	}
}

func TestTheCursorMovesAndTheViewFollowsIt(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 15) // a.go is longer than the pane
	pressRun(m, "j")
	pressRun(m, "j")
	if m.dv.cursor != 2 || m.dv.scroll != 0 {
		t.Errorf("j j: cursor %d scroll %d, want 2 and the view still at the top", m.dv.cursor, m.dv.scroll)
	}
	for i := 0; i < 30; i++ {
		pressRun(m, "j")
	}
	if m.dv.scroll == 0 {
		t.Error("the cursor left the pane and the view did not follow")
	}
	cs := m.dv.res.Stops[m.dv.cursor]
	if cs.Row < m.dv.scroll || cs.Row >= m.dv.scroll+m.dv.room() {
		t.Errorf("the cursor's row %d is outside the view %d..%d", cs.Row, m.dv.scroll, m.dv.scroll+m.dv.room())
	}
	if before := m.dv.scroll; before > 0 {
		pressRun(m, "k")
		if m.dv.scroll != before {
			t.Errorf("k within the margin scrolled: %d → %d", before, m.dv.scroll)
		}
	}
	pressRun(m, "G")
	m.Render()
	bottom, last := m.dv.scroll, len(m.dv.res.Stops)-1
	if m.dv.cursor != last || bottom == 0 {
		t.Errorf("G: cursor %d of %d, scroll %d", m.dv.cursor, last, bottom)
	}
	pressRun(m, "j")
	m.Render()
	if m.dv.scroll != bottom || m.dv.cursor != last {
		t.Errorf("G then j: scroll %d → %d, cursor %d, the bottom must hold", bottom, m.dv.scroll, m.dv.cursor)
	}
	pressRun(m, "g")
	if m.dv.scroll != 0 || m.dv.cursor != 0 {
		t.Errorf("g: cursor %d scroll %d", m.dv.cursor, m.dv.scroll)
	}
	pressRun(m, "ctrl+d")
	if m.dv.scroll == 0 || m.dv.cursor == 0 {
		t.Errorf("ctrl+d moves half a page: cursor %d scroll %d", m.dv.cursor, m.dv.scroll)
	}
	pressRun(m, "ctrl+u")
	if m.dv.scroll != 0 {
		t.Errorf("ctrl+u scrolled back to %d", m.dv.scroll)
	}
	pressRun(m, "pgdown")
	if m.dv.scroll == 0 || m.dv.cursor == 0 {
		t.Errorf("pgdown pages: cursor %d scroll %d", m.dv.cursor, m.dv.scroll)
	}
}

func TestACursorLineIsDrawnOnABackground(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "j")
	raw := m.Render()
	if !strings.Contains(raw, "\x1b[48;2;") {
		t.Fatal("no cell has a background, so the cursor is invisible")
	}
}

func TestClickingALineMovesTheCursorAndDoesNotScroll(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	m.Render()
	before := m.dv.scroll
	clickAt(m, m.dv.paneX+5, 2+11) // the twelfth line of the diff pane
	if m.dv.cursor != 11 || m.dv.scroll != before {
		t.Errorf("cursor %d scroll %d → %d, want the cursor on line 12 and no scrolling", m.dv.cursor, before, m.dv.scroll)
	}
}

func TestTheWheelScrollsAndPullsTheCursorOnlyWhenItWouldLeave(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 15)
	m.Render()
	for i := 0; i < 5; i++ {
		pressRun(m, "j")
	}
	cur := m.dv.cursor
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: 60, Y: 8, Button: tea.MouseWheelDown})) // 3 lines: the cursor stays in view
	m.Render()
	if m.dv.cursor != cur {
		t.Errorf("a small wheel scroll moved the cursor %d → %d", cur, m.dv.cursor)
	}
	for i := 0; i < 6; i++ {
		m.Update(tea.MouseWheelMsg(tea.Mouse{X: 60, Y: 8, Button: tea.MouseWheelDown}))
	}
	m.Render()
	cs := m.dv.res.Stops[m.dv.cursor]
	if cs.Row < m.dv.scroll || cs.Row >= m.dv.scroll+m.dv.room() {
		t.Errorf("the cursor (row %d) was left outside the view %d..%d", cs.Row, m.dv.scroll, m.dv.scroll+m.dv.room())
	}
}

func TestSideBySideKeepsAPairAsOneStop(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 160, 40)
	if !m.dv.split(m.dv.paneW) {
		t.Fatal("fixture: the pane should be split")
	}
	split := len(m.dv.res.Stops)
	pressRun(m, "v")
	if len(m.dv.res.Stops) <= split {
		t.Errorf("unified has %d stops, side by side %d: a pair must be one stop in side by side", len(m.dv.res.Stops), split)
	}
}

func TestNotARepositoryOffersOnlyLastTurn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	m := viewerModel(t, t.TempDir(), 100, 30)
	if m.dv.scope != dvLast || !m.dv.notRepo {
		t.Fatalf("scope %d notRepo %v", m.dv.scope, m.dv.notRepo)
	}
	pressRun(m, "h") // Uncommitted
	pressRun(m, "h") // Committed
	if out := screen(m); !strings.Contains(out, "not a git repository") {
		t.Errorf("a git tab must say so:\n%s", out)
	}
	pressRun(m, "l")
	pressRun(m, "l")
	if m.dv.scope != dvLast || strings.Contains(screen(m), "not a git repository") {
		t.Error("Last turn works without git")
	}
}

func TestKeysWorkWhileGitIsStillListing(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.cwd = gitRepo(t)
	cmd := m.openDiff() // git is still running: its answer has not arrived
	if cmd == nil {
		t.Fatal("the load must run off the loop")
	}
	if out := screen(m); !strings.Contains(out, "loading…") {
		t.Errorf("no loading marker:\n%s", out)
	}
	pressRun(m, "j")
	pressRun(m, "v")
	pressRun(m, "t")
	if m.dv == nil {
		t.Fatal("keys closed the viewer")
	}
	assertFits(t, m, 100, 30)
	run(m, cmd) // now the answer arrives
	if !strings.Contains(screen(m), "a.go") {
		t.Error("the list did not appear")
	}
}

func TestAStaleAnswerForAnOldViewerIsDropped(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "esc")
	_, cmd := m.Update(dvFilesMsg{gen: 1, scope: dvAll})
	if cmd != nil || m.dv != nil {
		t.Error("an answer after the viewer closed must do nothing")
	}
	run(m, m.openDiff())
	_, _ = m.Update(dvFilesMsg{gen: 0, scope: dvAll, files: []gitdiff.File{{Path: "zzz"}}})
	if strings.Contains(dvNames(m, dvAll), "zzz") {
		t.Error("an answer of an older generation was taken")
	}
}

func TestTheViewerNeverChangesTheRepository(t *testing.T) {
	dir := gitRepo(t)
	status := func() string {
		c := exec.Command("git", "status", "--porcelain=v2", "--branch")
		c.Dir = dir
		out, _ := c.Output()
		return string(out)
	}
	before := status()
	m := viewerModel(t, dir, 160, 40)
	for _, k := range []string{"l", "l", "l", "h", "J", "K", "n", "p", "]", "[", "v", "t", "r", "G", "g", "W", "w"} {
		pressRun(m, k)
	}
	pressRun(m, "esc")
	if status() != before {
		t.Errorf("git status changed:\nbefore %s\nafter  %s", before, status())
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "index.lock")); err == nil {
		t.Error("a lock file was left")
	}
}

func TestClickingAFileAndATabAndTheWheel(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 160, 20) // short, so a.go's diff has something to scroll
	m.Render()
	clickAt(m, 3, 2) // the second row of the list: b.go
	if f, _ := m.dv.cur(); f.path != "b.go" {
		t.Errorf("click on the list selected %s", f.path)
	}
	m.Render()
	clickAt(m, m.dv.tabX[dvCommitted]+2, 0)
	if m.dv.scope != dvCommitted {
		t.Errorf("click on a tab: scope %d", m.dv.scope)
	}
	run(m, m.dvLoadScope(m.dv.scope)) // clickAt does not run the load the tab started
	m.Render()
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: 100, Y: 10, Button: tea.MouseWheelDown}))
	if m.dv.scroll == 0 {
		t.Error("the wheel over the diff must scroll it")
	}
	if m.dv == nil {
		t.Fatal("clicks closed the viewer")
	}
}

func TestClickingTheCountsOpensTheViewer(t *testing.T) {
	dir := gitRepo(t)
	for _, tc := range []struct {
		name string
		w, h int
		find func(m *Model) (x, y int)
	}{
		{"mode line", 100, 30, func(m *Model) (int, int) {
			l := m.Layout()
			row := strings.Split(screen(m), "\n")[l.ModeLine.Min.Y]
			return ansi.StringWidth(row[:strings.Index(row, "+120")]) + 1, l.ModeLine.Min.Y
		}},
		{"sidebar", 160, 50, func(m *Model) (int, int) {
			for y, row := range strings.Split(screen(m), "\n") {
				if i := strings.Index(row, "⎇ dev"); i >= 0 && strings.Contains(row, "+120") && y > 0 {
					return ansi.StringWidth(row[:strings.Index(row, "+120")]) + 1, y
				}
			}
			return -1, -1
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newModel(&fakeBackend{})
			m.Resize(tc.w, tc.h)
			m.cwd, m.branch = dir, "dev-152"
			conversation(m, 2)
			m.ds.cwd, m.ds.stat, m.ds.known = dir, gitdiff.Stat{Added: 120, Removed: 8}, true
			x, y := tc.find(m)
			if x < 0 {
				t.Fatalf("the counts are not on screen:\n%s", screen(m))
			}
			clickAt(m, x, y)
			if m.dv == nil || m.dv.scope != dvAll {
				t.Errorf("clicking the counts in the %s did not open the viewer on All", tc.name)
			}
		})
	}
}

func TestClickingNextToTheCountsDoesNothing(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.cwd, m.branch = t.TempDir(), "dev-152"
	conversation(m, 2)
	m.ds.cwd, m.ds.stat, m.ds.known = m.cwd, gitdiff.Stat{Added: 120, Removed: 8}, true
	y := m.Layout().ModeLine.Min.Y
	row := strings.Split(screen(m), "\n")[y]
	clickAt(m, ansi.StringWidth(row[:strings.Index(row, "dev-152")]), y)
	if m.dv != nil {
		t.Error("a click on the branch name opened the viewer")
	}
	// and the header, which no longer shows the counts, is not a way in
	clickAt(m, 10, 0)
	if m.dv != nil {
		t.Error("a click on the header opened the viewer")
	}
}

func TestViewerGoldens(t *testing.T) {
	dir := gitRepo(t)
	for _, sz := range [][2]int{{160, 50}, {100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := viewerModel(t, dir, sz[0], sz[1])
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
	t.Run("loading", func(t *testing.T) {
		m := newModel(&fakeBackend{})
		m.Resize(100, 30)
		m.cwd = dir
		m.openDiff()
		assertFits(t, m, 100, 30)
	})
}

// When the whole diff fits on screen there is nothing to scroll, and ]/[ must still step through
// the hunks one at a time instead of skipping to the next file.
func TestHunkKeysStepThroughHunksOfADiffThatFitsOnScreen(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 80) // taller than a.go's whole diff
	m.Render()
	if len(m.dv.res.HunkStops) < 2 || len(m.dv.res.Rows) > m.dv.bodyH-1 {
		t.Fatalf("fixture: %d hunks over %d rows in %d", len(m.dv.res.HunkStops), len(m.dv.res.Rows), m.dv.bodyH)
	}
	pressRun(m, "]")
	if f, _ := m.dv.cur(); f.path != "a.go" || m.dv.hunkAt() != 1 || m.dv.cursor != m.dv.res.HunkStops[1] {
		t.Fatalf("] on a diff that fits: on %s hunk %d cursor %d, want a.go hunk 1 with the cursor on its first line", f.path, m.dv.hunkAt(), m.dv.cursor)
	}
	if !strings.Contains(screen(m), "hunk 2/2") {
		t.Errorf("the title does not say which hunk:\n%s", screen(m))
	}
	pressRun(m, "[")
	if m.dv.hunkAt() != 0 || m.dv.cursor != 0 {
		t.Errorf("[ went to hunk %d, cursor %d", m.dv.hunkAt(), m.dv.cursor)
	}
	pressRun(m, "]")
	pressRun(m, "]") // past the last hunk
	if f, _ := m.dv.cur(); f.path != "b.go" {
		t.Errorf("] after the last hunk: on %s", f.path)
	}
}

// bgRows is the rows of the raw screen that hold text and have a background colour behind part of
// it, other than the cursor's own row.
func rowsWith(raw, text string) []string {
	var out []string
	for _, r := range strings.Split(raw, "\n") {
		if strings.Contains(ansi.Strip(r), text) {
			out = append(out, r)
		}
	}
	return out
}

func TestChangedWordsAreOnByDefaultAndWTurnsThemOff(t *testing.T) {
	m := viewerModel(t, gitRepo(t), 100, 30)
	pressRun(m, "l")
	pressRun(m, "l") // Uncommitted: b.go, where `func B() {}` became `func B() { println(1) }`
	raw := m.Render()
	rows := rowsWith(raw, "println(1)")
	if len(rows) == 0 {
		t.Fatalf("the change is not on screen:\n%s", screen(m))
	}
	if !strings.Contains(rows[0], "48;2;") {
		t.Fatalf("no background behind the changed words: %q", rows[0])
	}
	pressRun(m, "W")
	if m.dv.words || !strings.Contains(screen(m), "changed words off") {
		t.Fatalf("W: words %v note %q", m.dv.words, m.dv.note)
	}
	rows = rowsWith(m.Render(), "println(1)")
	if len(rows) == 0 || strings.Contains(rows[0], "48;2;") {
		t.Fatalf("W left a background behind the changed words: %q", rows)
	}
	pressRun(m, "W")
	if !m.dv.words {
		t.Fatal("W again must turn them back on")
	}
}

func TestWTogglesWrappingAndEveryScreenStillFits(t *testing.T) {
	dir := gitRepo(t)
	for _, sz := range [][2]int{{160, 50}, {100, 30}, {60, 15}, {40, 10}} {
		m := viewerModel(t, dir, sz[0], sz[1])
		if m.dv.wrap {
			t.Fatal("wrapping is off by default")
		}
		pressRun(m, "w")
		if !m.dv.wrap {
			t.Fatalf("%dx%d: w did not turn wrapping on", sz[0], sz[1])
		}
		assertFits(t, m, sz[0], sz[1])
		for _, k := range []string{"j", "j", "G", "]", "["} {
			pressRun(m, k)
			assertFits(t, m, sz[0], sz[1])
		}
		pressRun(m, "w")
		if m.dv.wrap {
			t.Fatalf("%dx%d: w again must turn it off", sz[0], sz[1])
		}
	}
}
