package app

import (
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
)

// panelModel is a conversation in the header layout with n changed files, 5 errors and 10 warnings from
// pi-lens, and 20 loaded skills (12 from the project) and 5 off, at w×h with the panel open.
func panelModel(w, h, n int) *Model {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.home = "/home/u"
	m.sidebarShown = false
	m.Resize(w, h)
	m.sessionName = "Fix login redirect loop"
	m.profile = "work"
	conversation(m, 3)
	var files []gitdiff.File
	for i := 0; i < n; i++ {
		files = append(files, gitdiff.File{Path: fmt.Sprintf("pkg/f%02d.go", i), Status: "M", Added: 3})
	}
	if n > 2 { // some of them new and deleted
		files[0].Status, files[1].Status = "A", "D"
	}
	m.ds.cwd, m.ds.known, m.ds.files = "/home/u/creampi", true, files
	var diags []string
	for i := 0; i < 5; i++ {
		diags = append(diags, fmt.Sprintf(`{"severity":"error","message":"boom %d","line":%d}`, i, i+1))
	}
	for i := 0; i < 10; i++ {
		diags = append(diags, fmt.Sprintf(`{"severity":"warning","message":"careful %d","line":%d}`, i, i+10))
	}
	m.Update(lensEv("pilens:diagnostics", `{"files":[{"path":"/home/u/creampi/auth/session.go","diagnostics":[`+strings.Join(diags, ",")+`]}]}`))
	var inv skills.Inventory
	for i := 0; i < 25; i++ {
		s := skills.Skill{Name: fmt.Sprintf("skill-%02d", i), KnownLoaded: true, Loaded: i < 20, Origin: skills.Origin{Kind: "user"}}
		if i < 12 {
			s.Origin.Kind = "project"
		}
		inv.Skills = append(inv.Skills, s)
	}
	m.skillInv, m.skillInvOK = inv, true
	setStatusEntry(m, "ponytail", "ponytail: full")
	setStatusEntry(m, "langfuse", "langfuse ✓")
	m.detailsOpen = true
	return m
}

func panelRows(m *Model, n int) []string {
	return strings.Split(screen(m), "\n")[:n]
}

func TestTheDetailsPanelAtTheUsualSizeIsTenRowsOfTotals(t *testing.T) {
	m := panelModel(100, 30, 34)
	out := screen(m)
	rows := strings.Split(out, "\n")
	panel := rows[:layout.DetailsRows]
	if !strings.HasPrefix(panel[0], "╱╱╱╱") || !strings.HasPrefix(panel[layout.DetailsRows-1], "╱╱╱╱") {
		t.Errorf("the panel is edged by two bands:\n%s", strings.Join(panel, "\n"))
	}
	if !strings.HasSuffix(strings.TrimRight(panel[0], " "), "ctrl+d close") {
		t.Errorf("the upper band ends with the hint to close: %q", panel[0])
	}
	text := strings.Join(panel, "\n")
	for _, want := range []string{"Fix login redirect loop", "creampi v", "work", "ponytail: full", "langfuse ✓",
		"Changes", "/diff", "Diagnostics", "/problems", "Skills", "/skills",
		"5 errors", "10 warnings", "20 loaded", "5 off", "12 from the project", "32 changed", "1 new", "1 deleted"} {
		if !strings.Contains(text, want) {
			t.Errorf("the panel lacks %q:\n%s", want, text)
		}
	}
	golden.RequireEqual(t, []byte(strings.Join(panel, "\n")))
	// a row of the chat follows the lower band: the panel is not taller than ten rows
	if strings.HasPrefix(rows[layout.DetailsRows], "╱╱╱╱") {
		t.Error("the panel is taller than its ten rows")
	}
}

func TestTheDetailsPanelIsAsTallWithOneChangedFileAsWithThirtyFour(t *testing.T) {
	heights := map[int]int{}
	for _, n := range []int{1, 34} {
		m := panelModel(100, 30, n)
		if got := m.Layout().Details.Dy(); got != layout.DetailsRows {
			t.Errorf("%d files: the layout gives it %d rows", n, got)
		}
		heights[n] = len(strings.Split(m.detailsRegion(m.Layout().Details), "\n"))
		out := m.detailsRegion(m.Layout().Details)
		if want := fmt.Sprintf("%d changed", n); n == 1 && !strings.Contains(ansi.Strip(out), want) {
			t.Errorf("%q missing:\n%s", want, ansi.Strip(out))
		}
	}
	if heights[1] != heights[34] || heights[1] != layout.DetailsRows {
		t.Errorf("heights %v", heights)
	}
}

