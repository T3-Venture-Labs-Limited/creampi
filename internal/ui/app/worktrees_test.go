package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/worktree"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func putFile(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// wtRepo is origin + main + .worktrees/dev-152 (2 ahead, 3 changed).
func wtRepo(t *testing.T) (main, linked string) {
	t.Helper()
	root := fixedTemp(t)
	if r, err := filepath.EvalSymlinks(root); err == nil { // git reports real paths (on macOS /tmp is a link)
		root = r
	}
	origin := filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	main = filepath.Join(root, "main")
	gitIn(t, root, "clone", "-q", origin, main)
	putFile(t, filepath.Join(main, "a.txt"), "a\n")
	gitIn(t, main, "add", ".")
	gitIn(t, main, "commit", "-q", "-m", "init")
	gitIn(t, main, "push", "-q", "origin", "HEAD:main")
	gitIn(t, main, "branch", "--set-upstream-to=origin/main")
	linked = filepath.Join(main, ".worktrees", "dev-152")
	gitIn(t, main, "worktree", "add", "-q", linked, "-b", "morgan/dev-152", "origin/main")
	for _, n := range []string{"c1", "c2"} {
		putFile(t, filepath.Join(linked, n+".txt"), n)
		gitIn(t, linked, "add", ".")
		gitIn(t, linked, "commit", "-q", "-m", n)
	}
	putFile(t, filepath.Join(linked, "a.txt"), "changed\n")
	putFile(t, filepath.Join(linked, "u1.txt"), "x")
	putFile(t, filepath.Join(linked, "u2.txt"), "y")
	return main, linked
}

func wtModel(t *testing.T, cwd string) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.cwd = cwd
	m.now = func() time.Time { return time.Now() }
	return m
}

// openWT runs the real git gather and opens the dialog.
func openWT(t *testing.T, m *Model) {
	t.Helper()
	run(m, m.loadWorktrees(true))
	if m.picker != "worktrees" {
		t.Fatalf("not open: picker %q toast %q", m.picker, m.toast)
	}
}

func TestWorktreeDialogListsBothMarksCurrentAndShowsCounts(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	out := screen(m)
	for _, want := range []string{"main  main", ".worktrees/dev-152  morgan/dev-152", "3 changed", "↑2", "●"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	rows := m.wtRows("")
	if !rows[0].Current || rows[1].Current {
		t.Fatalf("current mark wrong: %+v", rows)
	}
}

func TestWorktreeDialogGolden(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	// the age and temp paths vary: normalise them
	txt := ansi.Strip(dialog.Render(*m.dialogs.Top(), 90, &m.styles))
	txt = strings.ReplaceAll(txt, main, "<repo>")
	for _, a := range []string{"just now", "1m", "2m"} {
		txt = strings.ReplaceAll(txt, a, "<age>")
	}
	// the temp path length changes the padding: make every row end the same way
	var lines []string
	for _, ln := range strings.Split(txt, "\n") {
		if t, ok := strings.CutSuffix(ln, "│"); ok && strings.HasPrefix(ln, "│") {
			ln = strings.TrimRight(t, " ") + " │"
		}
		lines = append(lines, ln)
	}
	txt = strings.Join(lines, "\n")
	golden.RequireEqual(t, []byte(txt))
}

func TestWorktreeFilter(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	// "dev-152", not "152": the temp folder's random name can hold "152" and match the main row too
	searchText(m, "dev-152")
	if rows := m.wtRows(m.dialogs.Top().Filter); len(rows) != 1 || rows[0].Branch != "morgan/dev-152" {
		t.Fatalf("%+v", rows)
	}
	if !strings.Contains(strings.Join(m.dialogs.Top().Preview, "\n"), "tracks origin/main") {
		t.Fatalf("preview %v", m.dialogs.Top().Preview)
	}
}

func TestWorktreeDialogOutsideARepoSaysSo(t *testing.T) {
	m := wtModel(t, t.TempDir())
	run(m, m.loadWorktrees(true))
	if m.picker == "worktrees" || !strings.Contains(m.toast, "not a git repository") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
}

func TestCreateWorktreeThroughThePrompts(t *testing.T) {
	main, _ := wtRepo(t)
	putFile(t, filepath.Join(main, ".env"), "SECRET=1")
	putFile(t, filepath.Join(main, ".pi", "settings.json"), `{"x":1}`)
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "n")
	if m.followUp != "wtname" {
		t.Fatalf("follow %q", m.followUp)
	}
	m.wtCfg.BranchPrefix = "morgan"
	typeText(m, "Fix")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	typeText(m, "Login")
	pressRun(m, "enter")
	if m.followUp != "wtbase" || m.dialogs.Top().Text != "origin/main" {
		t.Fatalf("base prompt: follow %q text %q", m.followUp, m.dialogs.Top().Text)
	}
	pressRun(m, "enter") // accept the base
	path := filepath.Join(main, ".worktrees", "fix-login")
	if gitIn(t, path, "rev-parse", "--abbrev-ref", "HEAD") != "morgan/fix-login" {
		t.Fatal("wrong branch")
	}
	if _, err := os.Stat(filepath.Join(path, ".env")); err == nil {
		t.Fatal(".env copied")
	}
	if b, _ := os.ReadFile(filepath.Join(path, ".pi", "settings.json")); string(b) != `{"x":1}` {
		t.Fatalf("settings %q", b)
	}
	if m.picker != "wtmove" || !strings.Contains(screen(m), "Move this session there?") {
		t.Fatalf("no offer to move: picker %q\n%s", m.picker, screen(m))
	}
	pressRun(m, "esc") // stay
	if m.picker != "worktrees" || len(m.wtRows("")) != 3 {
		t.Fatalf("picker %q rows %d", m.picker, len(m.wtRows("")))
	}
}

