package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

func styles() *theme.Styles { s := theme.Build(theme.Charm()); return &s }

// numbered makes an item with n lines "id.k".
type numbered struct {
	id      string
	n       int
	version int
}

func (n *numbered) ID() string   { return n.id }
func (n *numbered) Version() int { return n.version }
func (n *numbered) Render(_ int, _ *theme.Styles, _ bool) []string {
	out := make([]string, n.n)
	for i := range out {
		out[i] = fmt.Sprintf("%s.%d", n.id, i)
	}
	return out
}

func fill(l *List, items, lines int) {
	for i := 0; i < items; i++ {
		l.Append(&numbered{id: fmt.Sprintf("m%d", i), n: lines})
	}
}

// rows is the view without the selection gutter.
func rows(l *List) []string {
	r := strings.Split(l.View(), "\n")
	for i, ln := range r {
		plain := ansi.Strip(ln)
		plain = ansi.Cut(plain, 0, ansi.StringWidth(plain)-BarWidth) // the scrollbar's column
		r[i] = strings.TrimRight(strings.TrimPrefix(plain, strings.Repeat(" ", Gutter)), " ")
	}
	return r
}

func TestViewIsExactlyHeightAndFollowsBottom(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 20, 3) // each item = 3 lines + gap
	r := rows(l)
	if len(r) != 10 {
		t.Fatalf("%d rows", len(r))
	}
	if r[8] != "m19.2" || r[9] != "" {
		t.Errorf("not pinned to bottom: %q", r)
	}
	if !l.Following() {
		t.Error("should follow")
	}
}

func TestOnlyVisibleItemsAreRenderedAndCached(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	its := make([]Item, 5000)
	for i := range its {
		its[i] = &numbered{id: fmt.Sprintf("m%d", i), n: 3}
	}
	l.Reset(its)
	if l.Renders > 20 {
		t.Fatalf("rendered %d items for a 10-row viewport over 5000 items", l.Renders)
	}
	before := l.Renders
	l.View()
	l.View()
	if l.Renders != before {
		t.Errorf("repeated View re-rendered: %d -> %d", before, l.Renders)
	}
	l.ScrollBy(-2)
	l.View()
	if l.Renders > before+2 {
		t.Errorf("scrolling re-rendered too much: %d -> %d", before, l.Renders)
	}
}

func TestEachAppendedItemRendersOnce(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 100, 3)
	n := l.Renders
	for i := 0; i < 50; i++ {
		l.View()
		l.ScrollBy(-1)
	}
	if l.Renders > n+20 {
		t.Errorf("scrolling re-rendered %d times", l.Renders-n)
	}
}

func TestChangedVersionRerendersOnlyThatItem(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	a := &numbered{id: "a", n: 2}
	b := &numbered{id: "b", n: 2}
	l.Append(a)
	l.Append(b)
	l.View()
	n := l.Renders
	b.n, b.version = 3, 1
	l.Changed()
	l.View()
	if l.Renders != n+1 {
		t.Errorf("renders %d -> %d, want +1", n, l.Renders)
	}
}

func TestWidthChangeDropsCacheHeightDoesNot(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 3, 2)
	l.View()
	n := l.Renders
	l.SetSize(40, 8)
	l.View()
	if l.Renders != n {
		t.Error("height change re-rendered")
	}
	l.SetSize(50, 8)
	l.View()
	if l.Renders == n {
		t.Error("width change must re-render")
	}
}

func TestScrollUpStopsFollowAndShowsNewBelow(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 20, 3)
	l.ScrollBy(-5)
	if l.Following() {
		t.Fatal("scrolling up must stop following")
	}
	top := l.View()
	l.Append(&numbered{id: "new", n: 3})
	if l.View() != top {
		t.Error("view moved while the user is reading")
	}
	if !l.NewBelow() {
		t.Error("expected the new-content hint")
	}
	l.ScrollToBottom()
	if !l.Following() || l.NewBelow() {
		t.Error("G should resume following and clear the hint")
	}
	if r := rows(l); r[8] != "new.2" {
		t.Errorf("bottom after G: %q", r)
	}
}

func TestScrollingDownToTheBottomResumesFollow(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 20, 3)
	l.ScrollBy(-12)
	l.ScrollBy(100)
	if !l.Following() {
		t.Error("reaching the bottom should resume following")
	}
}

