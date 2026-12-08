package app

import (
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// osRig is a model whose `openspec` CLI is a counting script and whose clock
// the test moves by hand.
type osRig struct {
	m       *Model
	now     time.Time
	count   func() int
	setDone func(int) // what the fake CLI reports as the change's completed tasks
}

func newOSRig(t *testing.T) *osRig {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "openspec", "changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "openspec")
	log := filepath.Join(t.TempDir(), "calls")
	done := filepath.Join(t.TempDir(), "done")
	_ = os.WriteFile(done, []byte("1"), 0o600)
	script := `#!/bin/sh
[ "$1" = "list" ] && echo x >> "` + log + `"
case "$1" in
context) echo '{"root":{"path":"` + root + `"}}' ;;
list) echo '{"changes":[{"name":"c1","completedTasks":'$(cat "` + done + `")',"totalTasks":4,"status":"in-progress"}],"root":{"path":"` + root + `"}}' ;;
status) echo '{"schemaName":"spec-driven","isPlanningComplete":true,"artifacts":[{"id":"tasks","status":"done"}]}' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := openspec.New()
	c.Bin = bin
	r := &osRig{now: time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)}
	r.m = newModel(&fakeBackend{})
	r.m.Resize(120, 40)
	r.m.now = func() time.Time { return r.now }
	r.m.SetCwd(root)
	r.m.SetOpenSpec(c)
	r.setDone = func(n int) { _ = os.WriteFile(done, []byte(strconv.Itoa(n)), 0o600) }
	r.count = func() int {
		b, _ := os.ReadFile(log)
		return len(b) / 2
	}
	return r
}

// settle runs the command chain to the end: the refresh result comes back, and
// timer commands are not waited for (the test fires them by hand).
func (r *osRig) run(cmd tea.Cmd) {
	r.m.Update(nil)
	for _, msg := range collect(cmd) {
		switch msg.(type) {
		case osDoneMsg:
			_, c := r.m.Update(msg)
			r.run(c)
		}
	}
}

// collect executes a command tree and returns the messages that arrive at
// once. Timer commands (tea.Tick) are skipped.
func collect(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			var out []tea.Msg
			for _, c := range b {
				out = append(out, collect(c)...)
			}
			return out
		}
		return []tea.Msg{msg}
	case <-time.After(700 * time.Millisecond):
		return nil // a timer
	}
}

func TestOpenSpecRefreshesOnStartAndShowsTheChange(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	s := r.m.OpenSpec()
	if s == nil || len(s.Changes) != 1 || s.Changes[0].Done != 1 || r.count() != 1 {
		t.Fatalf("snap %+v calls %d", s, r.count())
	}
}

func TestOpenSpecToolCallRefreshesAfterTheDebounce(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	r.now = r.now.Add(10 * time.Second)
	// an unrelated tool call does nothing
	r.run(r.m.osEvent(ev("tool_execution_end", `{"toolCallId":"a","toolName":"bash","args":{"command":"ls"},"result":{"content":[]}}`).Rec))
	if r.count() != 1 {
		t.Fatalf("unrelated tool refreshed: %d", r.count())
	}
	// an edit of tasks.md schedules a refresh 500 ms out, not now
	cmd := r.m.osEvent(ev("tool_execution_end", `{"toolCallId":"b","toolName":"edit","args":{"path":"openspec/changes/c1/tasks.md"},"result":{"content":[]}}`).Rec)
	r.run(cmd)
	if r.count() != 1 {
		t.Fatalf("refreshed before the debounce: %d", r.count())
	}
	r.now = r.now.Add(600 * time.Millisecond)
	_, cmd = r.m.Update(osTickMsg{gen: r.m.os.gen})
	r.run(cmd)
	if r.count() != 2 {
		t.Fatalf("no refresh after the debounce: %d", r.count())
	}
}

func TestOpenSpecBlockShowsTheNewTaskCountAfterATasksEdit(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	if got := blockText(r.m, 100); !strings.Contains(got, "1/4") {
		t.Fatalf("before the edit:\n%s", got)
	}
	r.now = r.now.Add(10 * time.Second)
	r.setDone(2) // the agent ticked a task
	r.run(r.m.osEvent(ev("tool_execution_end", `{"toolCallId":"b","toolName":"edit","args":{"path":"openspec/changes/c1/tasks.md"},"result":{"content":[]}}`).Rec))
	r.now = r.now.Add(600 * time.Millisecond) // the debounce: well inside the five seconds
	_, cmd := r.m.Update(osTickMsg{gen: r.m.os.gen})
	r.run(cmd)
	if got := blockText(r.m, 100); !strings.Contains(got, "2/4") || strings.Contains(got, "1/4") {
		t.Fatalf("after the edit:\n%s", got)
	}
	if !strings.Contains(ansi.Strip(r.m.aboveRegion(image.Rect(0, 0, 100, 3))), "2/4") {
		t.Fatal("the region above the prompt shows the new count")
	}
}

func TestOpenSpecSettledTurnRefreshes(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	r.now = r.now.Add(5 * time.Second)
	r.run(r.m.osEvent(ev("agent_settled", `{}`).Rec))
	if r.count() != 2 {
		t.Fatalf("calls %d", r.count())
	}
}

func TestOpenSpecIdleTimerBacksOff(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	r.now = r.now.Add(29 * time.Second)
	_, cmd := r.m.Update(osTickMsg{gen: r.m.os.gen})
	r.run(cmd)
	if r.count() != 1 {
		t.Fatalf("refreshed before 30 s: %d", r.count())
	}
	r.now = r.now.Add(2 * time.Second)
	_, cmd = r.m.Update(osTickMsg{gen: r.m.os.gen})
	r.run(cmd)
	if r.count() != 2 || r.m.os.sched.Interval() != 60*time.Second {
		t.Fatalf("calls %d interval %s", r.count(), r.m.os.sched.Interval())
	}
}

func TestOpenSpecStaleTimerIsIgnored(t *testing.T) {
	r := newOSRig(t)
	r.run(r.m.osKick())
	r.now = r.now.Add(40 * time.Second)
	_, cmd := r.m.Update(osTickMsg{gen: r.m.os.gen - 1})
	r.run(cmd)
	if r.count() != 1 {
		t.Fatalf("an old timer fired a refresh: %d", r.count())
	}
}

func TestOpenSpecNoRootShowsNothingAndStopsPolling(t *testing.T) {
	r := newOSRig(t)
	r.m.SetCwd(t.TempDir()) // a folder without openspec/ (CLI script still says a root exists, so use a missing CLI)
	c := openspec.New()
	c.Bin = filepath.Join(t.TempDir(), "absent")
	r.m.SetOpenSpec(c)
	r.run(r.m.osKick())
	if r.m.OpenSpec() != nil || !r.m.os.sched.Next().IsZero() {
		t.Fatal("a folder with no OpenSpec must show nothing and schedule nothing")
	}
}

func TestOpenSpecFolderChangeDropsTheOldAnswerAndRefreshesTheNewFolder(t *testing.T) {
	r := newOSRig(t)
	cmd := r.m.osKick() // a refresh for folder A is running
	if r.m.os.runs != 1 {
		t.Fatalf("runs %d", r.m.os.runs)
	}
	r.m.cwd = t.TempDir() // the user moved to folder B before it finished
	msgs := collect(cmd)
	if len(msgs) != 1 {
		t.Fatalf("msgs %v", msgs)
	}
	_, next := r.m.Update(msgs[0])
	if r.m.OpenSpec() != nil {
		t.Fatalf("folder A's changes were shown for folder B: %+v", r.m.OpenSpec())
	}
	if r.m.os.runs != 2 || r.m.os.dir != r.m.cwd {
		t.Fatalf("no refresh for the new folder: runs %d dir %q cwd %q", r.m.os.runs, r.m.os.dir, r.m.cwd)
	}
	r.run(next)
	if r.m.OpenSpec() == nil || r.m.OpenSpec().Root == "" {
		t.Fatal("the new folder's answer was not applied")
	}
}

func TestModelWithoutAClientDoesNothing(t *testing.T) {
	m := newModel(&fakeBackend{})
	if m.osKick() != nil || m.osPoll() != nil {
		t.Fatal("must be inert without a client")
	}
}

// ---- the block above the prompt ----

func snapOf(cs ...openspec.Change) *openspec.Snapshot {
	return &openspec.Snapshot{Root: "/r", Changes: cs, Taken: time.Now()}
}

func ch(name string, done, total int, status string, arts ...string) openspec.Change {
	c := openspec.Change{Name: name, Schema: "spec-driven", Done: done, Total: total, Status: status}
	for _, a := range arts {
		c.Artifacts = append(c.Artifacts, openspec.Artifact{ID: a[2:], Status: map[string]string{"d:": "done", "r:": "ready", "b:": "blocked"}[a[:2]]})
	}
	return c
}

func sideText(m *Model) string {
	return ansi.Strip(sidebar.Render(m.sideData(), 34, 50, &m.styles))
}

// osSideModel is a model of the given height (default 50) whose OpenSpec data is snap.
func osSideModel(snap *openspec.Snapshot, h ...int) *Model {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	if len(h) > 0 {
		m.Resize(140, h[0])
	}
	m.os.snap = snap
	return m
}

// blockText is the block at a width, without colours, one line per row.
func blockText(m *Model, w int) string {
	lines, _ := m.osBlock(w)
	return ansi.Strip(strings.Join(lines, "\n")) + "\n"
}

func TestOpenSpecBlockOneChangeGolden(t *testing.T) {
	m := osSideModel(snapOf(ch("add-auth", 3, 12, "in-progress", "d:proposal", "d:specs", "r:design", "b:tasks")))
	golden.RequireEqual(t, []byte(blockText(m, 80)))
}

func TestOpenSpecBlockSeveralChangesGolden(t *testing.T) {
	m := osSideModel(snapOf(
		ch("creampi-1-core", 47, 49, "in-progress", "d:proposal", "d:specs", "d:design", "d:tasks"),
		ch("creampi-2-workflow-panels", 0, 26, "in-progress", "d:proposal", "d:specs", "r:design", "b:tasks"),
		ch("done-thing", 5, 5, "complete", "d:proposal", "d:specs", "d:design", "d:tasks"),
	))
	golden.RequireEqual(t, []byte(blockText(m, 100)))
}

func TestOpenSpecBlockUsesInitialsWhenTheNamesDoNotFit(t *testing.T) {
	m := osSideModel(snapOf(
		ch("creampi-1-core", 47, 49, "in-progress", "d:proposal", "d:specs", "d:design", "d:tasks"),
		ch("creampi-2-workflow-panels", 0, 26, "in-progress", "d:proposal", "d:specs", "r:design", "b:tasks"),
	))
	golden.RequireEqual(t, []byte(blockText(m, 56)))
}

func TestOpenSpecBlockSevenChangesIsFiveLinesWithTheRestCounted(t *testing.T) {
	var cs []openspec.Change
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven"} {
		cs = append(cs, ch(n, 1, 4, "in-progress", "d:proposal", "r:specs"))
	}
	m := osSideModel(snapOf(cs...))
	lines, refs := m.osBlock(100)
	out := ansi.Strip(strings.Join(lines, "\n"))
	if len(lines) != 5 || m.osBlockRows() != 5 {
		t.Fatalf("%d lines, %d rows:\n%s", len(lines), m.osBlockRows(), out)
	}
	if !strings.Contains(lines[0], "7 active") || !strings.Contains(lines[0], "+3 more") {
		t.Fatalf("title %q", ansi.Strip(lines[0]))
	}
	for i, n := range []string{"one", "two", "three", "four"} {
		if !strings.Contains(ansi.Strip(lines[i+1]), n) || refs[i+1] != n {
			t.Fatalf("line %d %q ref %q", i+1, ansi.Strip(lines[i+1]), refs[i+1])
		}
	}
	if strings.Contains(out, "five") || refs[0] != "one" {
		t.Fatalf("title opens the first change, later ones are not listed:\n%s\n%v", out, refs)
	}
}

func TestOpenSpecBlockIsOneLineInAShortTerminal(t *testing.T) {
	m := osSideModel(snapOf(ch("newest", 4, 9, "in-progress", "d:proposal"), ch("older", 1, 2, "in-progress")), 24)
	lines, _ := m.osBlock(100)
	got := ansi.Strip(strings.Join(lines, "\n"))
	if len(lines) != 1 || m.osBlockRows() != 1 || !strings.Contains(got, "2 active") || !strings.Contains(got, "newest") || !strings.Contains(got, "4/9") {
		t.Fatalf("%d rows: %q", m.osBlockRows(), got)
	}
	m = osSideModel(snapOf(ch("only", 1, 2, "in-progress")), 24)
	if got := blockText(m, 100); strings.Contains(got, "active") || !strings.Contains(got, "only 1/2") {
		t.Fatalf("%q", got)
	}
}

func TestOpenSpecBlockStaleKeepsTheListAndSaysSo(t *testing.T) {
	s := snapOf(ch("a", 1, 2, "in-progress"), ch("b", 0, 3, "in-progress"))
	s.Stale, s.Err = true, "openspec list timed out after 10s"
	m := osSideModel(s)
	first, _, _ := strings.Cut(blockText(m, 100), "\n")
	if !strings.Contains(first, "stale") || !strings.Contains(blockText(m, 100), "b") {
		t.Fatalf("\n%s", blockText(m, 100))
	}
	m = osSideModel(&openspec.Snapshot{Root: "/r", Changes: []openspec.Change{ch("one", 1, 2, "in-progress")}, Stale: true}, 24)
	if !strings.Contains(blockText(m, 100), "stale") {
		t.Fatalf("short form: %q", blockText(m, 100))
	}
}

func TestOpenSpecBlockMissingCLIIsOneWarningLine(t *testing.T) {
	m := osSideModel(&openspec.Snapshot{Root: "/r", Missing: true, Err: "openspec CLI not found"})
	golden.RequireEqual(t, []byte(blockText(m, 100)))
	if m.osBlockRows() != 1 {
		t.Fatalf("rows %d", m.osBlockRows())
	}
}

func TestOpenSpecBlockFirstRefreshFailingShowsTheError(t *testing.T) {
	m := osSideModel(&openspec.Snapshot{Root: "/r", Err: "openspec list timed out after 10s"})
	if got := blockText(m, 100); m.osBlockRows() != 1 || !strings.Contains(got, "timed out") {
		t.Fatalf("rows %d %q", m.osBlockRows(), got)
	}
}

func TestOpenSpecBlockAbsentWithoutARootOrWithoutChanges(t *testing.T) {
	for _, s := range []*openspec.Snapshot{nil, {None: true}, {Root: "/r"}} {
		m := osSideModel(s)
		if m.osBlockRows() != 0 {
			t.Fatalf("%d rows for %+v", m.osBlockRows(), s)
		}
		if lines, _ := m.osBlock(100); len(lines) != 0 {
			t.Fatalf("lines for %+v: %q", s, lines)
		}
	}
}

func TestOpenSpecBlockedChangeGetsTheBlockedIconAndNamesWhatBlocksIt(t *testing.T) {
	m := osSideModel(snapOf(ch("stuck", 0, 0, "in-progress", "d:proposal", "b:specs", "b:tasks"), ch("fine", 1, 2, "in-progress", "d:proposal")))
	got := blockText(m, 120)
	if !strings.Contains(got, "⊘ stuck") || !strings.Contains(got, "(blocked: specs, tasks)") {
		t.Fatalf("\n%s", got)
	}
}

func TestOpenSpecIsNotInTheSidebarOrTheDetailsPanel(t *testing.T) {
	m := osSideModel(snapOf(ch("a", 1, 4, "in-progress"), ch("b", 2, 2, "complete")))
	if strings.Contains(sideText(m), "OpenSpec") || strings.Contains(sideText(m), "a  1/4") {
		t.Fatalf("sidebar:\n%s", sideText(m))
	}
	m.Resize(90, 30)
	m.detailsOpen = true
	if out := ansi.Strip(m.detailsRegion(image.Rect(0, 0, 80, 20))); strings.Contains(out, "OpenSpec") {
		t.Fatalf("details:\n%s", out)
	}
	for _, e := range sidebar.Flat(m.sideData()) {
		if strings.HasPrefix(e.Ref, "openspec:") {
			t.Fatalf("selectable OpenSpec entry %+v", e)
		}
	}
}

func TestOpenSpecBlockSitsAboveThePromptAndCostsTheChatExactlyItsRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		snap *openspec.Snapshot
		rows int
	}{
		{"one", snapOf(ch("a", 1, 4, "in-progress", "d:proposal")), 3},
		{"three", snapOf(ch("a", 1, 4, "in-progress"), ch("b", 2, 2, "complete"), ch("c", 0, 1, "in-progress")), 4},
	} {
		for _, side := range []bool{true, false} {
			m := newModel(&fakeBackend{})
			m.Resize(140, 50)
			m.list.Append(chat.NewUser("u0", "hello"))
			m.sidebarShown = side
			bare := m.Layout()
			m.os.snap = tc.snap
			l := m.Layout()
			if l.Above.Dy() != tc.rows || l.Chat.Dy() != bare.Chat.Dy()-tc.rows || l.Above.Max.Y != l.Editor.Min.Y {
				t.Fatalf("%s sidebar=%v: above %v chat %d (was %d) editor %v", tc.name, side, l.Above, l.Chat.Dy(), bare.Chat.Dy(), l.Editor)
			}
			lines := strings.Split(screen(m), "\n")
			title := ansi.Strip(lines[l.Above.Min.Y])
			if !strings.Contains(title, "a") || !strings.Contains(ansi.Strip(lines[l.Editor.Min.Y]), "╭") {
				t.Fatalf("%s: the block starts at the top of the area above the prompt:\n%s", tc.name, strings.Join(lines, "\n"))
			}
		}
	}
}

func TestOpenSpecBlockShowsOnTheStartScreenToo(t *testing.T) {
	m := landingModel(140, 50)
	m.os.snap = snapOf(ch("add-auth", 3, 12, "in-progress", "d:proposal", "r:specs"))
	l := m.Layout()
	if l.Above.Dy() != 3 || !strings.Contains(screen(m), "add-auth (spec-driven)") {
		t.Fatalf("above %v\n%s", l.Above, screen(m))
	}
}

// ---- the status extension's own widget is hidden (task 1.3) ----

func TestOpenSpecStatusExtensionWidgetNeverRenders(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	set := func(key string) {
		m.Update(ev("extension_ui_request", `{"id":"w","method":"setWidget","widgetKey":"`+key+`","widgetLines":["OPENSPEC-LINE-1","OPENSPEC-LINE-2"],"widgetPlacement":"aboveEditor"}`))
	}
	set("openspec")
	if !strings.Contains(screen(m), "OPENSPEC-LINE-1") {
		t.Fatal("with the panel off, the extension's own widget is the only OpenSpec display and must render")
	}
	m.Update(ev("extension_ui_request", `{"id":"w","method":"setWidget","widgetKey":"openspec","widgetLines":null}`))
	m.SetOpenSpec(openspec.New())
	set("openspec")
	if strings.Contains(screen(m), "OPENSPEC-LINE") || len(m.widgets) != 0 {
		t.Fatalf("widget rendered with the panel on:\n%s", screen(m))
	}
	set("some-other-widget")
	if !strings.Contains(screen(m), "OPENSPEC-LINE-1") { // the other widget uses the same text
		t.Fatal("other extensions' widgets must still render")
	}
}

// ---- change dialog (task 1.4) ----

// dlgModel is a model with changes whose tasks.md files exist on disk.
func dlgModel(t *testing.T, verify bool, names ...string) *Model {
	t.Helper()
	root := t.TempDir()
	var cs []openspec.Change
	for i, n := range names {
		dir := filepath.Join(root, "openspec", "changes", n)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		tasks := "## 1. First group (spec: a)\n- [x] 1.1 a\n- [ ] 1.2 b\n\n## 2. Second group\n- [ ] 2.1 c\n"
		if err := os.WriteFile(filepath.Join(dir, "tasks.md"), []byte(tasks), 0o600); err != nil {
			t.Fatal(err)
		}
		c := ch(n, 1, 3, "in-progress", "d:proposal", "d:specs", "r:design", "b:tasks")
		c.ChangeRoot = dir
		if i == 1 {
			c.Schema = "custom-flow"
		}
		cs = append(cs, c)
	}
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.cwd = root
	m.home = filepath.Dir(root)                // the folder shows as ~/001, wherever this machine keeps its temp folders
	m.list.Append(chat.NewUser("u0", "hello")) // a session with a message: no landing screen behind the dialog
	m.os.snap = &openspec.Snapshot{Root: root, Changes: cs, Taken: time.Now()}
	if verify {
		m.commands = append(m.commands, pi.Command{Name: "skill:openspec-verify-change", Source: "skill"})
	}
	return m
}

func openDlg(t *testing.T, m *Model, sel string) {
	t.Helper()
	run(m, m.openOpenSpec(sel))
}

func TestOpenSpecDialogGolden(t *testing.T) {
	m := dlgModel(t, true, "add-auth", "fix-billing")
	openDlg(t, m, "")
	golden.RequireEqual(t, []byte(screen(m)))
}

func TestOpenSpecDialogPreviewFollowsTheCursor(t *testing.T) {
	m := dlgModel(t, false, "add-auth", "fix-billing")
	openDlg(t, m, "")
	if s := screen(m); !strings.Contains(s, "add-auth · spec-driven") || !strings.Contains(s, "First group (spec: a)  1/2") || !strings.Contains(s, "Second group  0/1") {
		t.Fatalf("\n%s", s)
	}
	pressRun(m, "down")
	if s := screen(m); !strings.Contains(s, "fix-billing · custom-flow") || strings.Contains(s, "add-auth · spec-driven") {
		t.Fatalf("\n%s", s)
	}
}

func TestOpenSpecDialogHelpHidesVerifyWithoutTheSkill(t *testing.T) {
	m := dlgModel(t, false, "a")
	openDlg(t, m, "")
	if strings.Contains(screen(m), "verify") {
		t.Fatalf("verify offered without the skill:\n%s", screen(m))
	}
	m2 := dlgModel(t, true, "a")
	openDlg(t, m2, "")
	if !strings.Contains(screen(m2), "v verify") {
		t.Fatalf("verify missing with the skill:\n%s", screen(m2))
	}
}

func TestOpenSpecActionsFillTheEditor(t *testing.T) {
	cases := []struct{ key, want string }{
		{"a", "/opsx-apply add-auth"},
		{"enter", "/opsx-apply add-auth"},
		{"e", "/opsx-explore add-auth"},
		{"c", "/opsx-archive add-auth"},
		{"v", "/opsx-verify add-auth"},
		{"p", "/opsx-propose "},
	}
	for _, c := range cases {
		m := dlgModel(t, true, "add-auth", "fix-billing")
		openDlg(t, m, "add-auth")
		pressRun(m, c.key)
		if m.ed.Value() != c.want || m.dialogs.Len() != 0 || m.focus != keys.Editor {
			t.Errorf("%s: editor %q dialogs %d focus %v", c.key, m.ed.Value(), m.dialogs.Len(), m.focus)
		}
	}
}

func TestOpenSpecActionUsesTheHighlightedChange(t *testing.T) {
	m := dlgModel(t, false, "add-auth", "fix-billing")
	openDlg(t, m, "")
	pressRun(m, "down")
	pressRun(m, "a")
	if m.ed.Value() != "/opsx-apply fix-billing" {
		t.Fatal(m.ed.Value())
	}
}

func TestOpenSpecVerifyKeyDoesNothingWithoutTheSkill(t *testing.T) {
	m := dlgModel(t, false, "add-auth")
	openDlg(t, m, "")
	pressRun(m, "v")
	if m.ed.Value() != "" || m.dialogs.Len() != 1 || !strings.Contains(m.toast, "verify skill") {
		t.Fatalf("editor %q dialogs %d toast %q", m.ed.Value(), m.dialogs.Len(), m.toast)
	}
}

func TestOpenSpecProposeWorksWithNoChanges(t *testing.T) {
	m := dlgModel(t, false)
	openDlg(t, m, "")
	if !strings.Contains(screen(m), "no active changes") {
		t.Fatal(screen(m))
	}
	pressRun(m, "a")
	if m.ed.Value() != "" {
		t.Fatalf("apply with no change put %q in the editor", m.ed.Value())
	}
	pressRun(m, "p")
	if m.ed.Value() != "/opsx-propose " {
		t.Fatal(m.ed.Value())
	}
}

func TestOpenSpecEscClosesAndKeepsTheDraft(t *testing.T) {
	m := dlgModel(t, false, "a")
	typeText(m, "my draft")
	openDlg(t, m, "")
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 || m.ed.Value() != "my draft" {
		t.Fatalf("dialogs %d editor %q", m.dialogs.Len(), m.ed.Value())
	}
}

func TestOpenSpecClickOnAChangeLineOpensTheDialogOnThatChange(t *testing.T) {
	m := dlgModel(t, false, "add-auth", "fix-billing")
	l := m.Layout()
	if l.Above.Dy() != 3 { // title and two changes
		t.Fatalf("above %v", l.Above)
	}
	for _, tc := range []struct {
		row    int
		cursor int
	}{{1, 0}, {2, 1}, {0, 0}} { // the title line opens the first change
		m.dialogs, m.picker = dialog.Stack{}, ""
		_, cmd := m.Update(tea.MouseClickMsg(tea.Mouse{X: 5, Y: l.Above.Min.Y + tc.row, Button: tea.MouseLeft}))
		run(m, cmd)
		top := m.dialogs.Top()
		if top == nil || m.picker != "openspec" || top.Cursor != tc.cursor {
			t.Fatalf("row %d: picker %q top %+v", tc.row, m.picker, top)
		}
	}
}

func TestOpenSpecKeyboardWayInIsThePalette(t *testing.T) {
	m := dlgModel(t, false, "add-auth")
	m.setFocus(keys.Sidebar)
	m.sideSel = 0
	pressRun(m, "enter")
	if m.picker == "openspec" {
		t.Fatal("the sidebar no longer opens the dialog")
	}
}

func TestOpenSpecDialogFromThePalette(t *testing.T) {
	m := dlgModel(t, false, "a")
	m.openPalette()
	searchText(m, "OpenSpec")
	pressRun(m, "enter")
	if m.picker != "openspec" {
		t.Fatalf("picker %q", m.picker)
	}
}

func TestOpenSpecDialogWithoutARootSaysSo(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	run(m, m.openOpenSpec(""))
	if m.dialogs.Len() != 0 || !strings.Contains(m.toast, "no OpenSpec") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestOpenSpecDialogShowsStaleAndNewDataArrivesWhileOpen(t *testing.T) {
	m := dlgModel(t, false, "a")
	m.os.snap.Stale, m.os.snap.Err = true, "timed out"
	openDlg(t, m, "")
	if !strings.Contains(screen(m), "stale: timed out") {
		t.Fatal(screen(m))
	}
	// a refresh lands while the dialog is open: the list updates in place
	m.os.snap = &openspec.Snapshot{Root: m.os.snap.Root, Changes: append(m.os.snap.Changes, ch("zzz-new", 0, 2, "in-progress"))}
	m.os.sched = openspec.NewScheduler()
	m.os.client = openspec.New()
	_, cmd := m.Update(osDoneMsg{snap: m.os.snap, dir: m.cwd})
	run(m, cmd)
	if !strings.Contains(screen(m), "zzz-new") {
		t.Fatal(screen(m))
	}
}
