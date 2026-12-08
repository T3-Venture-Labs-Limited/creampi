package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"encoding/json"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

func runningSnap(n int) subagents.Snapshot {
	var children []subagents.Node
	for i := 0; i < n; i++ {
		children = append(children, subagents.Node{ID: string(rune('a' + i)), Label: string(rune('a'+i)) + " agent", State: "running",
			Started: time.UnixMilli(1000)})
	}
	return subagents.Snapshot{Runs: []subagents.Node{{ID: "run-1", Label: "workflow", State: "running", Children: children}}}
}

func TestSubBlockRowsMatchWhatIsDrawn(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.subs.snap = runningSnap(3)
	for _, size := range [][2]int{{100, 30}, {60, 15}} {
		m.Resize(size[0], size[1])
		got := ansi.Strip(strings.Join(m.subBlock(size[0]), "\n"))
		if rows := len(m.subBlock(size[0])); rows != m.subBlockRows() {
			t.Fatalf("%v: drew %d, reserved %d", size, rows, m.subBlockRows())
		}
		for _, ln := range strings.Split(got, "\n") {
			if len([]rune(ln)) > size[0] {
				t.Fatalf("%v: row wider than %d: %q", size, size[0], ln)
			}
		}
		if !strings.Contains(got, "running") {
			t.Fatalf("%v: no header:\n%s", size, got)
		}
	}
	m.subs.snap = subagents.Snapshot{}
	if m.subBlockRows() != 0 || len(m.subBlock(100)) != 0 {
		t.Fatal("an idle session still shows the block")
	}
}

func TestSubBlockGoldens(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.subs.snap = runningSnap(4)
	var b strings.Builder
	for _, size := range [][2]int{{100, 30}, {60, 15}} {
		m.Resize(size[0], size[1])
		b.WriteString(ansi.Strip(strings.Join(m.subBlock(size[0]), "\n")))
		b.WriteString("\n")
	}
	golden.RequireEqual(t, []byte(b.String()))
}

func TestSubBlockShrinksWhenBothBlocksShow(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.Resize(60, 15)
	m.subs.snap = runningSnap(4)
	m.os.snap = &openspec.Snapshot{Root: "/r", Changes: []openspec.Change{{Name: "creampi-10", Status: "in-progress", Total: 4, Done: 2}}}
	l := m.Layout()
	screen := m.Render()
	if strings.Count(screen, "\n")+1 != 15 {
		t.Fatalf("screen has %d rows, want 15", strings.Count(screen, "\n")+1)
	}
	for _, ln := range strings.Split(ansi.Strip(screen), "\n") {
		if len([]rune(ln)) > 60 {
			t.Fatalf("row wider than 60: %q", ln)
		}
	}
	if l.Chat.Dy() < 3 {
		t.Fatalf("chat has %d rows", l.Chat.Dy())
	}
}

