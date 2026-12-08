package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// barOf is the scrollbar column of a view, one glyph per row (a space where there is none).
func barOf(l *List) []string {
	var out []string
	for _, ln := range strings.Split(ansi.Strip(l.View()), "\n") {
		r := []rune(ln)
		out = append(out, string(r[len(r)-1]))
	}
	return out
}

func tallList(items, perItem, height int) *List {
	l := NewList(styles())
	l.SetSize(40, height)
	fill(l, items, perItem)
	return l
}

func TestNoThumbWhenTheWholeTranscriptFitsAndTheColumnIsStillReserved(t *testing.T) {
	l := tallList(2, 2, 12) // 2 items of 3 lines each: 6 lines in a 12 row view
	if _, _, ok := l.Thumb(); ok {
		t.Fatal("a thumb is drawn for a transcript that fits")
	}
	for r, g := range barOf(l) {
		if g != " " {
			t.Errorf("row %d draws %q: nothing belongs in the bar of a short conversation", r, g)
		}
	}
	if l.Width() != 40-Gutter-BarWidth {
		t.Fatalf("the item width is %d: the bar's column must be reserved even when it is not drawn", l.Width())
	}
}

func TestTheThumbIsAFractionOfTheBarEqualToTheFractionInView(t *testing.T) {
	l := tallList(30, 3, 12) // 30 items of 3+1 lines: 120 lines, 12 in view: a tenth
	top, size, ok := l.Thumb()
	if !ok {
		t.Fatal("no thumb")
	}
	if size != 1 {
		t.Errorf("a tenth of a 12 row bar is about one row, got %d", size)
	}
	if top != l.height-size {
		t.Errorf("at the bottom the thumb is at the bottom: top %d size %d height %d", top, size, l.height)
	}
	// halfway
	l.ScrollToTop()
	l.ScrollBy(54) // 54 of the 108 lines that can be scrolled
	top, size, _ = l.Thumb()
	mid := (l.height - size) / 2
	if top < mid-1 || top > mid+1 {
		t.Errorf("halfway down the transcript the thumb is near the middle of the bar: top %d, middle %d", top, mid)
	}
	// at the top
	l.ScrollToTop()
	if top, _, _ = l.Thumb(); top != 0 {
		t.Errorf("at the top the thumb is at the top: %d", top)
	}
}

func TestAThumbOnATallBarSizesWithTheTranscript(t *testing.T) {
	l := tallList(10, 3, 40) // 40 lines in view of 40 + ... = 40 lines total? 10*(4) = 40
	if _, _, ok := l.Thumb(); ok {
		t.Fatal("exactly one screen has no thumb")
	}
	fill(l, 0, 0)
	for i := 10; i < 40; i++ {
		l.Append(&numbered{id: fmt.Sprintf("m%d", i), n: 3})
	}
	_, size, ok := l.Thumb()
	if !ok || size < 9 || size > 13 { // 40 of 160 lines is a quarter of 40 rows
		t.Fatalf("size %d, want about 10 rows", size)
	}
}

func TestTheThumbMovesAsTheViewScrollsAndFollowsStreamingOutput(t *testing.T) {
	l := tallList(40, 3, 12)
	bottom, _, _ := l.Thumb()
	l.ScrollBy(-20)
	up, _, _ := l.Thumb()
	if up >= bottom {
		t.Fatalf("scrolling up should move the thumb up: %d → %d", bottom, up)
	}
	l.ScrollToBottom()
	for i := 0; i < 20; i++ {
		l.Append(&numbered{id: fmt.Sprintf("n%d", i), n: 3})
	}
	_ = l.View()
	if top, size, _ := l.Thumb(); top != l.height-size {
		t.Fatalf("following the end keeps the thumb at the end: %d of %d", top, l.height)
	}
}

func TestTheViewOfAShortAndALongTranscriptHasTheSameTextWidth(t *testing.T) {
	long := strings.Repeat("a word to wrap ", 10)
	l := NewList(styles())
	l.SetSize(40, 10)
	l.Append(NewAssistant("a", long))
	before := rows(l)
	first := len(l.lines(0)) - 1 // the rows of the first item: its text, wrapped
	for i := 0; i < 20; i++ {
		l.Append(NewAssistant(fmt.Sprintf("b%d", i), "more"))
	}
	l.ScrollToTop()
	after := rows(l)
	for i := 0; i < first; i++ {
		if before[i] != after[i] {
			t.Fatalf("row %d reflowed when the bar appeared:\n%q\n%q", i, before[i], after[i])
		}
	}
	if _, _, ok := l.Thumb(); !ok {
		t.Fatal("the bar should be drawn now")
	}
}

func TestDrawingTheBarOfALongHistoryRendersOnlyWhatIsInView(t *testing.T) {
	l := NewList(styles())
	var its []Item
	for i := 0; i < 2000; i++ {
		its = append(its, NewAssistant(fmt.Sprintf("m%d", i), strings.Repeat("some text on a line ", 5)))
	}
	l.Reset(its)
	l.SetSize(80, 20)
	l.Renders = 0
	_ = l.View()
	if _, _, ok := l.Thumb(); !ok {
		t.Fatal("no thumb for 2000 items")
	}
	if l.Renders > 40 {
		t.Fatalf("drawing the view and the bar rendered %d items: the history must not be rendered for a bar", l.Renders)
	}
}

func TestTheEstimateIsRepairedByTheRealCountWhenItemsAreRendered(t *testing.T) {
	l := NewList(styles())
	var its []Item
	for i := 0; i < 200; i++ {
		its = append(its, NewAssistant(fmt.Sprintf("m%d", i), "one line"))
	}
	l.Reset(its)
	l.SetSize(80, 10)
	est, _ := l.totalLines()
	l.ScrollToTop()
	for i := 0; i < 400; i++ { // walk the whole transcript so every item is rendered
		l.ScrollBy(1)
		_ = l.View()
	}
	exact, _ := l.totalLines()
	if exact != 400 { // one line and a gap each
		t.Fatalf("the real total is %d, want 400", exact)
	}
	if d := est - exact; d < -exact/2 || d > exact/2 {
		t.Fatalf("the estimate %d is far from the real %d", est, exact)
	}
}

func TestClickingTheTrackAndDraggingTheThumbScrollToTheMatchingPlace(t *testing.T) {
	l := tallList(40, 3, 12)
	l.ScrollToTop()
	_, size, _ := l.Thumb()
	l.ScrollToThumb(l.height - size) // the bottom of the bar
	if !l.Following() {
		t.Fatal("the end of the bar is the end of the transcript, and it follows")
	}
	l.ScrollToThumb(0)
	if i, ln := l.Offset(); i != 0 || ln != 0 {
		t.Fatalf("the top of the bar is the start: %d:%d", i, ln)
	}
	if l.Following() {
		t.Fatal("scrolling to the start stops following")
	}
	l.ScrollToThumb((l.height - size) / 2)
	i, _ := l.Offset()
	if i < 15 || i > 25 {
		t.Fatalf("the middle of the bar is about the middle of 40 items, got item %d", i)
	}
}

func TestTheThumbIsTheAccentColourOnlyWhileTheChatHasTheKeys(t *testing.T) {
	l := tallList(40, 3, 12)
	bar := func() string { return strings.Split(l.View(), "\n")[l.height-1] }
	l.Focused = false
	muted := bar()
	l.Focused = true
	if accent := bar(); accent == muted {
		t.Fatal("the thumb should change colour with the keyboard focus")
	}
}