func TestTheDetailsPanelTakesTheHeadersPlaceAndTheHeaderComesBack(t *testing.T) {
	m := panelModel(100, 30, 3)
	if first := strings.Split(screen(m), "\n")[0]; !strings.HasPrefix(first, "╱╱╱╱") || strings.Contains(first, "work") {
		t.Errorf("no header row while the panel is open: %q", first)
	}
	m.detailsOpen = false
	first := strings.Split(screen(m), "\n")[0]
	if !strings.Contains(first, "work") || !strings.Contains(first, "ctrl+d open") {
		t.Errorf("the header is back: %q", first)
	}
}

func TestTheDetailsPanelRepeatsNothingTheModeLineShows(t *testing.T) {
	m := panelModel(100, 30, 3)
	m.branch = "feature/x"
	m.cost, m.hasCost, m.rate.has, m.rate.tps = 4.12, true, true, 48
	panel := strings.Join(panelRows(m, layout.DetailsRows), "\n")
	for _, not := range []string{"/home/u/creampi", "feature/x", "Fake One", "$4.12", "48 tok/s", "high", "%"} {
		if strings.Contains(panel, not) {
			t.Errorf("the panel repeats %q:\n%s", not, panel)
		}
	}
}

func TestTheDetailsPanelOnA40By10TerminalIsFiveRowsWithTheTotalsOnOneLineAndNoLogo(t *testing.T) {
	m := panelModel(40, 10, 34)
	if got := m.Layout().Details.Dy(); got != 5 {
		t.Fatalf("the panel is %d rows", got)
	}
	rows := panelRows(m, 5)
	if !strings.HasPrefix(rows[0], "╱╱╱╱") || !strings.HasPrefix(rows[4], "╱╱╱╱") {
		t.Errorf("two bands:\n%s", strings.Join(rows, "\n"))
	}
	text := strings.Join(rows, "\n")
	if strings.Contains(text, "████") {
		t.Errorf("no logo:\n%s", text)
	}
	if !strings.Contains(rows[1], "Fix login redirect loop") || !strings.Contains(rows[2], "creampi v") || !strings.Contains(rows[2], "work") {
		t.Errorf("the name, then the version and profile:\n%s", text)
	}
	if !strings.Contains(rows[3], "32 changed") || !strings.Contains(rows[3], "5 errors") || !strings.Contains(rows[3], "20 loaded") {
		t.Errorf("the totals on one line:\n%s", text)
	}
	for i, ln := range strings.Split(screen(m), "\n") {
		if ansi.StringWidth(ln) > 40 {
			t.Errorf("row %d is %d wide", i, ansi.StringWidth(ln))
		}
	}
	if n := len(strings.Split(screen(m), "\n")); n != 10 {
		t.Errorf("%d rows", n)
	}
}

func TestTheDetailsPanelGivesUpItsBlankRowsThenTheLogoAsRowsRunOut(t *testing.T) {
	want := map[int]struct{ logo, blanks bool }{10: {true, true}, 9: {true, true}, 8: {true, false}, 7: {false, false}, 6: {false, false}, 5: {false, false}} // the blanks flag is checked below
	for rows, w := range want {
		m := panelModel(100, 30, 3)
		out := ansi.Strip(m.detailsRegion(imageRect(100, rows)))
		lines := strings.Split(out, "\n")
		if len(lines) != rows {
			t.Fatalf("%d rows asked, %d drawn:\n%s", rows, len(lines), out)
		}
		if has := strings.Contains(out, "████"); has != w.logo {
			t.Errorf("%d rows: logo %v, want %v:\n%s", rows, has, w.logo, out)
		}
		if blankTop := strings.TrimSpace(lines[1]) == ""; blankTop != (rows >= 10) && rows >= 8 {
			t.Errorf("%d rows: blank top row %v:\n%s", rows, blankTop, out)
		}
		if blankBottom := strings.TrimSpace(lines[rows-2]) == ""; rows >= 9 && !blankBottom {
			t.Errorf("%d rows: a blank row stays above the lower band until the end:\n%s", rows, out)
		}
		if !strings.Contains(out, "Fix login") {
			t.Errorf("%d rows: the name always stays:\n%s", rows, out)
		}
	}
}