func TestSubBlockOpensTheFleetAndStaysCompactOnScreen(t *testing.T) {
	m := newModel(&fakeBackend{subCtl: true})
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.subs.snap = runningSnap(2)
	m.Resize(100, 30)

	// a running foreground row is on screen: the block is one line
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("toolcall_start", `,"contentIndex":0,"id":"c","toolName":"subagent"`))
	m.Update(upd("toolcall_end", `,"contentIndex":0,"toolCall":{"type":"toolCall","id":"c","name":"subagent","arguments":{"agent":"reviewer","task":"review"}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"toolCall","id":"c","name":"subagent","arguments":{"agent":"reviewer","task":"review"}}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"subagent","args":{"agent":"reviewer","task":"review"}}`))
	_ = m.Render() // sizes the list to the chat view
	if !m.subRowOnScreen() {
		var names []string
		for _, it := range m.list.Items() {
			names = append(names, fmt.Sprintf("%T", it))
		}
		t.Fatalf("row not visible (height %d, items %v)", m.list.Height(), names)
	}
	if rows := m.subBlockRows(); rows != 1 {
		t.Fatalf("foreground row on screen: block took %d rows, want 1", rows)
	}

	// a background run with the row gone: full cards
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"subagent","result":{"content":[{"type":"text","text":"done"}]}}`))
	if m.subBlockRows() < 2 {
		t.Fatal("a background run got no cards")
	}

	// no run: nothing, and no blank row
	m.subs.snap = subagents.Snapshot{}
	if m.subBlockRows() != 0 {
		t.Fatal("no run still reserves rows")
	}

	// a click on the block opens the fleet
	m.subs.snap = runningSnap(1)
	l := m.Layout()
	m.onMouse(tea.MouseClickMsg(tea.Mouse{X: l.Above.Min.X + 2, Y: l.Above.Min.Y + m.osBlockRows(), Button: tea.MouseLeft}))
	if !m.fleetOpen() {
		t.Fatal("clicking the block did not open the fleet")
	}
}

func dragSelect(m *Model, x1, y1, x2, y2 int) tea.Cmd {
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x1, Y: y1, Button: tea.MouseLeft}))
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: x2, Y: y2, Button: tea.MouseLeft}))
	_, cmd := m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x2, Y: y2, Button: tea.MouseLeft}))
	return cmd
}

func TestDragSelectsAndCopies(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewAssistant("m", "alpha beta gamma"))
	m.Resize(100, 30)
	_ = m.Render()
	var copied string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
	}
	l := m.Layout()
	if cmd := dragSelect(m, l.Chat.Min.X+2, l.Chat.Min.Y, l.Chat.Min.X+8, l.Chat.Min.Y); cmd != nil {
		m.Update(cmd())
	}
	if copied == "" {
		t.Fatalf("a drag copied nothing (toast %q, text %q)", m.toast, m.list.SelectedText())
	}
	if !strings.Contains(m.toast, "copied") {
		t.Fatalf("toast %q", m.toast)
	}
	if !m.list.HasMouseSelection() {
		t.Fatal("no highlight after the drag")
	}
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.list.HasMouseSelection() {
		t.Fatal("a key did not clear the highlight")
	}
}

func TestClickStillExpandsAToolRow(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16"}]},"isError":false}`))
	m.Resize(100, 30)
	_ = m.Render()
	l := m.Layout()
	m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Chat.Min.X + 4, Y: l.Chat.Min.Y, Button: tea.MouseLeft}))
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: l.Chat.Min.X + 4, Y: l.Chat.Min.Y, Button: tea.MouseLeft}))
	if strings.Contains(screen(m), "more lines") {
		t.Fatal("a click without movement did not expand the tool row")
	}
}

func TestDragOutsideTheChatSelectsNothing(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewAssistant("m", "alpha beta"))
	m.Resize(100, 30)
	_ = m.Render()
	dragSelect(m, 0, 0, 5, 0) // the sidebar, not the chat
	if m.list.HasMouseSelection() {
		t.Fatal("a drag outside the chat selected text")
	}
}

func TestDragWithTheMouseOffDoesNothing(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewAssistant("m", "alpha beta"))
	m.mouseOn = false
	m.Resize(100, 30)
	_ = m.Render()
	l := m.Layout()
	dragSelect(m, l.Chat.Min.X, l.Chat.Min.Y, l.Chat.Min.X+6, l.Chat.Min.Y)
	if m.list.HasMouseSelection() {
		t.Fatal("a drag with the mouse off selected text")
	}
}

