package chat

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

// plainList is a list of plain assistant lines, wide enough that nothing wraps, focused, with
// the cursor on the first line.
func plainList(height int, lines ...string) *List {
	e := newEnv()
	l := NewList(&e.st)
	var items []Item
	for i, ln := range lines {
		items = append(items, NewAssistant(fmt.Sprintf("m%d", i), ln))
	}
	l.Reset(items)
	l.SetSize(80, height)
	l.Focused = true
	l.SetCursor(Cell{Idx: 0, Line: 0, Col: 0})
	return l
}

func at(l *List) Cell { c, _ := l.Cursor(); return c }

func press(l *List, acts ...vimkeys.Action) {
	for _, a := range acts {
		l.MoveCursor(a)
	}
}

func TestHorizontalMotionsMoveOneCharacterAndStopAtTheEnds(t *testing.T) {
	l := plainList(10, "alpha beta gamma")
	press(l, vimkeys.Right, vimkeys.Right)
	if c := at(l); c.Col != 2 {
		t.Fatalf("l l: %+v", c)
	}
	press(l, vimkeys.Left)
	if c := at(l); c.Col != 1 {
		t.Fatalf("h: %+v", c)
	}
	press(l, vimkeys.Left, vimkeys.Left, vimkeys.Left)
	if c := at(l); c.Col != 0 {
		t.Fatalf("h stops at the start of the text: %+v", c)
	}
	for i := 0; i < 40; i++ {
		press(l, vimkeys.Right)
	}
	if c := at(l); c.Col != len("alpha beta gamma")-1 {
		t.Fatalf("l stops on the last character, never in the padding: %+v", c)
	}
}

func TestLineStartAndEnd(t *testing.T) {
	l := plainList(10, "alpha beta gamma")
	press(l, vimkeys.LineEnd)
	if c := at(l); c.Col != 15 {
		t.Fatalf("$: %+v", c)
	}
	press(l, vimkeys.LineStart)
	if c := at(l); c.Col != 0 {
		t.Fatalf("0: %+v", c)
	}
}

func TestVerticalMotionsKeepTheirColumnAcrossShorterLines(t *testing.T) {
	l := plainList(10, "alpha beta gamma", "delta epsilon", "zeta")
	press(l, vimkeys.LineEnd) // column 15
	press(l, vimkeys.Down)
	if c := at(l); c.Idx != 1 || c.Col != 12 {
		t.Fatalf("j onto a shorter line goes to its last character: %+v", c)
	}
	press(l, vimkeys.Down)
	if c := at(l); c.Idx != 2 || c.Col != 3 {
		t.Fatalf("j again: %+v", c)
	}
	press(l, vimkeys.Up, vimkeys.Up)
	if c := at(l); c.Idx != 0 || c.Col != 15 {
		t.Fatalf("k k returns to the column the cursor wanted: %+v", c)
	}
	press(l, vimkeys.Up)
	if c := at(l); c.Idx != 0 {
		t.Fatalf("k at the top stays: %+v", c)
	}
	for i := 0; i < 5; i++ {
		press(l, vimkeys.Down)
	}
	if c := at(l); c.Idx != 2 {
		t.Fatalf("j at the bottom stays: %+v", c)
	}
}

func TestWordMotions(t *testing.T) {
	l := plainList(10, "alpha beta, gamma", "delta epsilon", "")
	for _, want := range []Cell{{0, 0, 6}, {0, 0, 10}, {0, 0, 12}, {1, 0, 0}, {1, 0, 6}} {
		press(l, vimkeys.WordForward)
		if c := at(l); c != want {
			t.Fatalf("w: %+v, want %+v", c, want)
		}
	}
	press(l, vimkeys.WordForward, vimkeys.WordForward)
	if c := at(l); c.Idx != 1 || c.Col != 12 {
		t.Fatalf("w at the last word goes to the last character and stops: %+v", c)
	}
	for _, want := range []Cell{{1, 0, 6}, {1, 0, 0}, {0, 0, 12}, {0, 0, 10}, {0, 0, 6}, {0, 0, 0}} {
		press(l, vimkeys.WordBack)
		if c := at(l); c != want {
			t.Fatalf("b: %+v, want %+v", c, want)
		}
	}
	press(l, vimkeys.WordBack)
	if c := at(l); c != (Cell{0, 0, 0}) {
		t.Fatalf("b at the start stays: %+v", c)
	}
}

