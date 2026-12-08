package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// clickAt presses and releases the left button at a screen cell, without moving.
func clickAt(m *Model, x, y int) {
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func tallReply(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "line %02d of a tall reply\n\n", i)
	}
	return b.String()
}

func TestClickingAReplyWhoseTopIsAboveTheViewLeavesTheViewWhereItIs(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	for i := 0; i < 3; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("question %d", i)))
	}
	a := chat.NewAssistantText("tall", m.md)
	a.Finish(tallReply(30))
	m.list.Append(a)
	m.Render()
	m.list.ScrollToTop()
	m.list.ScrollBy(14) // the top of the reply is above the view, its bottom below
	m.Render()
	idx0, line0 := m.list.Offset()
	if idx0 == 0 && line0 == 0 {
		t.Fatal("setup: the view should have scrolled")
	}
	l := m.Layout()
	before := screen(m)
	clickAt(m, l.Chat.Min.X+6, l.Chat.Min.Y+4) // the middle of the tall reply
	if i, ln := m.list.Offset(); i != idx0 || ln != line0 {
		t.Fatalf("the view moved from %d:%d to %d:%d", idx0, line0, i, ln)
	}
	body := func(s string) string { return ansi.Cut(strings.Split(s, "\n")[l.Chat.Min.Y], chat.Gutter, 100) } // the gutter shows the item marker
	if after := screen(m); body(after) != body(before) {
		t.Fatalf("the text at the top of the view changed:\n%s", after)
	}
	if m.focus.String() != "chat" {
		t.Fatalf("a click still focuses the chat: %v", m.focus)
	}
}

func TestClickingAFoldedToolRowKeepsItOnItsScreenRow(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 40)
	for i := 0; i < 8; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("earlier message %d", i)))
	}
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq 1 40"}}`))
	var out strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&out, "%d\n", i)
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":`+fmt.Sprintf("%q", out.String())+`}]},"isError":false}`))
	for i := 0; i < 6; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("v%d", i), fmt.Sprintf("later message %d", i)))
	}
	m.Render()
	m.list.ScrollBy(-6) // the tool row is in the upper part of the view, not at the bottom
	m.Render()
	row := rowOf(m, "$ seq 1 40")
	if row < 0 {
		t.Fatalf("setup: the tool row is not on the screen:\n%s", screen(m))
	}
	l := m.Layout()
	before := m.list.Expanded("t:c")
	clickAt(m, l.Chat.Min.X+8, row)
	if m.list.Expanded("t:c") == before {
		t.Fatal("the click should have toggled the row")
	}
	if got := rowOf(m, "$ seq 1 40"); got != row {
		t.Fatalf("the tool row moved from screen row %d to %d:\n%s", row, got, screen(m))
	}
	clickAt(m, l.Chat.Min.X+8, row) // fold it again
	if got := rowOf(m, "$ seq 1 40"); got != row {
		t.Fatalf("after folding it moved from %d to %d", row, got)
	}
}

func TestClickingARowWhileFollowingTheBottomDoesNotSlideIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq 1 40"}}`))
	var out strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&out, "%d\n", i)
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":`+fmt.Sprintf("%q", out.String())+`}]},"isError":false}`))
	m.Render()
	if !m.list.Following() {
		t.Fatal("setup: the list should be following the bottom")
	}
	row := rowOf(m, "$ seq 1 40")
	l := m.Layout()
	clickAt(m, l.Chat.Min.X+8, row)
	if got := rowOf(m, "$ seq 1 40"); got != row {
		t.Fatalf("a row at the bottom slid from %d to %d when it was clicked", row, got)
	}
}

func TestAClickOnBlankSpaceOrAnotherItemNeverScrolls(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	for i := 0; i < 30; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("message %d", i)))
	}
	m.Render()
	m.list.ScrollBy(-9)
	m.Render()
	i0, l0 := m.list.Offset()
	l := m.Layout()
	for y := l.Chat.Min.Y; y < l.Chat.Max.Y; y++ {
		clickAt(m, l.Chat.Min.X+10, y)
		if i, ln := m.list.Offset(); i != i0 || ln != l0 {
			t.Fatalf("a click on row %d moved the view to %d:%d", y, i, ln)
		}
	}
}