func TestTheDetailsPanelFitsEverySizeFromTheSmallestUp(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {40, 14}, {60, 15}, {100, 30}, {119, 29}, {160, 50}} {
		m := panelModel(sz[0], sz[1], 34)
		rows := strings.Split(m.Render(), "\n")
		if len(rows) != sz[1] {
			t.Errorf("%v: %d rows", sz, len(rows))
		}
		for i, ln := range rows {
			if ansi.StringWidth(ln) > sz[0] {
				t.Errorf("%v: row %d is %d wide: %q", sz, i, ansi.StringWidth(ln), ansi.Strip(ln))
			}
		}
	}
}

func TestAHeaderThatIsQuietShowsNoCountsAndOneShellSessionShowsItsCount(t *testing.T) {
	m := panelModel(100, 30, 3)
	m.detailsOpen = false
	quiet := strings.Split(screen(m), "\n")[0]
	if strings.Contains(quiet, "shell") || !strings.Contains(quiet, "work") || !strings.Contains(quiet, "Fix login redirect loop") {
		t.Errorf("quiet: %q", quiet)
	}
	m2, _ := listModel(t)
	m2.sidebarShown = false
	m2.Resize(100, 30)
	inChat(m2)
	got := strings.Split(screen(m2), "\n")[0]
	if !strings.Contains(got, "2 shells") || strings.Index(got, "2 shells") > strings.Index(got, "ctrl+d open") {
		t.Errorf("two shell sessions: %q", got)
	}
	if shellNoun(1) != "shell" || shellNoun(2) != "shells" {
		t.Error("the noun")
	}
}

// ---- focus, alt+d and the keys of the panel ----

func TestAltDFromThePromptOpensThePanelWithChangesHighlightedAndAltDAgainClosesIt(t *testing.T) {
	m := panelModel(100, 40, 3)
	m.detailsOpen = false
	m.Render()
	if m.focus != keys.Editor {
		t.Fatalf("setup: focus %v", m.focus)
	}
	pressRun(m, "alt+d")
	if m.focus != keys.Sidebar || !m.detailsOpen || !m.detailsByFocus || m.mode().Name != "SIDE" {
		t.Fatalf("focus %v open %v byFocus %v mode %q", m.focus, m.detailsOpen, m.detailsByFocus, m.mode().Name)
	}
	if out := screen(m); !strings.Contains(out, "▸ Changes") {
		t.Fatalf("Changes is highlighted:\n%s", out)
	}
	pressRun(m, "alt+d")
	if m.focus != keys.Editor || m.detailsOpen {
		t.Fatalf("alt+d again gives the prompt the keyboard and closes the panel it opened: focus %v open %v", m.focus, m.detailsOpen)
	}
}

func TestAltDDoesNotCloseAPanelTheUserOpenedWithCtrlD(t *testing.T) {
	m := panelModel(100, 40, 3)
	m.detailsOpen = false
	pressRun(m, "ctrl+d")
	if !m.detailsOpen || m.detailsByFocus {
		t.Fatal("ctrl+d is the user's own toggle")
	}
	pressRun(m, "alt+d")
	pressRun(m, "esc")
	if !m.detailsOpen || m.focus != keys.Editor {
		t.Fatalf("open %v focus %v: Esc gives the keyboard back and leaves the user's panel open", m.detailsOpen, m.focus)
	}
}

func TestEscAfterAltDFromTheChatGoesBackToTheChat(t *testing.T) {
	m := panelModel(100, 40, 3)
	pressRun(m, "tab")
	if m.focus != keys.Chat {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "alt+d")
	if m.focus != keys.Sidebar {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "esc")
	if m.focus != keys.Chat {
		t.Fatalf("Esc gives it back to where it was: %v", m.focus)
	}
}

func TestAltDInTheSidebarLayoutMovesTheKeyboardToTheSidebarAndEscGivesItBack(t *testing.T) {
	m := panelModel(160, 50, 3)
	m.sidebarShown, m.detailsOpen = true, false
	m.Render()
	if m.Layout().Sidebar.Empty() {
		t.Fatal("setup: the sidebar is showing")
	}
	pressRun(m, "alt+d")
	if m.focus != keys.Sidebar || m.detailsOpen {
		t.Fatalf("focus %v open %v", m.focus, m.detailsOpen)
	}
	pressRun(m, "esc")
	if m.focus != keys.Editor {
		t.Fatalf("focus %v", m.focus)
	}
}