func TestDoubleClickSelectsAWordAndTripleALine(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewAssistant("m", "alpha beta gamma"))
	m.Resize(100, 30)
	_ = m.Render()
	var copied []string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = append(copied, in); return nil },
	}
	l := m.Layout()
	x, y := l.Chat.Min.X+8, l.Chat.Min.Y
	click := func() {
		if cmd := dragSelect(m, x, y, x, y); cmd != nil {
			m.Update(cmd())
		}
	}
	click()
	click()
	if len(copied) == 0 || copied[len(copied)-1] != "beta" {
		t.Fatalf("double click copied %q", copied)
	}
	click()
	if copied[len(copied)-1] != "alpha beta gamma" {
		t.Fatalf("triple click copied %q", copied)
	}
}

func TestEdgeScrollExtendsTheSelection(t *testing.T) {
	m := newModel(&fakeBackend{})
	for i := 0; i < 40; i++ {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("m%d", i), fmt.Sprintf("line %d of the transcript", i)))
	}
	m.Resize(80, 20)
	_ = m.Render()
	var copied string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
	}
	l := m.Layout()
	m.list.ScrollToTop()
	yy := l.Chat.Min.Y
	m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Chat.Min.X + 4, Y: yy, Button: tea.MouseLeft}))
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: l.Chat.Min.X + 8, Y: yy, Button: tea.MouseLeft}))
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: l.Chat.Min.X + 4, Y: l.Chat.Max.Y + 1, Button: tea.MouseLeft}))
	before := m.list.SelectedText()
	if before == "" {
		t.Fatalf("drag did not select (selecting=%v anchor=%v)", m.press.selecting, m.press.anchor)
	}
	for i := 0; i < 5; i++ {
		m.Update(frameMsg{gen: m.clockGen})
	}
	after := m.list.SelectedText()
	if len(after) <= len(before) {
		t.Fatalf("edge scroll did not extend the selection:\n before %q\n after %q", before, after)
	}
	if cmd := dragSelect(m, l.Chat.Min.X+2, l.Chat.Max.Y+1, l.Chat.Min.X+2, l.Chat.Max.Y+1); false {
		_ = cmd
	}
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: l.Chat.Min.X + 2, Y: l.Chat.Max.Y + 1, Button: tea.MouseLeft}))
	for i := 0; i < 3; i++ {
		m.Update(frameMsg{})
	}
	if got := m.list.SelectedText(); got != after {
		t.Fatal("releasing did not stop the scrolling")
	}
	if !strings.Contains(copied, "") {
		t.Log(copied)
	}
}

func TestDraggingOverAToolRowDoesNotExpandIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16"}]},"isError":false}`))
	m.Resize(100, 30)
	_ = m.Render()
	l := m.Layout()
	dragSelect(m, l.Chat.Min.X+4, l.Chat.Min.Y, l.Chat.Min.X+12, l.Chat.Min.Y)
	if !strings.Contains(screen(m), "more lines") {
		t.Fatal("a drag expanded the tool row")
	}
	if strings.Contains(screen(m), "▎") {
		t.Fatal("a drag marked a message")
	}
}

func TestCrashNoticeShowsOnlyTheLastStderrLines(t *testing.T) {
	m := newModel(&fakeBackend{})
	var lines []string
	for i := 0; i < 60; i++ {
		lines = append(lines, fmt.Sprintf("stderr line %02d", i))
	}
	m.Update(CrashMsg{Err: errors.New("signal: illegal instruction"), Stderr: lines})
	out := screen(m)
	if !strings.Contains(out, "stderr line 59") || strings.Contains(out, "stderr line 00") {
		t.Fatalf("the notice should end at the last line and not start at the first:\n%s", out)
	}
}

// A restart can warn (the session's folder was gone and Pi restarted on a copy
// elsewhere). The warning is kept in the notifications and the history comes back.
func TestRestartKeepsTheNoticeItAnnounced(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_messages" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"text","text":"hello there"}]}]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)
	m.Update(CrashMsg{Err: errors.New("signal: killed")})
	m.Update(NoticeMsg{Level: "warning", Text: "The session's folder /gone no longer exists, so Pi restarted on a copy of the session in /repo."})
	_, cmd := m.Update(restartedMsg{})
	run(m, cmd)
	out := screen(m)
	if !announced(m, "no longer exists") || !strings.Contains(out, "hello there") {
		t.Fatalf("the warning or the history is missing after the restart:\n%s", out)
	}
	if m.crash != nil {
		t.Fatal("the crash state was not cleared")
	}
}

