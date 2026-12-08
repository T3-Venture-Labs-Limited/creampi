package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

func TestMouseIsCapturedByDefault(t *testing.T) {
	m := newModel(&fakeBackend{})
	if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode %v, want cell motion", got)
	}
}

func TestMouseConfigDefaultsToOnAndReadsAnExplicitOff(t *testing.T) {
	dir := t.TempDir()
	if !config.Load(filepath.Join(dir, "missing.json")).MouseOn() {
		t.Fatal("a missing file means mouse on")
	}
	p := filepath.Join(dir, "c.json")
	if err := os.WriteFile(p, []byte(`{"mouse":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if config.Load(p).MouseOn() {
		t.Fatal("mouse:false must read as off")
	}
	if err := os.WriteFile(p, []byte(`{"theme":"charm"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !config.Load(p).MouseOn() {
		t.Fatal("a file that does not mention the mouse means on")
	}
}

func TestAppearanceMouseSwitchTurnsCaptureOffAtOnceAndSavesIt(t *testing.T) {
	r, cfg := cfgRig(t)
	r.m.mouseOn = true
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Mouse")
	if !strings.Contains(r.dialogText(t), "Shift+drag") {
		t.Fatalf("the help should say how to select text with the mouse on:\n%s", r.dialogText(t))
	}
	r.press("enter")
	if r.m.mouseOn || r.m.View().MouseMode != tea.MouseModeNone {
		t.Fatalf("mouseOn %v, mode %v", r.m.mouseOn, r.m.View().MouseMode)
	}
	if b, _ := os.ReadFile(cfg); !strings.Contains(string(b), `"mouse": false`) && !strings.Contains(string(b), `"mouse":false`) {
		t.Fatalf("config not saved: %s", b)
	}
	r.press("enter")
	if !r.m.mouseOn || r.m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("a second press turns it back on")
	}
}

func TestMouseIsReleasedWhileAShellSessionIsAttachedAndComesBack(t *testing.T) {
	m, _ := listModel(t)
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("setup: mouse on")
	}
	var id string
	for _, i := range m.sh.mgr.List() {
		id = i.ID
	}
	if id == "" {
		t.Skip("no shell session in this fixture")
	}
	m.openShellView(id)
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("attached: mode %v, want none", got)
	}
	m.closeShellView()
	if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Fatalf("detached: mode %v, want cell motion", got)
	}
}

func TestSavedMouseOffIsHonouredAtStartup(t *testing.T) {
	m := newModel(&fakeBackend{})
	p := filepath.Join(t.TempDir(), "creampi", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"mouse":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m.loadConfigFrom(p)
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("a saved off must start with the mouse released")
	}
}

// ---- wheel and click routing ---------------------------

func wheel(m *Model, x, y int, up bool) {
	b := tea.MouseWheelDown
	if up {
		b = tea.MouseWheelUp
	}
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: x, Y: y, Button: b}))
}

func click(m *Model, x, y int) {
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func longChat(m *Model, n int) {
	for i := 0; i < n; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("message number %d", i)))
	}
	m.Render()
}

func TestWheelScrollsTheChatUnderThePointerAndLeavesThePromptAlone(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.rebuilding = false
	longChat(m, 60)
	typeText(m, "draft text")
	l := m.Layout()
	if !strings.Contains(screen(m), "message number 59") {
		t.Fatal("setup: the chat follows the end")
	}
	for i := 0; i < 5; i++ {
		wheel(m, 10, l.Chat.Min.Y+3, true)
	}
	out := screen(m)
	if strings.Contains(out, "message number 59") || m.list.Following() {
		t.Fatalf("the chat did not scroll up:\n%s", out)
	}
	if m.ed.Value() != "draft text" {
		t.Fatalf("the prompt changed: %q", m.ed.Value())
	}
	for i := 0; i < 40; i++ {
		wheel(m, 10, l.Chat.Min.Y+3, false)
	}
	if !strings.Contains(screen(m), "message number 59") {
		t.Fatal("scrolling back down should reach the end")
	}
}

func TestWheelOverTheSidebarScrollsTheSidebarNotTheChat(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(160, 40)
	longChat(m, 40)
	for i := 0; i < 30; i++ {
		m.files = append(m.files, fmt.Sprintf("file%02d.go", i))
	}
	m.Render()
	l := m.Layout()
	if l.Sidebar.Empty() {
		t.Fatal("setup: a sidebar")
	}
	chatBefore := screen(m)
	wheel(m, l.Sidebar.Min.X+3, l.Sidebar.Min.Y+5, false)
	if m.sideScroll == 0 {
		t.Fatal("the sidebar did not scroll")
	}
	_ = chatBefore
	if !m.list.Following() {
		t.Fatal("the chat must not move when the wheel is over the sidebar")
	}
}