func TestWordsOfWideCharactersAreRunsAndTheCursorMovesByWholeCharacters(t *testing.T) {
	l := plainList(10, "ab 你好 cd")
	press(l, vimkeys.WordForward)
	if c := at(l); c.Col != 3 {
		t.Fatalf("w to the wide word: %+v", c)
	}
	press(l, vimkeys.Right)
	if c := at(l); c.Col != 5 {
		t.Fatalf("l over a two-column character lands on the next one: %+v", c)
	}
	press(l, vimkeys.Left)
	if c := at(l); c.Col != 3 {
		t.Fatalf("h back: %+v", c)
	}
}

func TestFirstAndLastLine(t *testing.T) {
	l := plainList(5, "one", "two", "three", "four", "five", "six", "seven", "eight")
	press(l, vimkeys.LastLine)
	if c := at(l); c.Idx != 7 {
		t.Fatalf("G: %+v", c)
	}
	if !l.CursorVisible() || !l.Following() {
		t.Fatalf("G shows the end and follows it: visible %v following %v", l.CursorVisible(), l.Following())
	}
	press(l, vimkeys.FirstLine)
	if c := at(l); c.Idx != 0 {
		t.Fatalf("gg: %+v", c)
	}
	if i, ln := l.Offset(); i != 0 || ln != 0 || l.Following() {
		t.Fatalf("gg shows the start and stops following: offset %d:%d following %v", i, ln, l.Following())
	}
}

func TestPagingMovesTheCursorByHalfAndWholePages(t *testing.T) {
	var lines []string
	for i := 0; i < 60; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	l := plainList(10, lines...)
	// each item is one line plus a gap line: ten rows hold five items, so a half page is five lines
	press(l, vimkeys.HalfPageDown)
	first := at(l).Idx
	if first < 4 || first > 6 {
		t.Fatalf("ctrl+d moved to item %d, want about half a page of lines", first)
	}
	press(l, vimkeys.HalfPageUp)
	if c := at(l); c.Idx != 0 {
		t.Fatalf("ctrl+u back to the top: %+v", c)
	}
	press(l, vimkeys.PageDown)
	if c := at(l); c.Idx < 9 || c.Idx > 11 {
		t.Fatalf("pgdown: %+v", c)
	}
	press(l, vimkeys.PageUp)
	if c := at(l); c.Idx != 0 {
		t.Fatalf("pgup: %+v", c)
	}
	for i := 0; i < 20; i++ {
		press(l, vimkeys.PageDown)
	}
	if c := at(l); c.Idx != 59 {
		t.Fatalf("paging stops at the last line: %+v", c)
	}
}

func TestNextAndPreviousItemGoToTheFirstLineOfAnItem(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	l.Reset([]Item{NewAssistant("a", "one\ntwo\nthree"), NewAssistant("b", "four\nfive"), NewAssistant("c", "six")})
	l.SetSize(80, 20)
	l.Focused = true
	l.SetCursor(Cell{0, 1, 0})
	press(l, vimkeys.NextItem)
	if c := at(l); c != (Cell{1, 0, 0}) {
		t.Fatalf("J: %+v", c)
	}
	press(l, vimkeys.Down, vimkeys.NextItem)
	if c := at(l); c != (Cell{2, 0, 0}) {
		t.Fatalf("J from inside an item: %+v", c)
	}
	press(l, vimkeys.NextItem)
	if c := at(l); c != (Cell{2, 0, 0}) {
		t.Fatalf("J on the last item stays: %+v", c)
	}
	press(l, vimkeys.PrevItem)
	if c := at(l); c != (Cell{1, 0, 0}) {
		t.Fatalf("K: %+v", c)
	}
	press(l, vimkeys.Down, vimkeys.PrevItem)
	if c := at(l); c != (Cell{1, 0, 0}) {
		t.Fatalf("K from inside an item goes to its first line: %+v", c)
	}
}