// A drag that starts outside the chat (the prompt, the sidebar, a blank corner)
// and moves into it must select nothing and must not crash on release.
func TestDragFromOutsideTheChatIntoItDoesNotPanic(t *testing.T) {
	m := newModel(&fakeBackend{})
	for i := 0; i < 5; i++ {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("m%d", i), fmt.Sprintf("message %d", i)))
	}
	m.Resize(100, 30)
	_ = m.Render()
	l := m.Layout()
	starts := map[string]tea.Mouse{
		"the prompt":  {X: l.Editor.Min.X + 3, Y: l.Editor.Min.Y + 1},
		"the sidebar": {X: l.Sidebar.Min.X + 3, Y: l.Sidebar.Min.Y + 2},
	}
	for name, at := range starts {
		at.Button = tea.MouseLeft
		m.Update(tea.MouseClickMsg(at))
		for _, y := range []int{l.Chat.Max.Y + 1, l.Chat.Max.Y - 1, l.Chat.Min.Y + 1, l.Chat.Min.Y + 2} {
			m.Update(tea.MouseMotionMsg(tea.Mouse{X: l.Chat.Min.X + 6, Y: y, Button: tea.MouseLeft}))
		}
		m.Update(frameMsg{gen: m.clockGen}) // edge scrolling, if any
		_, cmd := m.Update(tea.MouseReleaseMsg(tea.Mouse{X: l.Chat.Min.X + 6, Y: l.Chat.Min.Y + 2, Button: tea.MouseLeft}))
		if cmd != nil {
			m.Update(cmd())
		}
		if m.list.HasMouseSelection() {
			t.Errorf("a drag that began in %s selected chat text", name)
		}
		_ = m.Render()
	}
}

func TestSelectionWithAnOutOfRangeEndIsIgnored(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewAssistant("m", "alpha"))
	m.Resize(100, 30)
	_ = m.Render()
	bad := chat.Cell{Idx: -1}
	ok := chat.Cell{Idx: 0, Line: 0, Col: 3}
	for _, ends := range [][2]chat.Cell{{bad, ok}, {ok, bad}, {chat.Cell{Idx: 99}, ok}, {ok, chat.Cell{Idx: 0, Line: 99}}} {
		a, b := ends[0], ends[1]
		m.list.SetSelection(&a, &b)
		_ = m.list.SelectedText() // must not panic
		_ = m.Render()
	}
}

// liveStatuses are the status files of runningSnap's children, as pi-subagents writes them for a
// workflow: one run folder per child, keyed by the parent run and the child's key.
func liveStatuses() []subagents.Status {
	step := func(agent, name, tool, args, out string, tok int) subagents.Step {
		var s subagents.Step
		s.Agent, s.SessionName, s.Description, s.Model, s.StartedAt = agent, agent+": "+name, "[prompt redacted]", "fake-1", 1000
		if tool != "" {
			s.RecentTools = append(s.RecentTools, struct {
				Tool string `json:"tool"`
				Args string `json:"args"`
			}{tool, args})
		}
		if out != "" {
			s.RecentOutput = []string{out}
		}
		s.Tokens.Total = tok
		return s
	}
	child := func(key string, st subagents.Step) subagents.Status {
		return subagents.Status{RunID: "run-" + key, ParentWorkflow: "run-1", WorkflowKey: key, State: "running", Steps: []subagents.Step{st}}
	}
	return []subagents.Status{
		child("a", step("reviewer", "Review the money design", "edit", "src/lib/money/fees.ts", "", 1600)),
		child("b", step("reviewer", "Review the payouts screens", "", "", "Three screens drafted, one open question", 1100)),
		child("c", step("web-researcher", "Research payout rails", "", "", "", 986)),
	}
}