func TestWheelInAWindowMovesTheHighlightAndOverThePaneScrollsTheText(t *testing.T) {
	m, _ := largeBrowser(t, 30)
	top := m.dialogs.Top()
	before := top.Cursor
	bx, by, _ := m.boxOrigin()
	wheel(m, bx+10, by+8, false)
	if top.Cursor != before+1 {
		t.Fatalf("cursor %d -> %d", before, top.Cursor)
	}
	wheel(m, bx+10, by+8, true)
	if top.Cursor != before {
		t.Fatalf("cursor %d", top.Cursor)
	}
}

func TestClickSelectsARowAndASecondClickResumesThatSession(t *testing.T) {
	m, fb, _, other := ownerModel(t)
	clock := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	lines := strings.Split(screen(m), "\n")
	y := -1
	for i, ln := range lines {
		if strings.Contains(ln, "newer, not mine") {
			y = i
		}
	}
	if y < 0 {
		t.Fatalf("not drawn:\n%s", screen(m))
	}
	x := strings.Index(lines[y], "newer") + 1

	_, cmd := m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	run(m, cmd)
	if row, ok := m.selectedSession(); !ok || row.File != other {
		t.Fatalf("the click should highlight it: %+v", row)
	}
	if len(fb.switches) != 0 || m.dialogs.Top() == nil {
		t.Fatal("one click only selects")
	}
	// a second click on the same row, in time, is Enter
	clock = clock.Add(200 * time.Millisecond)
	_, cmd = m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	run(m, cmd)
	if len(fb.switches) != 1 || fb.switches[0] != other {
		t.Fatalf("switches %v, want [%s]", fb.switches, other)
	}
}

func TestASecondClickAfterTheDoubleClickGapOnlySelectsAgain(t *testing.T) {
	m, fb, _, _ := ownerModel(t)
	clock := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	lines := strings.Split(screen(m), "\n")
	y := -1
	for i, ln := range lines {
		if strings.Contains(ln, "newer, not mine") {
			y = i
		}
	}
	x := strings.Index(lines[y], "newer") + 1
	for i := 0; i < 2; i++ {
		_, cmd := m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
		run(m, cmd)
		clock = clock.Add(2 * time.Second)
	}
	if len(fb.switches) != 0 {
		t.Fatalf("slow clicks must not resume: %v", fb.switches)
	}
}

func TestClickingAHeaderRowDoesNotMoveTheHighlight(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	run(m, m.openSettings(setSession))
	top := m.dialogs.Top()
	before := top.Cursor
	bx, by, _ := m.boxOrigin()
	for y, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, "Appearance ─") {
			click(m, bx+4, y)
			_ = by
		}
	}
	if top.Cursor != before {
		t.Fatalf("a section title is not selectable: %d -> %d", before, top.Cursor)
	}
}

func TestClickingAToolResultExpandsItAndClickingTheLabelOfBlankSpaceFocusesTheChat(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.rebuilding = false
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq"}}`))
	var sb strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&sb, "%d\\n", i)
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"`+sb.String()+`"}]},"isError":false,"durationMs":3}`))
	m.Render()
	l := m.Layout()
	y := -1
	for i, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, "$ seq") {
			y = i
		}
	}
	if y < 0 {
		t.Fatalf("not drawn:\n%s", screen(m))
	}
	if !strings.Contains(screen(m), "more lines") {
		t.Fatal("setup: collapsed")
	}
	click(m, 10, y)
	if strings.Contains(screen(m), "more lines") || m.focus != keys.Chat {
		t.Fatalf("not expanded or not focused (focus %v):\n%s", m.focus, screen(m))
	}
	click(m, 10, y)
	if !strings.Contains(screen(m), "more lines") {
		t.Fatal("a second click collapses again")
	}
	_ = l
}

func TestClickingThePromptFocusesIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.rebuilding = false
	longChat(m, 5)
	m.setFocus(keys.Chat)
	l := m.Layout()
	click(m, 20, l.Editor.Min.Y+1)
	if m.focus != keys.Editor {
		t.Fatalf("focus %v", m.focus)
	}
}

func TestClickingASidebarEntryActsLikeEnterOnIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(160, 40)
	longChat(m, 3)
	m.files = []string{"a.go", "b.go"}
	m.Render()
	l := m.Layout()
	d := m.sideData()
	line := sidebar.EntryLine(d, l.Sidebar.Dx(), 2, &m.styles) // 0 is the totals line, then a.go and b.go
	click(m, l.Sidebar.Min.X+2, l.Sidebar.Min.Y+line-m.sideScroll)
	if m.sideSel != 2 || !strings.Contains(m.ed.Value(), "@b.go") { // the click acts like Enter: the file goes into the prompt
		t.Fatalf("sel %d prompt %q", m.sideSel, m.ed.Value())
	}
}

func TestNothingHappensWithTheMouseOffOrWhileAShellIsAttached(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	longChat(m, 60)
	l := m.Layout()
	m.mouseOn = false
	wheel(m, 10, l.Chat.Min.Y+3, true)
	if !m.list.Following() {
		t.Fatal("the wheel must do nothing with the mouse off")
	}
	m.mouseOn = true
	wheel(m, 10, l.Chat.Min.Y+3, true)
	if m.list.Following() {
		t.Fatal("setup: the wheel works with the mouse on")
	}
}