func TestTheCursorSkipsDecorationAndNeverLandsOnAFoldedItem(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	user := NewUser("u", "hello there")
	l.Reset([]Item{user, NewAssistant("a", "hidden"), NewSummary("s", "turn", "", "summary")})
	l.SetSize(60, 20)
	l.Focused = true
	l.setFold("s", []string{"a"})
	l.SetCursor(Cell{0, 0, 0})
	if c := at(l); c.Col != 2 {
		t.Fatalf("the user message's text starts after its bar, the cursor is at %+v", c)
	}
	press(l, vimkeys.Left, vimkeys.LineStart)
	if c := at(l); c.Col != 2 {
		t.Fatalf("h and 0 stop at the first character, never on the bar: %+v", c)
	}
	press(l, vimkeys.Down)
	if c := at(l); c.Idx != 2 {
		t.Fatalf("j skips the folded item: %+v", c)
	}
	// the text of the cursor's cell is a character of the text
	if got := l.TextOf(0, 0); !strings.HasPrefix(got, "hello") {
		t.Fatal(got)
	}
}

func TestACursorOnABlankLineBetweenParagraphsIsAtColumnZeroAndMovesOn(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	a := NewAssistantText("m", md)
	a.Finish("first paragraph\n\nsecond paragraph")
	l := NewList(&e.st)
	l.Reset([]Item{a})
	l.SetSize(60, 20)
	l.Focused = true
	l.SetCursor(Cell{0, 0, 3})
	press(l, vimkeys.Down)
	if c := at(l); c.Line != 1 || c.Col != 0 {
		t.Fatalf("a blank line: %+v", c)
	}
	press(l, vimkeys.Down)
	if c := at(l); c.Line != 2 || c.Col != 3 {
		t.Fatalf("the column the cursor wanted comes back: %+v", c)
	}
}

func TestTheViewKeepsAMarginOfTwoLinesAroundTheCursor(t *testing.T) {
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	l := plainList(12, lines...)
	for i := 0; i < 30; i++ {
		press(l, vimkeys.Down)
		row := l.lineRow(lineRef{at(l).Idx, at(l).Line})
		if row < 0 || row > l.height-1-scrollMargin {
			if at(l).Idx > 0 && row < scrollMargin && i > 0 {
				t.Fatalf("step %d: row %d is inside the bottom margin of the view (height %d)", i, row, l.height)
			}
			if row > l.height-1-scrollMargin {
				t.Fatalf("step %d: row %d is inside the bottom margin of the view (height %d)", i, row, l.height)
			}
		}
	}
	for i := 0; i < 20; i++ {
		press(l, vimkeys.Up)
		row := l.lineRow(lineRef{at(l).Idx, at(l).Line})
		if row < scrollMargin && at(l).Idx > 0 && l.off != (pos{}) {
			t.Fatalf("up step %d: row %d is inside the top margin", i, row)
		}
	}
}

// ---- following (task 3.2: "Reading while streaming", and the prompt keeps following) ----