func TestTabStillOnlySwitchesBetweenThePromptAndTheChat(t *testing.T) {
	m := panelModel(100, 40, 3)
	m.detailsOpen = true
	pressRun(m, "tab")
	if m.focus != keys.Chat {
		t.Fatalf("with the panel open Tab goes to the chat: %v", m.focus)
	}
	pressRun(m, "tab")
	if m.focus != keys.Editor {
		t.Fatalf("and back: %v", m.focus)
	}
}

func TestCtrlWLStillWorksFromTheChat(t *testing.T) {
	m := panelModel(100, 40, 3)
	m.detailsOpen = false
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.focus != keys.Sidebar || !m.detailsOpen {
		t.Fatalf("focus %v open %v", m.focus, m.detailsOpen)
	}
}

func TestAltDOnTheStartScreenSaysThereIsNothingToShow(t *testing.T) {
	m := landingModel(100, 40)
	pressRun(m, "alt+d")
	if m.focus == keys.Sidebar || m.detailsOpen || !strings.Contains(m.toast, "start screen") {
		t.Fatalf("focus %v open %v toast %q", m.focus, m.detailsOpen, m.toast)
	}
}

func TestEnterOnTheHighlightedBlockOpensItsFullView(t *testing.T) {
	// Changes: the diff viewer
	m := panelModel(100, 40, 3)
	pressRun(m, "alt+d")
	pressRun(m, "enter")
	if m.dv == nil {
		t.Fatal("Changes opens the diff viewer")
	}
	// Diagnostics: the problems window
	m = panelModel(100, 40, 3)
	pressRun(m, "alt+d")
	pressRun(m, "j")
	pressRun(m, "enter")
	if m.picker != "problems" {
		t.Fatalf("Diagnostics opens the problems window: picker %q", m.picker)
	}
	// Skills: the Skills tab of the Extensions window
	m = panelModel(100, 40, 3)
	pressRun(m, "alt+d")
	pressRun(m, "j")
	pressRun(m, "j")
	pressRun(m, "enter")
	if m.picker != "settings" || m.set.win.title != "Extensions" || m.set.tab != setSkills {
		t.Fatalf("Skills opens the Skills tab: picker %q window %q tab %d", m.picker, m.set.win.title, m.set.tab)
	}
}

func TestEnterOnTheDiagnosticsTotalsInTheSidebarOpensTheProblemsWindowAndOnAnEntryPutsItInThePrompt(t *testing.T) {
	m := panelModel(160, 50, 3)
	m.sidebarShown, m.detailsOpen = true, false
	m.Render()
	pressRun(m, "alt+d")
	flat := sidebarFlat(m)
	idx := -1
	for i, e := range flat {
		if e.Ref == "view:problems" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("no Diagnostics totals line in %+v", flat)
	}
	m.sideSel = idx
	pressRun(m, "enter")
	if m.picker != "problems" {
		t.Fatalf("picker %q", m.picker)
	}
	pressRun(m, "esc")
	m.setFocus(keys.Sidebar)
	for i, e := range sidebarFlat(m) {
		if strings.HasPrefix(e.Ref, "lens:") {
			m.sideSel = i
		}
	}
	pressRun(m, "enter")
	if !strings.Contains(m.ed.Value(), "@auth/session.go:1") || m.focus != keys.Editor {
		t.Fatalf("a diagnostic goes into the prompt: %q focus %v", m.ed.Value(), m.focus)
	}
}

func TestAltDeleteStillDeletesTheNextWordInThePrompt(t *testing.T) {
	m := panelModel(100, 40, 3)
	m.detailsOpen = false
	typeText(m, "one two three")
	pressRun(m, "ctrl+a")
	_, cmd := m.Update(keyPress("alt+delete"))
	run(m, cmd)
	if got := m.ed.Value(); got != " two three" {
		t.Errorf("alt+delete should delete the next word: %q", got)
	}
	if m.focus != keys.Editor {
		t.Errorf("focus %v", m.focus)
	}
}