func TestSubBlockLiveRowsGolden(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.subs.snap = runningSnap(4)
	m.subs.snap.Runs[0].Children[1].State = "attention"
	m.subs.snap.Runs[0].Children[3].State = "queued"
	m.subs.statuses = liveStatuses()
	var b strings.Builder
	for _, size := range [][2]int{{110, 40}, {72, 30}, {44, 30}, {30, 30}} {
		m.Resize(size[0], size[1])
		lines := m.subBlock(size[0])
		for _, ln := range lines {
			if w := ansi.StringWidth(ln); w > size[0] {
				t.Fatalf("%v: row is %d wide: %q", size, w, ansi.Strip(ln))
			}
		}
		fmt.Fprintf(&b, "%d columns\n%s\n\n", size[0], ansi.Strip(strings.Join(lines, "\n")))
	}
	golden.RequireEqual(t, []byte(b.String()))
}

func subText(m *Model) string { return ansi.Strip(strings.Join(m.subBlock(m.w), "\n")) }

func TestTheStatusLineLeavesTheCountsToTheBlock(t *testing.T) {
	m := subModel()
	m.list.Append(chat.NewUser("u", "hi"))
	m.Update(widgetEv(runJSON("a", "running", "") + "," + runJSON("b", "running", `,"activity":{"state":"needs_attention"}`)))
	out := screen(m)
	if !strings.Contains(out, "Subagents · 1 needs attention · 1 running") {
		t.Fatalf("the block's title does not say the counts:\n%s", out)
	}
	if strings.Contains(out, subMark) || strings.Contains(out, "! 1 need attention") {
		t.Fatalf("the status line repeats the block:\n%s", out)
	}
	if rows := m.Layout().Status.Dy(); rows != 0 {
		t.Fatalf("the status line still takes %d row", rows)
	}
}

func TestAChildThatEndsStaysForAMomentWithHowItEnded(t *testing.T) {
	m := newModel(&fakeBackend{})
	now := time.UnixMilli(85000)
	m.now = func() time.Time { return now }
	m.Resize(110, 40)
	m.list.Append(chat.NewUser("u", "hi"))
	m.subs.snap = runningSnap(2)
	m.subs.statuses = liveStatuses()
	m.subNote()

	// "a" ends well inside a run that is still going: the snapshot says so
	m.subs.snap.Runs[0].Children[0].State = "done"
	m.subNote()
	out := subText(m)
	if !strings.Contains(out, "Subagents · 1 running · 1 done") || !strings.Contains(out, "✓ a agent  done") {
		t.Fatalf("a finished child is not shown as done:\n%s", out)
	}
	if strings.Index(out, "b agent") > strings.Index(out, "a agent") {
		t.Fatalf("the one still going comes first:\n%s", out)
	}
	now = now.Add(subHoldDone + time.Second)
	m.subNote()
	if out := subText(m); strings.Contains(out, "a agent") {
		t.Fatalf("a finished child never left:\n%s", out)
	}

	// the whole run leaves the snapshot before anything says how "b" ended: it stays as it was
	m.subs.snap = subagents.Snapshot{}
	m.subNote()
	if out := subText(m); !strings.Contains(out, "b agent") || strings.Contains(out, "failed") {
		t.Fatalf("a child whose end is not known yet:\n%s", out)
	}
	// then its status file says it failed
	sts := liveStatuses()
	sts[1].State = "failed"
	sts[1].Steps[0].RecentOutput = []string{"the tests do not pass"}
	run(m, func() tea.Msg { return subLoadMsg{statuses: sts} })
	out = subText(m)
	if !strings.Contains(out, "Subagents · 1 failed") || !strings.Contains(out, "× b agent  failed · the tests do not pass") {
		t.Fatalf("a failed child:\n%s", out)
	}
	now = now.Add(subHoldDone + time.Second)
	m.subNote()
	if !strings.Contains(subText(m), "× b agent") {
		t.Fatal("a failed child stays longer than one that ended well")
	}
	now = now.Add(subHoldFailed)
	m.subNote()
	if m.subBlockRows() != 0 || m.subWatching() {
		t.Fatalf("the block must go once nothing is left:\n%s", subText(m))
	}
}