func TestWhileReadingTenLinesAboveTheEndNewOutputMovesNeitherCursorNorView(t *testing.T) {
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	l := plainList(12, lines...)
	press(l, vimkeys.LastLine)
	for i := 0; i < 10; i++ {
		press(l, vimkeys.Up)
	}
	cur := at(l)
	i0, l0 := l.Offset()
	if l.Following() {
		t.Fatal("a cursor ten lines up is not on the last line: the list must not follow")
	}
	for i := 0; i < 5; i++ {
		l.Append(NewAssistant(fmt.Sprintf("n%d", i), fmt.Sprintf("streamed %d", i)))
	}
	_ = l.View()
	if at(l) != cur {
		t.Fatalf("the cursor moved from %+v to %+v", cur, at(l))
	}
	if i, ln := l.Offset(); i != i0 || ln != l0 {
		t.Fatalf("the view moved from %d:%d to %d:%d", i0, l0, i, ln)
	}
	if !l.NewBelow() {
		t.Fatal("the new output should be announced below")
	}
}

func TestACursorOnTheLastLineKeepsToTheEndAsOutputStreamsIn(t *testing.T) {
	l := plainList(8, "one", "two", "three", "four", "five", "six", "seven", "eight")
	press(l, vimkeys.LastLine)
	if !l.Following() {
		t.Fatal("setup: on the last line the list follows")
	}
	l.Append(NewAssistant("n1", "newest"))
	_ = l.View()
	if c := at(l); c.Idx != 8 {
		t.Fatalf("the cursor should have gone on to the new last line: %+v", c)
	}
	if !l.CursorVisible() {
		t.Fatal("and the view followed it")
	}
}

func TestWithThePromptFocusedTheChatKeepsFollowingNewOutputAsBefore(t *testing.T) {
	l := plainList(8, "one", "two", "three", "four", "five", "six", "seven", "eight")
	l.Focused = false // the prompt has the keyboard
	l.ScrollToBottom()
	for i := 0; i < 4; i++ {
		l.Append(NewAssistant(fmt.Sprintf("n%d", i), fmt.Sprintf("streamed %d", i)))
	}
	_ = l.View()
	if !l.Following() || !strings.Contains(ansi.Strip(l.View()), "streamed 3") {
		t.Fatalf("the bottom is followed while the prompt has the keys:\n%s", ansi.Strip(l.View()))
	}
}

func TestEnteringTheChatKeepsACursorThatIsOnScreenAndOtherwiseGoesToTheLastTextInView(t *testing.T) {
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	l := plainList(12, lines...)
	press(l, vimkeys.Down, vimkeys.Down)
	was := at(l)
	l.Focused = false
	l.EnterChat()
	if at(l) != was {
		t.Fatalf("a cursor that is on the screen stays: %+v → %+v", was, at(l))
	}
	l.Focused = false
	l.ScrollBy(30) // the cursor's line is far above the view now
	l.EnterChat()
	row := l.lineRow(lineRef{at(l).Idx, at(l).Line})
	if row < 0 || row >= l.height {
		t.Fatalf("the cursor must be in view after entering: row %d", row)
	}
	if tl, _ := l.TextLineAt(at(l).Idx, at(l).Line); tl.Empty() {
		t.Fatal("and on a line that has text")
	}
	// it is the last text line in view
	lastRow := -1
	for r := 0; r < l.height; r++ {
		if ref, ok := l.lineAtRow(r); ok {
			if tl, _ := l.TextLineAt(ref.idx, ref.line); !tl.Empty() {
				lastRow = r
			}
		}
	}
	if row != lastRow {
		t.Fatalf("the cursor is on row %d, the last text in view is on row %d", row, lastRow)
	}
}

func TestACursorWithNothingToStandOnDoesNotMove(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	l.SetSize(40, 10)
	l.Focused = true
	l.EnterChat()
	if _, ok := l.Cursor(); ok {
		t.Fatal("an empty transcript has no cursor")
	}
	if l.MoveCursor(vimkeys.Down) {
		t.Fatal("nothing to move")
	}
}

