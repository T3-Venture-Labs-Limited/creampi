package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func filledList(width int, lines ...string) *List {
	e := newEnv()
	l := NewList(&e.st)
	var items []Item
	for i, ln := range lines {
		items = append(items, NewAssistant("m"+itoa(i), ln))
	}
	l.Reset(items)
	l.SetSize(width, 20)
	return l
}

func itoa(i int) string { return strings.Repeat("x", 0) + string(rune('0'+i)) }

func TestSelectionOneLineAndSeveral(t *testing.T) {
	l := filledList(40, "alpha beta gamma", "delta epsilon")
	a := Cell{Idx: 0, Line: 0, Col: 6}
	b := Cell{Idx: 0, Line: 0, Col: 10}
	l.SetSelection(&a, &b)
	if got := l.SelectedText(); got != "beta" {
		t.Fatalf("one line: %q", got)
	}
	b = Cell{Idx: 1, Line: 0, Col: 5}
	l.SetSelection(&a, &b)
	if got := l.SelectedText(); got != "beta gamma\ndelta" {
		t.Fatalf("several lines: %q", got)
	}
	// a backwards drag gives the same text
	l.SetSelection(&b, &a)
	if got := l.SelectedText(); got != "beta gamma\ndelta" {
		t.Fatalf("backwards: %q", got)
	}
}

func TestSelectionWideCharacters(t *testing.T) {
	l := filledList(40, "ab 你好 cd")
	a, b := Cell{Idx: 0, Line: 0, Col: 3}, Cell{Idx: 0, Line: 0, Col: 7}
	l.SetSelection(&a, &b)
	if got := l.SelectedText(); got != "你好" {
		t.Fatalf("wide: %q", got)
	}
}

func TestSelectionOverlayDoesNotChangeTheLayout(t *testing.T) {
	l := filledList(40, "alpha beta gamma", "delta epsilon zeta")
	plain := l.View()
	a, b := Cell{Idx: 0, Line: 0, Col: 2}, Cell{Idx: 1, Line: 0, Col: 4}
	l.SetSelection(&a, &b)
	marked := l.View()
	if strings.Count(plain, "\n") != strings.Count(marked, "\n") {
		t.Fatal("the overlay changed the row count")
	}
	for i, ln := range strings.Split(ansi.Strip(marked), "\n") {
		want := strings.Split(ansi.Strip(plain), "\n")[i]
		if ln != want {
			t.Fatalf("row %d changed:\n got %q\nwant %q", i, ln, want)
		}
	}
	golden.RequireEqual(t, []byte(ansi.Strip(marked)))
}

func TestSelectionClears(t *testing.T) {
	l := filledList(40, "alpha")
	a, b := Cell{Idx: 0, Line: 0, Col: 0}, Cell{Idx: 0, Line: 0, Col: 3}
	l.SetSelection(&a, &b)
	if !l.HasMouseSelection() {
		t.Fatal("not highlighted")
	}
	l.ClearMouseSelection()
	if l.HasMouseSelection() || l.SelectedText() != "" {
		t.Fatal("not cleared")
	}
}

func TestCellAtMapsTheViewport(t *testing.T) {
	l := filledList(40, "alpha beta gamma", "second line", "third line")
	c, ok := l.CellAt(0, 4)
	if !ok || c.Idx != 0 || c.Line != 0 || c.Col != 4 {
		t.Fatalf("cell %v ok=%v", c, ok)
	}
	c2, ok2 := l.CellAt(2, 2)
	if !ok2 {
		t.Fatalf("row 2 not mapped: %v", c2)
	}
	a, b := Cell{Idx: 0, Line: 0, Col: 0}, Cell{Idx: 0, Line: 0, Col: 5}
	l.SetSelection(&a, &b)
	if got := l.SelectedText(); got != "alpha" {
		t.Fatalf("selected %q", got)
	}
}
