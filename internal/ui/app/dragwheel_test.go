package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

func wheelAt(m *Model, x, y int, down bool) {
	b := tea.MouseWheelUp
	if down {
		b = tea.MouseWheelDown
	}
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: x, Y: y, Button: b}))
}

// longReply is a Markdown reply of n one-line paragraphs, "line 00" ... "line NN".
func longReply(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "line %02d of a long reply\n\n", i)
	}
	return b.String()
}

func TestPressWheelWheelReleaseCopiesTextAcrossTheScrolledLines(t *testing.T) {
	m, copied := replyModel(100, 30, longReply(60))
	m.list.ScrollToTop()
	m.Render()
	l := m.Layout()
	y := rowOf(m, "line 00 of a long reply")
	x := l.Chat.Min.X + chat.Gutter
	first, last := m.list.Offset()
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	wheelAt(m, x+6, y+4, true)
	wheelAt(m, x+6, y+4, true)
	if i, ln := m.list.Offset(); i == first && ln == last {
		t.Fatal("the wheel did not scroll the chat")
	}
	if !m.list.HasMouseSelection() {
		t.Fatal("the wheel under a held button should have started a selection")
	}
	_, cmd := m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x + 6, Y: y + 4, Button: tea.MouseLeft}))
	if cmd != nil {
		m.Update(cmd())
	}
	got := strings.Split(*copied, "\n")
	if len(got) < 4 {
		t.Fatalf("copied %d lines, want the scrolled-over text: %q", len(got), *copied)
	}
	if got[0] != "line 00 of a long reply" {
		t.Fatalf("the selection should start where the press was: %q", got[0])
	}
	// the selection ends at the text under the pointer after the scrolling, up to the pointer
	under := strings.TrimRight(ansi.Cut(strings.Split(screen(m), "\n")[y+4], chat.Gutter, 100), " ")
	tail := got[len(got)-1]
	if under == "" || !strings.HasPrefix(under, tail) || len(tail) != 6 {
		t.Fatalf("the pointer is on %q (column 6), the copy ends with %q", under, tail)
	}
	if !strings.Contains(*copied, "line 02 of a long reply") {
		t.Fatalf("the text that scrolled past is missing: %q", *copied)
	}
}

func TestTheWheelWithNoButtonHeldStillJustScrolls(t *testing.T) {
	m, _ := replyModel(100, 30, longReply(60))
	m.list.ScrollToTop()
	m.Render()
	l := m.Layout()
	wheelAt(m, l.Chat.Min.X+10, l.Chat.Min.Y+3, true)
	if m.list.HasSelection() {
		t.Fatal("a wheel with no button held must not select")
	}
}

func TestTheViewStaysStillWhileOutputStreamsDuringADrag(t *testing.T) {
	m, _ := replyModel(100, 30, longReply(60))
	m.list.ScrollToBottom()
	m.Render()
	if !m.list.Following() {
		t.Fatal("setup: following the bottom")
	}
	l := m.Layout()
	x, y := l.Chat.Min.X+chat.Gutter+4, l.Chat.Min.Y+5
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	i0, l0 := m.list.Offset()
	before := screen(m)
	for k := 0; k < 6; k++ { // a reply streams in under the held button
		m.list.Append(chat.NewAssistant(fmt.Sprintf("s%d", k), fmt.Sprintf("streamed %d", k)))
		m.Render()
	}
	if i, ln := m.list.Offset(); i != i0 || ln != l0 {
		t.Fatalf("the view moved from %d:%d to %d:%d while the button was held", i0, l0, i, ln)
	}
	if after := screen(m); after != before && strings.Count(after, "\n") == strings.Count(before, "\n") {
		// only the "new content below" hint may differ on the last chat row
		bl, al := strings.Split(before, "\n"), strings.Split(after, "\n")
		for r := l.Chat.Min.Y; r < l.Chat.Max.Y-1; r++ {
			// the scrollbar's thumb shrinks as the transcript grows: compare the text, not the bar
			if ansi.Cut(bl[r], 0, ansi.StringWidth(bl[r])-1) != ansi.Cut(al[r], 0, ansi.StringWidth(al[r])-1) {
				t.Fatalf("row %d changed while held:\n%q\n%q", r, bl[r], al[r])
			}
		}
	}
	if !m.list.NewBelow() {
		t.Fatal("output that arrived below should be announced")
	}
	// dragging while it streams selects exactly the dragged text
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: x + 12, Y: y + 2, Button: tea.MouseLeft}))
	if !m.list.HasMouseSelection() {
		t.Fatal("no selection after the drag")
	}
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x + 12, Y: y + 2, Button: tea.MouseLeft}))
	if m.list.Holding() {
		t.Fatal("the hold must end with the button")
	}
	if !m.list.Following() {
		t.Fatal("following resumes after the release when the view was not moved")
	}
	if screen(m) == before {
		t.Fatal("after the release the view shows the streamed output")
	}
}

func TestAViewScrolledDuringTheDragStaysWhereTheUserPutItAfterTheRelease(t *testing.T) {
	m, _ := replyModel(100, 30, longReply(60))
	m.list.ScrollToBottom()
	m.Render()
	l := m.Layout()
	x, y := l.Chat.Min.X+chat.Gutter+4, l.Chat.Min.Y+5
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	wheelAt(m, x, y, false) // up: the user is reading earlier text
	wheelAt(m, x, y, false)
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
	if m.list.Following() {
		t.Fatal("the user scrolled up: the list must not snap back to the bottom")
	}
}

func TestTheHoldEndsWhenTheMouseIsSwitchedOffMidPress(t *testing.T) {
	m, _ := replyModel(100, 30, longReply(10))
	l := m.Layout()
	m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Chat.Min.X + 5, Y: l.Chat.Min.Y + 1, Button: tea.MouseLeft}))
	if !m.list.Holding() {
		t.Fatal("a press in the chat holds the view")
	}
	m.mouseOn = false
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: l.Chat.Min.X + 9, Y: l.Chat.Min.Y + 1, Button: tea.MouseLeft}))
	if m.list.Holding() || m.press != nil {
		t.Fatalf("holding %v press %v", m.list.Holding(), m.press != nil)
	}
}

func TestAPressOutsideTheChatDoesNotHoldTheView(t *testing.T) {
	m, _ := replyModel(100, 30, longReply(10))
	l := m.Layout()
	m.Update(tea.MouseClickMsg(tea.Mouse{X: l.Editor.Min.X + 5, Y: l.Editor.Min.Y + 1, Button: tea.MouseLeft}))
	if m.list.Holding() {
		t.Fatal("a press in the prompt must not hold the chat")
	}
}
