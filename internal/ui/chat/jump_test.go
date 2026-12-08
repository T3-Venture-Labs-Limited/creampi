package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

// idx is the position of the item with this id.
func (l *List) idx(t *testing.T, id string) int {
	t.Helper()
	i, ok := l.byID[id]
	if !ok {
		t.Fatalf("no item %s", id)
	}
	return i
}

func focusOn(l *List, id string, line int) {
	l.Focused = true
	l.SetCursor(Cell{Idx: l.byID[id], Line: line, Col: 0})
}

// A turn is a prompt, a note, two tool rows, a second note, two tool rows and the answer.
func noteTurn(e *env, height int) *List {
	return scene(e, 100, height, "u:why", "t:first note", "r:a", "r:b", "t:second note", "r:c", "r:d", "t:the answer")
}

func TestOneKeyGoesFromThePromptStraightToTheAnswerAndTheSmallestStepStopsAtEveryNote(t *testing.T) {
	e := newEnv()
	l := noteTurn(e, 40)
	focusOn(l, "u0", 0)
	press(l, vimkeys.NextAnswer)
	if c := at(l); c.Idx != l.idx(t, "t7") || c.Line != 0 {
		t.Fatalf("] from the prompt: %+v", c)
	}
	focusOn(l, "u0", 0)
	var stops []string
	for i := 0; i < 3; i++ {
		press(l, vimkeys.NextText)
		stops = append(stops, l.items[at(l).Idx].ID())
	}
	if strings.Join(stops, ",") != "t1,t4,t7" {
		t.Errorf(") three times: %v", stops)
	}
	// and back: ( stops on the notes too, [ skips them
	press(l, vimkeys.PrevText)
	if l.items[at(l).Idx].ID() != "t4" {
		t.Errorf("( from the answer: %s", l.items[at(l).Idx].ID())
	}
	press(l, vimkeys.PrevAnswer)
	if l.items[at(l).Idx].ID() != "u0" {
		t.Errorf("[ skips the notes: %s", l.items[at(l).Idx].ID())
	}
}

func TestBracesGoFromPromptToPromptAndStopAtTheEnds(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 60, "u:one", "t:note", "r:a", "t:answer one", "u:two", "t:note", "r:b", "t:answer two", "u:three", "t:answer three")
	focusOn(l, "t9", 0)
	press(l, vimkeys.PrevPrompt)
	if got := l.items[at(l).Idx].ID(); got != "u8" {
		t.Fatalf("{ from the third answer: %s", got)
	}
	press(l, vimkeys.PrevPrompt)
	if got := l.items[at(l).Idx].ID(); got != "u4" {
		t.Fatalf("{ again: %s", got)
	}
	press(l, vimkeys.NextPrompt)
	if got := l.items[at(l).Idx].ID(); got != "u8" {
		t.Errorf("}: %s", got)
	}
	press(l, vimkeys.NextPrompt)
	if got := l.items[at(l).Idx].ID(); got != "u8" || at(l).Line != 0 {
		t.Errorf("} at the last prompt stays: %s", got)
	}
	focusOn(l, "u0", 0)
	before := at(l)
	press(l, vimkeys.PrevPrompt)
	if at(l) != before {
		t.Errorf("{ at the first prompt moves the cursor to %+v", at(l))
	}
}

func TestTheCursorStaysAtTheLastAnswerWhenThereIsNoNextOne(t *testing.T) {
	e := newEnv()
	l := noteTurn(e, 40)
	focusOn(l, "t7", 0)
	before := at(l)
	press(l, vimkeys.NextAnswer, vimkeys.NextText, vimkeys.NextPrompt)
	if at(l) != before {
		t.Errorf("the cursor moved to %+v", at(l))
	}
}

func TestBackwardJumpsGoToTheStartOfThisTextBeforeThePreviousOne(t *testing.T) {
	e := newEnv()
	long := strings.TrimSuffix(strings.Repeat("a line of the answer\n\n", 12), "\n")
	l := scene(e, 100, 40, "u:why", "t:note", "r:a", "t:"+long)
	ans := l.idx(t, "t3")
	focusOn(l, "t3", 10)
	press(l, vimkeys.PrevAnswer)
	if c := at(l); c.Idx != ans || c.Line != 0 {
		t.Fatalf("[ from the middle of the answer: %+v", c)
	}
	press(l, vimkeys.PrevAnswer)
	if c := at(l); c.Idx != l.idx(t, "u0") {
		t.Fatalf("[ again goes to the prompt (the note is skipped): %+v", c)
	}
	focusOn(l, "t3", 4)
	press(l, vimkeys.PrevText)
	if c := at(l); c.Idx != ans || c.Line != 0 {
		t.Errorf("( from inside: %+v", c)
	}
	// inside a tool row nothing is "this piece": it goes to the previous text
	focusOn(l, "t:r2", 0)
	press(l, vimkeys.PrevText)
	if l.items[at(l).Idx].ID() != "t1" {
		t.Errorf("( from a tool row: %s", l.items[at(l).Idx].ID())
	}
}

func TestATallAnswerIsShownFromItsStartTwoRowsBelowTheTop(t *testing.T) {
	e := newEnv()
	var long []string
	for i := 0; i < 80; i++ {
		long = append(long, fmt.Sprintf("line %d of the answer", i))
	}
	l := scene(e, 100, 30, "u:why", "t:note", "r:a", "t:"+strings.Join(long, "\n\n"))
	focusOn(l, "u0", 0)
	l.ScrollToTop() // the answer starts on screen, but its end is far below
	press(l, vimkeys.NextAnswer)
	c := at(l)
	if c.Idx != l.idx(t, "t3") || c.Line != 0 {
		t.Fatalf("the cursor is at %+v", c)
	}
	if row := l.lineRow(lineRef{c.Idx, c.Line}); row != scrollMargin {
		t.Errorf("the first line is on row %d, want %d", row, scrollMargin)
	}
	if !strings.Contains(screenOf(l), "line 0 of the answer") {
		t.Errorf("the answer's start is not on screen:\n%s", screenOf(l))
	}
	// a short answer that fits below its first line only moves the view as far as the cursor needs
	short := scene(e, 100, 30, "u:why", "t:note", "r:a", "t:short answer")
	focusOn(short, "u0", 0)
	short.ScrollToTop()
	press(short, vimkeys.NextAnswer)
	if idx, line := short.Offset(); idx != 0 || line != 0 {
		t.Errorf("the view moved for a short answer that fits: %d.%d", idx, line)
	}
}

func TestFoldedNotesAreSkippedByTheJumps(t *testing.T) {
	e := newEnv()
	l := noteTurn(e, 40)
	l.FoldTurns()
	focusOn(l, "u0", 0)
	press(l, vimkeys.NextText)
	if got := l.items[at(l).Idx].ID(); got != "t7" {
		t.Errorf(") over a folded turn: %s", got)
	}
	// open the fold: the notes are stops again
	l.SetExpanded(l.summaryID(t), true)
	focusOn(l, "u0", 0)
	press(l, vimkeys.NextText)
	if got := l.items[at(l).Idx].ID(); got != "t1" {
		t.Errorf(") over an open turn: %s", got)
	}
}

func TestJumpsAreOnlyForTextNotForToolRowsReasoningOrRules(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 40, "u:go", "k:thinking", "r:a", "k:more thinking", "t:answer")
	focusOn(l, "u0", 0)
	press(l, vimkeys.NextText)
	if got := l.items[at(l).Idx].ID(); got != "t4" {
		t.Errorf(") stops on %s: reasoning and tool rows are not text", got)
	}
}
