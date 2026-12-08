package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// scene builds a list from a script: "u:" a prompt, "t:" a text that has finished, "s:" a text still streaming, "r:" a
// finished tool call, "k:" a thinking block that has finished. Items are numbered by their place, so a test can name them.
func scene(e *env, width, height int, script ...string) *List {
	st := e.st
	l := NewList(&st)
	l.SetSize(width, height)
	md := render.NewMarkdown(theme.Charm())
	for i, sp := range script {
		kind, body, _ := strings.Cut(sp, ":")
		id := fmt.Sprintf("%s%d", kind, i)
		switch kind {
		case "u":
			l.Append(NewUser(id, body))
		case "t", "s":
			a := NewAssistantText(id, md)
			if kind == "t" {
				a.Finish(body)
			} else {
				a.Append(body)
			}
			l.Append(a)
		case "r":
			r := e.row(id, "read", `{"path":"`+body+`"}`)
			r.Start()
			r.End("ok", false, 1000, nil)
			l.Append(r)
		case "k":
			l.Append(NewThoughtDone(id, e.clock, body))
		}
	}
	return l
}

func noteIDs(l *List) []string {
	var out []string
	for i, it := range l.Items() {
		if l.isNoteAt(i) {
			out = append(out, it.ID())
		}
	}
	return out
}

func TestATextIsANoteWhenAToolCallOfTheSameTurnFollowsIt(t *testing.T) {
	e := newEnv()
	for name, tc := range map[string]struct {
		script []string
		notes  []string
	}{
		"notes and an answer": {[]string{"u:go", "t:first", "r:a", "r:b", "t:second", "r:c", "t:the answer"}, []string{"t1", "t4"}},
		"ends on a tool":      {[]string{"u:go", "t:first", "r:a"}, []string{"t1"}},
		"a stopped turn":      {[]string{"u:go", "t:only text"}, nil},
		"text still arriving": {[]string{"u:go", "r:a", "s:typing"}, nil},
		"the turns are apart": {[]string{"u:one", "t:first", "r:a", "t:answer one", "u:two", "t:answer two"}, []string{"t1"}},
		"no text at all":      {[]string{"u:go", "r:a", "r:b"}, nil},
		"an empty text":       {[]string{"u:go", "t:", "r:a"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := scene(e, 100, 40, tc.script...)
			if got := strings.Join(noteIDs(l), ","); got != strings.Join(tc.notes, ",") {
				t.Errorf("notes %q, want %q", got, strings.Join(tc.notes, ","))
			}
			// history gives the same answer as the live turn
			again := NewList(&e.st)
			again.SetSize(100, 40)
			again.Reset(l.Items())
			if got := strings.Join(noteIDs(again), ","); got != strings.Join(tc.notes, ",") {
				t.Errorf("after a reset: notes %q, want %q", got, strings.Join(tc.notes, ","))
			}
		})
	}
}

func TestTextThatIsStreamingIsAnAnswerAndBecomesANoteWhenAToolCallFollows(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 30, "u:go", "s:I will read the code")
	if strings.Contains(ansi.Strip(l.View()), "›") || len(noteIDs(l)) != 0 {
		t.Fatalf("streaming text is an answer:\n%s", ansi.Strip(l.View()))
	}
	before := ansi.Strip(l.View())
	r := e.row("r1", "read", `{"path":"a.go"}`)
	r.Start()
	l.Append(r)
	out := ansi.Strip(l.View())
	if !strings.Contains(out, "│ › I will read the code") {
		t.Fatalf("a tool call makes it a note:\n%s\nbefore:\n%s", out, before)
	}
	if len(noteIDs(l)) != 1 {
		t.Errorf("notes %v", noteIDs(l))
	}
}

func TestANoteIsDrawnOnTheRailBehindAMarkWithNoBlankLineAroundIt(t *testing.T) {
	e := newEnv()
	l := scene(e, 60, 40, "u:go", "r:a", "t:First paragraph of the note\n\nSecond paragraph that is long enough to wrap over more than one row of this narrow view.", "r:b", "t:the answer")
	out := ansi.Strip(l.View())
	lines := strings.Split(out, "\n")
	first := -1
	for i, ln := range lines {
		if strings.Contains(ln, "› First paragraph") {
			first = i
		}
	}
	if first < 1 {
		t.Fatalf("no note:\n%s", out)
	}
	if !strings.HasPrefix(strings.TrimLeft(lines[first], " "), "│ › First paragraph of the note") {
		t.Errorf("the first line is on the rail behind the mark: %q", lines[first])
	}
	for _, ln := range lines[first+1 : first+6] {
		tr := strings.TrimSpace(ln)
		if tr == "" {
			t.Errorf("a blank line inside the note's block:\n%s", out)
		}
	}
	for i, ln := range lines {
		if strings.Contains(ln, "Second paragraph") && !strings.HasPrefix(strings.TrimLeft(ln, " "), "│   Second paragraph") {
			t.Errorf("row %d: a later paragraph keeps the rail and aligns under the text: %q", i, ln)
		}
		if ansi.StringWidth(ln) > 60+Gutter+BarWidth {
			t.Errorf("row %d is %d wide", i, ansi.StringWidth(ln))
		}
	}
	if !strings.HasPrefix(strings.TrimLeft(lines[first-1], " "), "│") { // the tool row above, then the rail
		t.Errorf("the line above the note carries the rail: %q", lines[first-1])
	}
	golden.RequireEqual(t, []byte(out+"\n"))
}