func TestAChildWhoseEndNobodyReportsIsNotGuessed(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.Resize(110, 40)
	m.subs.snap = runningSnap(1)
	m.subNote()
	m.subs.snap = subagents.Snapshot{}
	for i := 0; i < 6; i++ {
		m.subNote()
	}
	if m.subBlockRows() != 0 {
		t.Fatalf("a child with no known end is still listed:\n%s", subText(m))
	}
}

func TestAnotherSessionsChildrenDoNotLinger(t *testing.T) {
	be := &fakeBackend{file: "/s/one.jsonl"}
	m := newModel(be)
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.subs.snap = runningSnap(2)
	m.subNote()
	be.file = "/s/two.jsonl" // the user switched session; Pi clears the widget
	m.subWidget(nil)
	if len(m.subs.linger) != 0 || m.subBlockRows() != 0 {
		t.Fatalf("the old session's children are shown in the new one: %+v", m.subs.linger)
	}
}

func TestTheBlockReadsTheStatusFilesWhileARunIsGoing(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", root)
	writeStatus(t, root, "solo", map[string]any{"mode": "single", "state": "running", "startedAt": 1,
		"steps": []map[string]any{{"agent": "worker", "status": "running", "recentTools": []map[string]any{{"tool": "grep", "args": "framer internal/"}},
			"tokens": map[string]any{"total": 2400}}}})
	m := subModel()
	m.list.Append(chat.NewUser("u", "hi"))
	waits := 0
	m.after = func(d time.Duration, f func() tea.Msg) tea.Cmd {
		if _, ok := f().(subTickMsg); ok {
			if d != subPollEvery {
				t.Fatalf("the next read is %v away", d)
			}
			waits++
		}
		return nil
	}
	_, cmd := m.Update(widgetEv(runJSON("solo", "running", "")))
	if !m.subs.polling {
		t.Fatal("a running run did not start a read")
	}
	if _, again := m.Update(widgetEv(runJSON("solo", "running", ""))); again != nil {
		if _, ok := again().(subLoadMsg); ok {
			t.Fatal("a second snapshot started a second read while one is in flight")
		}
	}
	run(m, cmd)
	out := screen(m)
	if !strings.Contains(out, "grep framer internal/") || !strings.Contains(out, "2.4k") {
		t.Fatalf("the block does not show what the status file says:\n%s", out)
	}
	if waits != 1 {
		t.Fatalf("the next read was asked for %d times", waits)
	}
	// the tick reads again
	if cmd := m.subTick(); cmd == nil || !m.subs.polling {
		t.Fatal("the tick did not read again")
	}
	// nothing to watch: the reads stop
	m.subs.polling = false
	m.subs.snap, m.subs.prev, m.subs.linger = subagents.Snapshot{}, nil, nil
	if m.subPoll() != nil || m.subLoaded(subLoadMsg{}) != nil || m.subs.polling {
		t.Fatal("an idle session keeps reading status files")
	}
}

func TestTheMarkTurnsOnlyWhileAChildRunsInTheBlock(t *testing.T) {
	m := New()
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.Resize(110, 40)
	if m.subAnimating() {
		t.Fatal("an idle block animates")
	}
	m.subs.snap = runningSnap(2)
	if !m.subAnimating() || m.armClock() == nil {
		t.Fatal("a running child does not arm the clock")
	}
	m.clockArmed = false
	m.reduced = true
	if m.subAnimating() {
		t.Fatal("reduced motion still animates the block")
	}
	m.reduced = false
	m.subs.snap.Runs[0].Children[0].State = "queued"
	m.subs.snap.Runs[0].Children[1].State = "attention"
	if m.subAnimating() {
		t.Fatal("nothing turns when no child is running")
	}
}