func TestScrollBoundaries(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 10, 3)
	l.ScrollBy(-1000)
	if r := rows(l); r[0] != "m0.0" {
		t.Errorf("top: %q", r)
	}
	l.ScrollToTop()
	l.ScrollBy(1)
	if r := rows(l); r[0] != "m0.1" {
		t.Errorf("one down: %q", r)
	}
	short := NewList(styles())
	short.SetSize(40, 10)
	fill(short, 1, 2)
	short.ScrollBy(5)
	if r := rows(short); r[0] != "m0.0" {
		t.Errorf("short content must not scroll: %q", r)
	}
}

func TestPrependKeepsTheViewStill(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 30, 3)
	l.ScrollBy(-20)
	before := l.View()
	l.Prepend(&numbered{id: "old1", n: 3}, &numbered{id: "old0", n: 3})
	if l.View() != before {
		t.Error("prepending history moved the visible area")
	}
}

func TestGoldenUserAccentBar(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 8)
	l.Append(NewUser("u1", "fix the build please, it fails on the second test with a long message"))
	l.Append(NewAssistant("a1", "On it."))
	golden.RequireEqual(t, []byte(ansi.Strip(l.View())))
	if !strings.Contains(l.View(), "\x1b[") {
		t.Error("accent bar should be styled")
	}
	if !strings.HasPrefix(ansi.Strip(strings.Split(l.View(), "\n")[0]), "  │ fix the build") {
		t.Error("accent bar missing")
	}
}

func BenchmarkViewOver5000Items(b *testing.B) {
	l := NewList(styles())
	l.SetSize(120, 40)
	its := make([]Item, 5000)
	for i := range its {
		its[i] = &numbered{id: fmt.Sprintf("m%d", i), n: 4}
	}
	l.Reset(its)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.ScrollBy(-3)
		_ = l.View()
	}
}

func TestAssistantTextStreamsThenFinalWins(t *testing.T) {
	md := render.NewMarkdown(theme.Charm())
	a := NewAssistantText("a1", md)
	l := NewList(styles())
	l.SetSize(60, 12)
	l.Append(a)
	for _, d := range []string{"Hello ", "**wor", "ld**\n\n", "second para"} {
		a.Append(d)
		l.Changed()
		l.View()
	}
	if !strings.Contains(ansi.Strip(l.View()), "second para") {
		t.Error("streamed text not visible")
	}
	a.Finish("Hello **world**\n\nTHE AUTHORITATIVE END")
	l.Changed()
	out := ansi.Strip(l.View())
	if !strings.Contains(out, "THE AUTHORITATIVE END") || strings.Contains(out, "second para") {
		t.Errorf("final content must replace the streamed text:\n%s", out)
	}
	n := md.Renders
	l.View()
	l.View()
	if md.Renders != n {
		t.Error("finished message re-rendered")
	}
	a.Append("ignored") // after Finish deltas are dropped
	if a.Text() != "Hello **world**\n\nTHE AUTHORITATIVE END" {
		t.Error("delta accepted after finish")
	}
}

func TestTheCursorIsDrawnOnlyWhileFocusedAndTheViewFollowsItBetweenItems(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 20, 3)
	l.Focused = true
	l.EnterChat() // the last line of text in view
	if c, ok := l.Cursor(); !ok || c.Idx != 19 {
		t.Fatalf("entering the chat at the bottom puts the cursor on the newest item: %+v", c)
	}
	l.Focused = false
	if got := reverseText(strings.Split(l.View(), "\n")[0]); len(got) != 0 {
		t.Error("a cursor drawn while the chat is not focused")
	}
	l.Focused = true
	// K from inside item 19: its own first line, then the first line of 18, then of 17, in view
	l.MoveCursor(vimkeys.PrevItem)
	l.MoveCursor(vimkeys.PrevItem)
	l.MoveCursor(vimkeys.PrevItem)
	if c, _ := l.Cursor(); c.Idx != 17 || c.Line != 0 {
		t.Fatalf("cursor %+v, want the first line of item 17", c)
	}
	if !strings.Contains(ansi.Strip(l.View()), "m17.0") {
		t.Errorf("the item under the cursor is not visible:\n%s", ansi.Strip(l.View()))
	}
	for i := 0; i < 30; i++ {
		l.MoveCursor(vimkeys.PrevItem)
	}
	if c, _ := l.Cursor(); c.Idx != 0 || !strings.Contains(ansi.Strip(l.View()), "m0.0") {
		t.Fatalf("top: %+v\n%s", c, ansi.Strip(l.View()))
	}
	for i := 0; i < 8; i++ {
		l.MoveCursor(vimkeys.NextItem)
	}
	if v := ansi.Strip(l.View()); !strings.Contains(v, "m8.0") || !strings.Contains(v, "m8.2") {
		t.Fatalf("item 8 not fully visible:\n%s", v)
	}
}