func TestCreateEscapeLeavesNothingBehind(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "n")
	typeText(m, "ghost")
	pressRun(m, "enter")
	pressRun(m, "esc")
	if m.picker != "worktrees" || m.dialogs.Len() != 1 {
		t.Fatalf("picker %q dialogs %d", m.picker, m.dialogs.Len())
	}
	if _, err := os.Stat(filepath.Join(main, ".worktrees", "ghost")); err == nil {
		t.Fatal("created after cancel")
	}
}

func TestCreateWithABadNameStaysOnThePrompt(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "n")
	typeText(m, "!!!")
	pressRun(m, "enter")
	if m.followUp != "wtname" || !strings.Contains(m.toast, "letters or digits") {
		t.Fatalf("follow %q toast %q", m.followUp, m.toast)
	}
}

func TestRemoveDirtyIsRefusedWithTheCount(t *testing.T) {
	main, linked := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "down")
	pressRun(m, "d")
	if m.picker != "worktrees" || !strings.Contains(m.toast, "3 changed files") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
	if _, err := os.Stat(linked); err != nil {
		t.Fatal("removed a dirty worktree")
	}
}

func TestRemoveCurrentAndMainAreRefused(t *testing.T) {
	main, _ := wtRepo(t)
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "d") // main, current
	if !strings.Contains(m.toast, "current worktree") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestRemoveCleanAsksThenRemoves(t *testing.T) {
	main, linked := wtRepo(t)
	gitIn(t, linked, "checkout", "--", "a.txt")
	_ = os.Remove(filepath.Join(linked, "u1.txt"))
	_ = os.Remove(filepath.Join(linked, "u2.txt"))
	m := wtModel(t, main)
	openWT(t, m)
	pressRun(m, "down")
	pressRun(m, "d")
	if m.picker != "wtdel" {
		t.Fatalf("no confirm, picker %q toast %q", m.picker, m.toast)
	}
	pressRun(m, "enter") // Cancel
	if _, err := os.Stat(linked); err != nil || m.picker != "worktrees" {
		t.Fatalf("cancel removed it or lost the list: picker %q", m.picker)
	}
	pressRun(m, "d")
	pressRun(m, "down")
	pressRun(m, "enter")
	if _, err := os.Stat(linked); err == nil {
		t.Fatal("not removed")
	}
	if len(m.wtRows("")) != 1 || m.picker != "worktrees" {
		t.Fatalf("list not refreshed: %d rows picker %q", len(m.wtRows("")), m.picker)
	}
}

func TestSidebarWorktreeLineOnlyWithMoreThanOne(t *testing.T) {
	main, linked := wtRepo(t)
	m := wtModel(t, linked)
	cmd := m.lookupBranch()
	run(m, cmd)
	if m.branch != "morgan/dev-152" {
		t.Fatalf("branch %q", m.branch)
	}
	if got := m.worktreeLine(); got != "dev-152 · 2 worktrees" {
		t.Fatalf("line %q", got)
	}
	side := ansi.Strip(sideTextWide(m))
	if strings.Contains(side, "⎇") || !strings.Contains(side, "⌥ dev-152 · 2 worktrees") {
		t.Fatalf("the sidebar has the worktree line and not the branch, which the mode line shows:\n%s", side)
	}
	inChat(m) // the start screen says the branch itself, so the mode line leaves it out
	m.Resize(160, 40)
	if mode := lastRow(ansi.Strip(m.Render())); !strings.Contains(mode, "⎇ morgan/dev-152") {
		t.Fatalf("the mode line shows the worktree's branch: %q", mode)
	}
	solo := t.TempDir()
	gitIn(t, solo, "init", "-q", "-b", "main")
	putFile(t, filepath.Join(solo, "f"), "x")
	gitIn(t, solo, "add", ".")
	gitIn(t, solo, "commit", "-q", "-m", "x")
	m2 := wtModel(t, solo)
	run(m2, m2.lookupBranch())
	if m2.worktreeLine() != "" {
		t.Fatalf("a single worktree must not get a line: %q", m2.worktreeLine())
	}
	_ = main
	_ = worktree.Timeout
}

func sideTextWide(m *Model) string { return sideText(m) }

// ---- moving the session (task 3.3) ----

func trustAll(t *testing.T, m *Model, dirs ...string) {
	t.Helper()
	agent := t.TempDir()
	var parts []string
	for _, d := range dirs {
		parts = append(parts, `"`+d+`": true`)
	}
	putFile(t, filepath.Join(agent, "trust.json"), "{"+strings.Join(parts, ",")+"}")
	m.agentDir = agent
}