func TestClickingAChildInTheBlockOpensTheFleetOnIt(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(140, 40)
	r.m.list.Append(chat.NewUser("u", "hi"))
	r.m.subs.polling = false
	run(r.m, r.m.subPoll()) // the block has read the status files, as it does once a second
	l := r.m.Layout()
	if r.m.subBlockRows() != 3 {
		t.Fatalf("the block has %d rows:\n%s", r.m.subBlockRows(), subText(r.m))
	}
	y := l.Above.Min.Y + r.m.osBlockRows() + 2 // the second child's line
	_, cmd := r.m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Above.Min.X + 6, Y: y, Button: tea.MouseLeft}))
	run(r.m, cmd)
	sel, ok := r.m.selectedFleet()
	if !r.m.fleetOpen() || !ok || sel.name != "b reviewer" {
		t.Fatalf("the fleet should open on the child that was clicked: open %v, on %q", r.m.fleetOpen(), sel.name)
	}
	if out := screen(r.m); !strings.Contains(out, "reviewing the diff") {
		t.Fatalf("its transcript is not the one shown:\n%s", out)
	}
}

func TestTheFleetOpensOnTheChildThatNeedsTheUser(t *testing.T) {
	r := newFleetRig(t)
	r.m.subs.snap.Runs[0].Children[1].State = "attention"
	r.open(t)
	if sel, _ := r.m.selectedFleet(); sel.name != "b reviewer" {
		t.Fatalf("opened on %q", sel.name)
	}
}

func TestSubDurAndSubTokFitTheirColumns(t *testing.T) {
	for d, want := range map[time.Duration]string{-time.Second: "0s", 45 * time.Second: "45s", 84 * time.Second: "1m24s",
		59*time.Minute + 59*time.Second: "59m59s", 2*time.Hour + 5*time.Minute: "2h05m", 30 * time.Hour: "30h00m"} {
		if got := subDur(d); got != want || len(got) > subTimeW {
			t.Fatalf("subDur(%v) = %q, want %q", d, got, want)
		}
	}
	for n, want := range map[int]string{986: "986", 1600: "1.6k", 56337: "56.3k", 999_999: "1000.0k", 1_200_000: "1.2M"} {
		if got := subTok(n); got != want {
			t.Fatalf("subTok(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestOpenSpecIsOneLineWhileTheBlockListsChildren(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.now = func() time.Time { return time.UnixMilli(85000) }
	m.Resize(120, 45)
	m.list.Append(chat.NewUser("u", "hi"))
	m.os.snap = &openspec.Snapshot{Root: "/r", Changes: []openspec.Change{{Name: "creampi-21", Status: "in-progress", Total: 4, Done: 2}}}
	if m.osBlockRows() != 3 {
		t.Fatalf("alone, one change takes %d rows", m.osBlockRows())
	}
	m.subs.snap = runningSnap(3)
	if m.osBlockRows() != 1 || m.subBlockRows() != 4 {
		t.Fatalf("OpenSpec %d rows, subagents %d", m.osBlockRows(), m.subBlockRows())
	}
	out := screen(m)
	if !strings.Contains(out, "OpenSpec · creampi-21 2/4") || strings.Contains(out, "Artifacts:") {
		t.Fatalf("OpenSpec is not on one line:\n%s", out)
	}
	l := m.Layout()
	_, cmd := m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Above.Min.X + 4, Y: l.Above.Min.Y, Button: tea.MouseLeft}))
	run(m, cmd)
	if m.picker == "fleet" {
		t.Fatal("a click on the OpenSpec line opened the fleet")
	}
}