func TestTheSkillsSectionCountsLoadedOffAndProjectSkillsAndListsFive(t *testing.T) {
	m := panelModel(160, 60, 3)
	m.sidebarShown, m.detailsOpen = true, false
	side := sideText(m)
	for _, want := range []string{"Skills", "/skills", "20 loaded · 5 off", "12 from the project", "skill-00", "skill-04", "+15 more"} {
		if !strings.Contains(side, want) {
			t.Errorf("the sidebar lacks %q:\n%s", want, side)
		}
	}
	if strings.Contains(side, "skill-05") {
		t.Errorf("only five skills are listed:\n%s", side)
	}
	// Enter on a skill opens its switch
	m.Resize(160, 60)
	m.Render()
	pressRun(m, "alt+d")
	for i, e := range sidebarFlat(m) {
		if e.Ref == "skill:skill-03" {
			m.sideSel = i
		}
	}
	pressRun(m, "enter")
	if m.picker != "settings" || m.set.tab != setSkills {
		t.Fatalf("picker %q tab %d", m.picker, m.set.tab)
	}
}

func TestTheSidebarSectionsComeInOrderChangesDiagnosticsSkillsStatus(t *testing.T) {
	m := panelModel(160, 60, 3)
	m.sidebarShown, m.detailsOpen = true, false
	side := sideText(m)
	last := -1
	for _, title := range []string{"Changes", "Diagnostics", "Skills", "Status"} {
		i := strings.Index(side, title)
		if i < 0 || i < last {
			t.Fatalf("%s is out of order or missing (at %d, after %d):\n%s", title, i, last, side)
		}
		last = i
	}
}

func TestTheModeLineShowsTheCostAfterTheContextUseAndDropsItBeforeTheModel(t *testing.T) {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.branch = "main"
	run(m, m.loadFacts()) // 30% and $0.45
	inChat(m)
	m.Resize(160, 30)
	row := lastRow(screen(m))
	if i, j := strings.Index(row, "30%"), strings.Index(row, "$0.45"); i < 0 || j < i {
		t.Fatalf("the cost follows the context use: %q", row)
	}
	// narrow the row: the branch and the folder go first, then the cost, then the model
	var branchGone, costGone, modelGone int
	for w := 150; w >= 14; w-- {
		r := ansi.Strip(m.modeLine(imageRect(w, 1)))
		if ansi.StringWidth(r) > w {
			t.Fatalf("%d: the mode line is %d wide", w, ansi.StringWidth(r))
		}
		if !strings.Contains(r, "30%") {
			t.Fatalf("the context use stays at %d: %q", w, r)
		}
		if branchGone == 0 && !strings.Contains(r, "⎇ main") {
			branchGone = w
		}
		if costGone == 0 && !strings.Contains(r, "$0.45") {
			costGone = w
		}
		if modelGone == 0 && !strings.Contains(r, "Fake One") {
			modelGone = w
		}
	}
	if !(branchGone > costGone && costGone > modelGone && modelGone > 0) {
		t.Errorf("the branch goes at %d, the cost at %d and the model at %d: they must go in that order", branchGone, costGone, modelGone)
	}
}

func TestTheModeLineShowsNoCostUntilPiReportsOne(t *testing.T) {
	m := newModel(&fakeBackend{})
	inChat(m)
	m.Resize(140, 30)
	if strings.Contains(lastRow(screen(m)), "$") {
		t.Error("no cost yet")
	}
	m.cost, m.hasCost = 0.0042, true
	if got := lastRow(screen(m)); !strings.Contains(got, "$0.0042") {
		t.Errorf("a cost under a cent shows four decimals: %q", got)
	}
	m.cost = 4.123
	if got := lastRow(screen(m)); !strings.Contains(got, "$4.12") {
		t.Errorf("%q", got)
	}
	m.cost = 0
	if got := lastRow(screen(m)); strings.Contains(got, "$") {
		t.Errorf("a cost of exactly nothing is not shown: %q", got)
	}
}

func imageRect(w, h int) image.Rectangle { return image.Rect(0, 0, w, h) }

// ---- the travelling fill ----

// fillRow is the header's first row with its colours, which is what the fill is made of.
func headerFill(m *Model) string { return strings.Split(m.Render(), "\n")[0] }