func moveRig(t *testing.T, canMove bool) (*Model, *fakeBackend, string, string) {
	t.Helper()
	main, linked := wtRepo(t)
	be := &fakeBackend{canMove: canMove}
	m := wtModel(t, main)
	m.be = be
	trustAll(t, m, main)
	openWT(t, m)
	return m, be, main, linked
}

func selectWT(t *testing.T, m *Model, path string) {
	t.Helper()
	for i, r := range m.wtRows("") {
		if r.Path == path {
			m.dialogs.Top().Cursor = i
			return
		}
	}
	t.Fatalf("no worktree %s", path)
}

func TestMoveWithWarningsAsksThenMoves(t *testing.T) {
	m, be, main, linked := moveRig(t, true)
	// make the current (main) worktree dirty so there is something to warn about
	putFile(t, filepath.Join(main, "dirty.txt"), "x")
	run(m, m.loadWorktrees(false))
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if m.picker != "wtwarn" || !strings.Contains(screen(m), "1 uncommitted file stay in main") {
		t.Fatalf("no warning, picker %q:\n%s", m.picker, screen(m))
	}
	pressRun(m, "enter") // Cancel
	if len(be.moved) != 0 || m.picker != "worktrees" {
		t.Fatalf("cancel moved: %v picker %q", be.moved, m.picker)
	}
	selectWT(t, m, linked)
	pressRun(m, "enter")
	pressRun(m, "down")
	pressRun(m, "enter")
	if len(be.moved) != 1 || be.moved[0] != linked {
		t.Fatalf("moved %v", be.moved)
	}
	if m.dialogs.Len() != 0 {
		t.Fatal("dialogs left open")
	}
}

func TestCleanMoveStartsAtOnce(t *testing.T) {
	m, be, main, linked := moveRig(t, true)
	_ = main
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if len(be.moved) != 1 || be.moved[0] != linked {
		t.Fatalf("moved %v picker %q toast %q", be.moved, m.picker, m.toast)
	}
}

func TestMoveIntoAnUntrustedFolderIsRefusedWithAdvice(t *testing.T) {
	m, be, _, linked := moveRig(t, true)
	m.agentDir = t.TempDir() // no trust decisions at all
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if len(be.moved) != 0 || !strings.Contains(m.toast, "open plain `pi`") || !strings.Contains(m.toast, "trust it first") {
		t.Fatalf("moved %v toast %q", be.moved, m.toast)
	}
}

func TestMoveNeedsTheBridgeAndRefusesTheCurrentWorktree(t *testing.T) {
	m, be, _, linked := moveRig(t, false)
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if len(be.moved) != 0 || !strings.Contains(m.toast, "needs the creampi extension") {
		t.Fatalf("toast %q", m.toast)
	}
	m2, be2, main, _ := moveRig(t, true)
	selectWT(t, m2, main)
	pressRun(m2, "enter")
	if len(be2.moved) != 0 || !strings.Contains(m2.toast, "already in") {
		t.Fatalf("toast %q", m2.toast)
	}
}

func TestMoveWaitsUntilTheAgentIsIdle(t *testing.T) {
	m, be, _, linked := moveRig(t, true)
	m.working = true
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if len(be.moved) != 0 || m.wt.pending == nil || !strings.Contains(m.toast, "when the agent finishes") {
		t.Fatalf("moved %v pending %v toast %q", be.moved, m.wt.pending, m.toast)
	}
	_, cmd := m.Update(ev("agent_settled", `{}`))
	run(m, cmd)
	if len(be.moved) != 1 || be.moved[0] != linked || m.wt.pending != nil {
		t.Fatalf("moved %v pending %v", be.moved, m.wt.pending)
	}
}

func TestFailedMoveStaysAndSaysWhy(t *testing.T) {
	m, be, main, linked := moveRig(t, true)
	be.switchErr = errString("an extension cancelled the move")
	selectWT(t, m, linked)
	pressRun(m, "enter")
	if len(be.moved) != 1 || !strings.Contains(m.toast, "staying in main") || !strings.Contains(m.toast, "cancelled") {
		t.Fatalf("toast %q", m.toast)
	}
	if m.cwd != main {
		t.Fatalf("cwd changed to %s", m.cwd)
	}
}

func TestCreateThenMoveHereMovesToTheNewWorktree(t *testing.T) {
	m, be, main, _ := moveRig(t, true)
	pressRun(m, "n")
	typeText(m, "fresh")
	pressRun(m, "enter")
	pressRun(m, "enter") // base
	if m.picker != "wtmove" {
		t.Fatalf("picker %q", m.picker)
	}
	pressRun(m, "down")
	pressRun(m, "enter")
	want := filepath.Join(main, ".worktrees", "fresh")
	if len(be.moved) != 1 || be.moved[0] != want {
		t.Fatalf("moved %v want %s", be.moved, want)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// lastRow is the bottom row of a screen: the mode line.
func lastRow(screen string) string {
	rows := strings.Split(screen, "\n")
	return rows[len(rows)-1]
}
