package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// barColumn is the glyph in the scrollbar's column for each row of the chat area.
func barColumn(m *Model) []string {
	l := m.Layout()
	rows := strings.Split(screen(m), "\n")
	var out []string
	for y := l.Chat.Min.Y; y < l.Chat.Max.Y; y++ {
		g := ansi.Cut(rows[y], l.Chat.Max.X-1, l.Chat.Max.X)
		if g == "" {
			g = " " // a row that ends before the bar: nothing is drawn there
		}
		out = append(out, g)
	}
	return out
}

func conversation(m *Model, n int) {
	for i := 0; i < n; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("question number %d", i)))
		m.list.Append(chat.NewAssistant(fmt.Sprintf("a%d", i), fmt.Sprintf("answer number %d to it", i)))
	}
}

func TestScrollbarGoldensShortAndLongAtBothSizes(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		for name, n := range map[string]int{"short": 1, "long": 30} {
			t.Run(fmt.Sprintf("%s-%dx%d", name, sz[0], sz[1]), func(t *testing.T) {
				m := newModel(&fakeBackend{})
				m.Resize(sz[0], sz[1])
				conversation(m, n)
				out := screen(m)
				rows := strings.Split(out, "\n")
				if len(rows) != sz[1] {
					t.Fatalf("%d rows", len(rows))
				}
				for _, r := range rows {
					if ansi.StringWidth(r) > sz[0] {
						t.Fatalf("a row is %d wide: %q", ansi.StringWidth(r), r)
					}
				}
				thumb := false
				for _, g := range barColumn(m) {
					thumb = thumb || g == "┃"
				}
				if thumb != (name == "long") {
					t.Fatalf("%s transcript: thumb drawn = %v", name, thumb)
				}
				golden.RequireEqual(t, []byte(out))
			})
		}
	}
}

func TestTheThumbIsAtTheEndWhileFollowingAndLeavesItWhenTheUserScrollsUp(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	conversation(m, 30)
	col := barColumn(m)
	if col[len(col)-1] != "┃" {
		t.Fatalf("following the end: the thumb is at the bottom of the bar: %v", col)
	}
	m.list.ScrollBy(-40)
	col = barColumn(m)
	if col[len(col)-1] == "┃" {
		t.Fatal("scrolled up: the thumb has left the bottom")
	}
}

func TestTheBarColumnIsOutsideTheTextSoSelectionAndWrapsNeverTouchIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	conversation(m, 30)
	m.Render() // the list takes its size from the layout when it is drawn
	l := m.Layout()
	if w := m.list.Width(); w != l.Chat.Dx()-chat.Gutter-chat.BarWidth {
		t.Fatalf("the text is %d wide in a %d wide chat: the gutter and the bar are not text", w, l.Chat.Dx())
	}
}

// ---- the mouse on the bar (task 4.2) ----

func barModel() (*Model, int) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	conversation(m, 30)
	m.Render()
	return m, m.Layout().Chat.Max.X - 1
}

func TestAClickOnTheTrackScrollsToThatPlace(t *testing.T) {
	m, x := barModel()
	l := m.Layout()
	top, size, ok := m.list.Thumb()
	if !ok || top == 0 {
		t.Fatalf("setup: thumb %d %d %v", top, size, ok)
	}
	before, _ := m.list.Offset()
	clickAt(m, x, l.Chat.Min.Y) // the top of the track
	if i, ln := m.list.Offset(); i != 0 || ln != 0 {
		t.Fatalf("a click at the top of the track goes to the start of the transcript, got %d:%d (was %d)", i, ln, before)
	}
	if m.list.Following() {
		t.Fatal("the start of the transcript is not the end")
	}
	clickAt(m, x, l.Chat.Min.Y+l.Chat.Dy()/2)
	mid, _ := m.list.Offset()
	if mid < 15 || mid > 45 {
		t.Fatalf("a click halfway down the track lands about halfway: item %d of %d", mid, m.list.Len())
	}
	if m.focus.String() == "chat" && m.list.HasSelection() {
		t.Fatal("a click on the bar selected text")
	}
}

func TestDraggingTheThumbScrollsWithIt(t *testing.T) {
	m, x := barModel()
	l := m.Layout()
	top, size, _ := m.list.Thumb()
	grabRow := l.Chat.Min.Y + top + size/2
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: grabRow, Button: tea.MouseLeft}))
	if i, ln := m.list.Offset(); i == 0 && ln == 0 {
		t.Fatal("grabbing the thumb must not jump to the top")
	}
	here, _ := m.list.Offset()
	// drag from the bottom of the bar to the top
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: x, Y: l.Chat.Min.Y, Button: tea.MouseLeft}))
	if i, ln := m.list.Offset(); i != 0 || ln != 0 {
		t.Fatalf("dragging the thumb to the top of the bar goes to the start of the transcript, got %d:%d", i, ln)
	}
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: x + 0, Y: l.Chat.Max.Y - 1, Button: tea.MouseLeft}))
	if !m.list.Following() {
		t.Fatalf("dragging it to the bottom of the bar goes to the end (it was at item %d)", here)
	}
	m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x, Y: l.Chat.Max.Y - 1, Button: tea.MouseLeft}))
	if m.press != nil || m.list.Holding() {
		t.Fatal("the press must end with the button")
	}
}

func TestAPressOnTheBarNeverStartsATextSelectionOrACopy(t *testing.T) {
	m, x := barModel()
	l := m.Layout()
	var copied []string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/x", nil }, Run: func(_ string, _ []string, in string) error { copied = append(copied, in); return nil }}
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: l.Chat.Min.Y + 5, Button: tea.MouseLeft}))
	m.Update(tea.MouseMotionMsg(tea.Mouse{X: x - 30, Y: l.Chat.Min.Y + 9, Button: tea.MouseLeft})) // the pointer leaves the bar sideways
	_, cmd := m.Update(tea.MouseReleaseMsg(tea.Mouse{X: x - 30, Y: l.Chat.Min.Y + 9, Button: tea.MouseLeft}))
	if cmd != nil {
		m.Update(cmd())
	}
	if m.list.HasSelection() || len(copied) != 0 {
		t.Fatalf("selection %v copied %v", m.list.HasSelection(), copied)
	}
}

func TestAClickOnTheBarColumnWithNoThumbIsAnOrdinaryClick(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	conversation(m, 1)
	m.Render()
	l := m.Layout()
	if _, _, ok := m.list.Thumb(); ok {
		t.Fatal("setup: a short transcript has no thumb")
	}
	clickAt(m, l.Chat.Max.X-1, l.Chat.Min.Y)
	if m.focus.String() != "chat" {
		t.Fatalf("it still focuses the chat: %v", m.focus)
	}
}

func TestTheWheelStillScrollsOverTheBar(t *testing.T) {
	m, x := barModel()
	l := m.Layout()
	i0, l0 := m.list.Offset()
	wheelAt(m, x, l.Chat.Min.Y+3, false)
	if i, ln := m.list.Offset(); i == i0 && ln == l0 {
		t.Fatal("the wheel over the bar did not scroll")
	}
}