func TestTheCursorAndASelectionSurviveAPrepend(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 5, 2)
	l.Focused = true
	l.SetCursor(Cell{Idx: 3, Line: 0})
	a, b := Cell{Idx: 2, Line: 0}, Cell{Idx: 3, Line: 1, Col: 2}
	l.SetSelection(&a, &b)
	l.Prepend(&numbered{id: "old", n: 1})
	if it, _ := l.CursorItem(); it.ID() != "m3" {
		t.Fatalf("the cursor moved to %s", it.ID())
	}
	if x, y, ok := l.Selection(); !ok || x.Idx != 3 || y.Idx != 4 {
		t.Fatalf("the selection should still point at the same text: %+v %+v %v", x, y, ok)
	}
}

func TestRemovingAnItemKeepsTheCursorOnItsText(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 10)
	fill(l, 5, 2)
	l.Focused = true
	l.SetCursor(Cell{Idx: 3, Line: 1})
	l.Remove("m1")
	if it, _ := l.CursorItem(); it.ID() != "m3" {
		t.Fatalf("the cursor moved to %s", it.ID())
	}
	a, b := Cell{Idx: 0, Line: 0}, Cell{Idx: 1, Line: 0, Col: 2}
	l.SetSelection(&a, &b)
	l.Remove("m2") // the item the selection ends in (index 1 now)
	if l.HasSelection() {
		t.Fatal("a selection that touched the removed item must go")
	}
}

// An item that gets shorter without Changed being called must not leave the
// start of the conversation cut off the top (found as a rare failure of the
// streaming Markdown end-to-end test under load).
func TestAnItemThatShrinksKeepsTheViewFitting(t *testing.T) {
	l := NewList(styles())
	l.SetSize(40, 20)
	first := &numbered{id: "user", n: 1}
	reply := &numbered{id: "reply", n: 30} // streamed: taller than the viewport
	l.Append(first)
	l.Append(reply)
	l.View()
	reply.n, reply.version = 6, 1 // the final rendering is shorter; nobody calls Changed
	out := strings.Join(rows(l), "\n")
	if !strings.Contains(out, "user.0") {
		t.Fatalf("the first message is cut off although everything fits:\n%s", out)
	}
	// and when scrolled up (not following) the offset is also kept inside the content
	l2 := NewList(styles())
	l2.SetSize(40, 20)
	long := &numbered{id: "long", n: 60}
	l2.Append(long)
	l2.ScrollBy(-100)
	l2.ScrollToTop()
	l2.ScrollBy(30)
	long.n, long.version = 5, 1
	if !strings.Contains(strings.Join(rows(l2), "\n"), "long.0") {
		t.Fatal("a shrunken item left the view past its end")
	}
}

// ---- the reply closing rule ----------------------------

func TestReplyRuleNamesModelProviderAndDurationAndFillsTheWidth(t *testing.T) {
	st := styles()
	got := ansi.Strip(NewReplyRule("r", "fake-1", "fake", 3200*time.Millisecond).Render(60, st, false)[0])
	if !strings.HasPrefix(got, "◇ fake-1 via fake in 3.2s ─") || ansi.StringWidth(got) != 60 {
		t.Fatalf("%q (%d wide)", got, ansi.StringWidth(got))
	}
	hist := ansi.Strip(NewReplyRule("r", "fake-1", "fake", -1).Render(60, st, false)[0])
	if strings.Contains(hist, " in ") || !strings.HasPrefix(hist, "◇ fake-1 via fake ─") {
		t.Fatalf("a reply read from history has no duration: %q", hist)
	}
	narrow := ansi.Strip(NewReplyRule("r", "a-very-long-model-name-indeed", "provider", time.Second).Render(20, st, false)[0])
	if ansi.StringWidth(narrow) > 20 {
		t.Fatalf("too wide for 20: %q", narrow)
	}
}