func TestANoteIsOneStepDimmerThanTheAnswerAndUsesTheSameMarkdown(t *testing.T) {
	e := newEnv()
	l := scene(e, 80, 30, "u:go", "t:Plain words with `code` and **bold**.", "r:a", "t:Plain words with `code` and **bold**.")
	_ = l.View()
	note, ans := l.lines(1), l.lines(3)
	if strings.Join(note, "\n") == strings.Join(ans, "\n") {
		t.Fatal("the note and the answer are drawn the same")
	}
	subtle := fgEscape(theme.Charm().FgSubtle)
	full := fgEscape(theme.Charm().Fg)
	nt, at := strings.Join(note, "\n"), strings.Join(ans, "\n")
	if !strings.Contains(nt, subtle) || strings.Contains(nt, full) {
		t.Errorf("the note uses the subtle colour and not the full one")
	}
	if !strings.Contains(at, full) || strings.Contains(at, subtle) {
		t.Errorf("the answer uses the full colour and not the subtle one")
	}
	// the Markdown is rendered: no asterisks or backticks are left
	if p := ansi.Strip(nt); strings.Contains(p, "**") || strings.Contains(p, "`") {
		t.Errorf("the note shows Markdown source: %q", p)
	}
}

// fgEscape is the SGR parameters a colour is drawn with in true colour.
func fgEscape(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func TestTheTextLayerSkipsTheMarkOfANoteAndOnlyThatMark(t *testing.T) {
	e := newEnv()
	l := scene(e, 60, 40, "u:go", "t:I will read it first.\n\nThen the build.", "r:a", "t:› a quote that starts with the mark", "r:b", "t:› an answer that keeps its mark")
	_ = l.View()
	if got := l.TextOf(1, 0); got != "I will read it first." {
		t.Errorf("the note's first line is %q", got)
	}
	if got := l.TextOf(1, 2); got != "Then the build." {
		t.Errorf("a later paragraph is %q", got)
	}
	if got := l.TextOf(3, 0); got != "› a quote that starts with the mark" {
		t.Errorf("only the note's own mark is skipped: %q", got)
	}
	if got := l.TextOf(5, 0); got != "› an answer that keeps its mark" {
		t.Errorf("a reply that starts with the mark keeps it: %q", got)
	}
	// the cursor at the start of the line is on the first letter, never on the mark or the rail
	l.Focused = true
	l.SetCursor(Cell{Idx: 1, Line: 0, Col: 0})
	c, _ := l.Cursor()
	tl, _ := l.TextLineAt(1, 0)
	if c.Col != tl.Start || string([]rune(l.plainLine(1, 0))[c.Col]) != "I" {
		t.Errorf("the cursor is at column %d, on %q", c.Col, string([]rune(l.plainLine(1, 0))[c.Col]))
	}
	// the copy of the whole item is its text: no mark, no rail
	if got := l.items[1].(*AssistantText).CopyText(); strings.ContainsAny(got, "›│") {
		t.Errorf("copy holds decoration: %q", got)
	}
	// the wrap of a long line is still known as a wrap, with the prefix not counted as text
	long := scene(e, 40, 40, "u:go", "t:"+strings.Repeat("word ", 14), "r:a", "t:end")
	_ = long.View()
	first, last := long.LogicalLine(1, 0)
	if last <= first {
		t.Errorf("a long note is one logical line over several rows: %d..%d", first, last)
	}
}

func TestANotesCopyOfALineHasNoMarkAndTheMessageWindowDrawsItAsPlainText(t *testing.T) {
	e := newEnv()
	l := scene(e, 60, 30, "u:go", "t:I will read it first.", "r:a", "t:done")
	_ = l.View()
	// the window renders the item itself: an answer-style text with no rail
	got := ansi.Strip(strings.Join(l.items[1].Render(60, &e.st, true), "\n"))
	if strings.Contains(got, "│") || strings.Contains(got, "›") {
		t.Errorf("the item on its own carries the note's decoration: %q", got)
	}
}

func TestAFinishedTurnFoldsItsNotesAndReasoningWithItsToolsAndCountsTheNotes(t *testing.T) {
	e := newEnv()
	script := []string{"u:go", "t:I will read the code first.", "r:a", "r:b", "k:thinking about it", "t:Now the build.", "r:c", "r:d", "t:All done."}
	l := scene(e, 100, 40, script...)
	if n := l.FoldTurns(); n != 1 {
		t.Fatalf("folded %d turns", n)
	}
	out := ansi.Strip(l.View())
	if !strings.Contains(out, "▸ 4 tools · 2 notes · read 4") {
		t.Fatalf("the summary counts tools and notes:\n%s", out)
	}
	for _, gone := range []string{"I will read the code first.", "Now the build.", "thinking", "✓ read"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q is still on screen:\n%s", gone, out)
		}
	}
	if !strings.Contains(out, "All done.") || !strings.Contains(out, "go") {
		t.Errorf("the prompt and the answer stay:\n%s", out)
	}
	// the turn reads: prompt, one line of work, answer
	var content []string
	for _, ln := range strings.Split(out, "\n") {
		if strings.TrimSpace(ln) != "" {
			content = append(content, strings.TrimSpace(ln))
		}
	}
	if len(content) != 3 {
		t.Errorf("%d lines: %q", len(content), content)
	}
	// opening it shows tools and notes in their order
	l.SetExpanded(l.summaryID(t), true)
	open := ansi.Strip(l.View())
	order := []string{"I will read the code first.", "✓ read a", "✓ read b", "Now the build.", "✓ read c", "✓ read d"}
	at := -1
	for _, want := range order {
		i := strings.Index(open, want)
		if i < 0 || i < at {
			t.Fatalf("%q is missing or out of order:\n%s", want, open)
		}
		at = i
	}
	if !strings.Contains(open, "│ › I will read the code first.") {
		t.Errorf("an opened note is still a note:\n%s", open)
	}
}