func TestTheCursorSurvivesAResizeThatRewrapsItsLine(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	l.Reset([]Item{NewAssistant("a", strings.Repeat("word ", 30))})
	l.SetSize(80, 10)
	l.Focused = true
	l.SetCursor(Cell{0, 0, 70})
	l.SetSize(20, 10)
	l.EnterChat()
	c := at(l)
	if c.Line >= l.contentLines(0) {
		t.Fatalf("the cursor is on a line that does not exist: %+v of %d", c, l.contentLines(0))
	}
	tl, _ := l.TextLineAt(c.Idx, c.Line)
	if c.Col < tl.Start || c.Col >= tl.End {
		t.Fatalf("the cursor %+v is outside the text %+v", c, tl)
	}
}

// reverseText is the text of the reverse-video runs of a line.
func reverseText(s string) []string {
	var out []string
	rev, start := false, 0
	plain := ""
	for _, loc := range regexp.MustCompile("\x1b\\[[0-9;]*m").FindAllStringIndex(s, -1) {
		plain += s[start:loc[0]]
		if rev {
			out[len(out)-1] += s[start:loc[0]]
		}
		params := strings.Split(strings.TrimSuffix(strings.TrimPrefix(s[loc[0]:loc[1]], "\x1b["), "m"), ";")
		on := rev
		for i := 0; i < len(params); i++ {
			switch params[i] {
			case "", "0", "27":
				on = false
			case "7":
				on = true
			case "38", "48":
				if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				} else {
					i += 2
				}
			}
		}
		if on && !rev {
			out = append(out, "")
		}
		rev, start = on, loc[1]
	}
	if rev {
		out[len(out)-1] += s[start:]
	}
	return out
}

func TestTheCursorIsOneReverseCellOnItsCharacterAndOnlyWhileFocused(t *testing.T) {
	l := plainList(6, "alpha beta gamma")
	l.SetCursor(Cell{0, 0, 6})
	view := l.View()
	if got := reverseText(strings.Split(view, "\n")[0]); len(got) != 1 || got[0] != "b" {
		t.Fatalf("the cursor should be the single cell %q, got %q", "b", got)
	}
	plain := ansi.Strip(view)
	l.Focused = false
	if got := reverseText(strings.Split(l.View(), "\n")[0]); len(got) != 0 {
		t.Fatalf("no cursor outside chat focus: %q", got)
	}
	// the two-column margin holds the entry's frame while the chat is focused: the text must not move
	cut := func(v string) string {
		var out []string
		for _, ln := range strings.Split(v, "\n") {
			out = append(out, ansi.Cut(ln, 2, 400))
		}
		return strings.Join(out, "\n")
	}
	if cut(ansi.Strip(l.View())) != cut(plain) {
		t.Fatal("the cursor changed the text of the screen")
	}
}

func TestTheCursorOnABlankLineAndOnAWideCharacterIsDrawnWithoutChangingTheWidth(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	a := NewAssistantText("m", md)
	a.Finish("para\n\n你好 world")
	l := NewList(&e.st)
	l.Reset([]Item{a})
	l.SetSize(30, 8)
	l.Focused = true
	base := strings.Split(ansi.Strip(l.View()), "\n")
	l.SetCursor(Cell{0, 1, 0})
	rows := strings.Split(l.View(), "\n")
	if got := reverseText(rows[1]); len(got) != 1 || got[0] != " " {
		t.Fatalf("a blank line gets a one-cell cursor: %q", got)
	}
	l.SetCursor(Cell{0, 2, 0})
	rows = strings.Split(l.View(), "\n")
	if got := reverseText(rows[2]); len(got) != 1 || got[0] != "你" {
		t.Fatalf("a wide character is one cell of two columns: %q", got)
	}
	for i, r := range rows {
		if ansi.StringWidth(r) > ansi.StringWidth(base[i]) && strings.TrimSpace(base[i]) != "" {
			t.Fatalf("row %d got wider: %d > %d", i, ansi.StringWidth(r), ansi.StringWidth(base[i]))
		}
	}
	if len(rows) != len(base) {
		t.Fatal("the row count changed")
	}
}