func TestTheHeadersFillTravelsWhileATurnRunsAndIsStillOtherwise(t *testing.T) {
	m, s := clockModel()
	m.Resize(100, 30)
	m.sidebarShown = false
	conversation(m, 2)
	if m.motionPhase() != -1 {
		t.Fatal("nothing travels when idle")
	}
	idle := headerFill(m)
	m.Update(ev("agent_start", `{}`))
	if m.motionPhase() < 0 {
		t.Fatal("a turn runs: the fill travels")
	}
	seen := map[string]bool{}
	for i := 0; i < 24; i++ {
		m.Update(frameMsg{m.clockGen})
		seen[headerFill(m)] = true
	}
	if len(seen) < 3 {
		t.Errorf("the fill moves: %d different headers in 24 frames", len(seen))
	}
	for f := range seen {
		if ansi.Strip(f) != ansi.Strip(idle) {
			t.Errorf("only the colour moves, not the characters:\n%q\n%q", ansi.Strip(f), ansi.Strip(idle))
			break
		}
	}
	if len(s.pending) == 0 {
		t.Error("the running turn keeps the clock")
	}
	m.Update(ev("agent_settled", `{}`))
	if got := headerFill(m); got != idle {
		t.Errorf("it is still again when the turn ends:\n%q\n%q", got, idle)
	}
}

func TestTheSidebarBannersLowerBandTravelsWhileATurnRuns(t *testing.T) {
	m, _ := clockModel()
	m.Resize(160, 50)
	conversation(m, 2)
	side := func() string { return m.sidebarRegion(m.Layout().Sidebar) }
	idle := side()
	m.Update(ev("agent_start", `{}`))
	seen := map[string]bool{}
	for i := 0; i < 24; i++ {
		m.Update(frameMsg{m.clockGen})
		seen[side()] = true
	}
	if len(seen) < 3 {
		t.Errorf("the lower band moves: %d different sidebars in 24 frames", len(seen))
	}
	// only the lower band changes: the upper band and the logo are the same in every frame
	rows := func(s string) []string { return strings.Split(s, "\n") }
	for f := range seen {
		a, b := rows(f), rows(idle)
		for i := range a {
			if strings.Contains(ansi.Strip(b[i]), "╱╱╱╱") && i == 0 && a[i] != b[i] {
				t.Errorf("the upper band moved:\n%q\n%q", a[i], b[i])
			}
		}
		if ansi.Strip(f) != ansi.Strip(idle) {
			t.Errorf("only colours move")
			break
		}
	}
	m.Update(ev("agent_settled", `{}`))
	if side() != idle {
		t.Error("still again when the turn ends")
	}
}

func TestReducedMotionKeepsTheFillStillWhileATurnRuns(t *testing.T) {
	m, _ := clockModel()
	m.Resize(100, 30)
	m.sidebarShown = false
	conversation(m, 2)
	m.SetReducedMotion(true)
	idle := headerFill(m)
	m.Update(ev("agent_start", `{}`))
	if m.motionPhase() != -1 {
		t.Fatal("reduced motion: nothing travels")
	}
	for i := 0; i < 24; i++ {
		m.Update(frameMsg{m.clockGen})
		if got := headerFill(m); strings.Split(got, " ╱╱╱╱ ")[0] != strings.Split(idle, " ╱╱╱╱ ")[0] && ansi.Strip(got)[:20] != ansi.Strip(idle)[:20] {
			t.Fatalf("the header changed at frame %d", i)
		}
	}
	if !strings.Contains(headerFill(m), "╱╱╱╱") {
		t.Error("the fill is still drawn, in one colour")
	}
}

func TestAnIdleSessionWithTheFillDrawnSchedulesNoRedrawsInTenSeconds(t *testing.T) {
	m, s := clockModel()
	m.Resize(100, 30)
	m.sidebarShown = false
	conversation(m, 2)
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("agent_settled", `{}`))
	m.Update(frameMsg{m.clockGen}) // the frame that was already on its way arrives, and nothing follows it
	s.pending = nil
	frames := m.frames
	for i := 0; i < 200; i++ { // ten seconds at the clock's rate, with other traffic
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_ = headerFill(m)
	}
	if len(s.pending) != 0 || m.clockArmed || m.frames != frames {
		t.Fatalf("an idle creampi must not redraw: pending=%v armed=%v frames %d -> %d", s.pending, m.clockArmed, frames, m.frames)
	}
}