func (l *List) summaryID(t *testing.T) string {
	t.Helper()
	for _, it := range l.items {
		if s, ok := it.(*TurnSummary); ok {
			return s.ID()
		}
	}
	t.Fatal("no summary")
	return ""
}

func TestATurnWithoutNotesSaysNothingAboutNotesAndAFailedToolKeepsTheNotesOnScreen(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 30, "u:go", "r:a", "r:b", "r:c", "t:the answer")
	l.FoldTurns()
	if out := ansi.Strip(l.View()); !strings.Contains(out, "▸ 3 tools · read 3") || strings.Contains(out, "note") {
		t.Errorf("no notes, no mention:\n%s", out)
	}

	// a failed tool: nothing folds, and the notes are drawn as notes
	st := e.st
	f := NewList(&st)
	f.SetSize(100, 30)
	md := render.NewMarkdown(theme.Charm())
	f.Append(NewUser("u", "go"))
	n := NewAssistantText("n", md)
	n.Finish("a note before the failure")
	f.Append(n)
	for i, fail := range []bool{false, true} {
		r := e.row(fmt.Sprintf("x%d", i), "read", `{"path":"a"}`)
		r.Start()
		r.End("boom", fail, 10, nil)
		f.Append(r)
	}
	a := NewAssistantText("a", md)
	a.Finish("the answer")
	f.Append(a)
	if got := f.FoldTurns(); got != 0 {
		t.Fatalf("a turn with a failed tool folded")
	}
	if out := ansi.Strip(f.View()); !strings.Contains(out, "│ › a note before the failure") {
		t.Errorf("the note stays on screen as a note:\n%s", out)
	}
}

func TestSwitchingFoldingOffBringsTheNotesBack(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 40, "u:go", "t:a note", "r:a", "r:b", "t:answer")
	l.FoldTurns()
	if strings.Contains(ansi.Strip(l.View()), "a note") {
		t.Fatal("the note should be folded")
	}
	l.UnfoldAll()
	out := ansi.Strip(l.View())
	if !strings.Contains(out, "│ › a note") || strings.Contains(out, "▸") {
		t.Errorf("unfolded:\n%s", out)
	}
}

func TestANoteBeforeTheFirstToolFoldsToo(t *testing.T) {
	e := newEnv()
	l := scene(e, 100, 40, "u:go", "t:note first", "r:a", "r:b", "t:answer")
	l.FoldTurns()
	items := l.Items()
	if _, ok := items[1].(*TurnSummary); !ok {
		t.Fatalf("the summary sits where its first member was: %T", items[1])
	}
}
