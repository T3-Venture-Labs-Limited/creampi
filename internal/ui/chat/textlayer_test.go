package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// oneOfEveryItem builds a list with an item of each kind the transcript holds.
func oneOfEveryItem(e *env, md *render.Markdown) []Item {
	user := NewUser("u1", "a user message that is long enough that it has to wrap onto a second line at this width")
	asst := NewAssistant("a1", "plain assistant text that is long enough that it wraps onto a second line too")
	notice := NewNotice("n1", "extension", "a notice whose text is long enough to wrap onto another line at this width", false)
	bash := NewBash("b1", "ls -la", "total 0\nfile-one.txt and a very long second line of output that has to wrap at forty columns", 0, false, false)
	sum := NewSummary("s1", "compaction", "150k → 32k tokens", "the summary text that is long enough to wrap onto another line at this width")

	tool := e.row("t1", "bash", `{"command":"go test ./..."}`)
	tool.Start()
	tool.End("ok  \tpkg\t0.1s\nok  \tother\t0.2s", false, 1200, nil)

	think := NewThinking("th1", e.clock)
	think.Finish("reasoning that is long enough that it wraps onto a second line at this width")
	e.clock.ShowReasoning = true

	text := NewAssistantText("at1", md)
	text.Finish("# Heading\n\nA paragraph of **markdown** that is long enough that it wraps onto a second line.\n\n- one item that is long enough that it wraps onto a second line at this width\n- two\n\n```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\n\n> a quote that is long enough that it wraps onto a second line of the quote")
	return []Item{user, asst, notice, bash, sum, tool, think, text}
}

func TestTextLayerNeverIncludesDecorationOrPadding(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	for _, width := range []int{40, 60, 100} {
		l := NewList(&e.st)
		l.Reset(oneOfEveryItem(e, md))
		l.SetSize(width+Gutter, 200)
		for i := range l.Items() {
			l.SetExpanded(l.Items()[i].ID(), true)
		}
		for i, it := range l.Items() {
			ls := l.lines(i)
			tl := l.textLines(i)
			if len(tl) != len(ls)-1 {
				t.Fatalf("%s: %d text records for %d lines", it.ID(), len(tl), len(ls)-1)
			}
			for j, rec := range tl {
				plain := ansi.Strip(ls[j])
				w := ansi.StringWidth(plain)
				if rec.Empty() {
					continue
				}
				if rec.Start < 0 || rec.End > w || rec.Start >= rec.End {
					t.Fatalf("%s line %d: %+v outside the %d-wide line %q", it.ID(), j, rec, w, plain)
				}
				got := ansi.Cut(plain, rec.Start, rec.End)
				if got != strings.Trim(got, " ") { // a tab at the start of a code line is text, a space is padding
					t.Errorf("%s line %d at %d: the text %q has padding", it.ID(), j, width, got)
				}
				if first := []rune(got)[0]; isDecoration(first) {
					t.Errorf("%s line %d at %d: the text %q starts with a bar or border", it.ID(), j, width, got)
				}
				if last := []rune(got)[len([]rune(got))-1]; last == '─' {
					t.Errorf("%s line %d at %d: the text %q ends in a rule", it.ID(), j, width, got)
				}
			}
		}
	}
}

func TestDecorationOnTheLeftAndRulesOnTheRightAreNotText(t *testing.T) {
	for _, c := range []struct {
		line       string
		start, end int
		text       string
	}{
		{"│ hello there", 2, 13, "hello there"},
		{"  │ ● $ go test ./...   ", 4, 21, "● $ go test ./..."},
		{"\tprintln(1)", 0, ansi.StringWidth("\tprintln(1)"), "\tprintln(1)"},
		{"◇ fake-1 via fake in 3s ────────────", 0, 23, "◇ fake-1 via fake in 3s"},
		{"╭──────╮", 0, 0, ""},
		{"────────", 0, 0, ""},
		{"", 0, 0, ""},
		{"   ", 0, 0, ""},
		{"    indented code", 4, 17, "indented code"},
		{"• item │ with a bar inside", 0, 26, "• item │ with a bar inside"},
		{"你好 world  ", 0, 10, "你好 world"},
	} {
		got := deriveText(c.line)
		if c.text == "" {
			if !got.Empty() {
				t.Errorf("%q: %+v, want no text", c.line, got)
			}
			continue
		}
		if got.Start != c.start || got.End != c.end {
			t.Errorf("%q: %+v, want %d..%d", c.line, got, c.start, c.end)
		}
		if txt := ansi.Cut(ansi.Strip(c.line), got.Start, got.End); txt != c.text {
			t.Errorf("%q: text %q, want %q", c.line, txt, c.text)
		}
	}
}

func TestDrawingTheListBuildsNoTextLayerAndAskingBuildsItOnce(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	l := NewList(&e.st)
	l.Reset(oneOfEveryItem(e, md))
	l.SetSize(80, 30)
	for i := 0; i < 5; i++ {
		_ = l.View()
		l.ScrollBy(-2)
	}
	if l.TextBuilds() != 0 {
		t.Fatalf("drawing built %d text layers", l.TextBuilds())
	}
	l.textLines(0)
	l.textLines(0)
	l.textLines(0)
	if l.TextBuilds() != 1 {
		t.Fatalf("one item asked for three times built %d layers, want 1", l.TextBuilds())
	}
	// a change of the item (its version) builds it again; a width change builds it again
	u := l.Items()[0].(*TextItem)
	u.SetText(u.Text() + " changed")
	l.textLines(0)
	if l.TextBuilds() != 2 {
		t.Fatalf("after a change: %d builds, want 2", l.TextBuilds())
	}
	l.SetSize(60, 30)
	l.textLines(0)
	if l.TextBuilds() != 3 {
		t.Fatalf("after a resize: %d builds, want 3", l.TextBuilds())
	}
}

func TestAFoldedItemHasNoTextLayer(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	a := NewAssistant("a", "text")
	l.Reset([]Item{a, NewSummary("sum", "turn", "", "folded")})
	l.SetSize(40, 10)
	l.setFold("sum", []string{"a"})
	if got := l.textLines(0); got != nil {
		t.Fatalf("a folded item has lines: %+v", got)
	}
	l.SetExpanded("sum", true) // opening the summary shows its members again
	if got := l.textLines(0); len(got) != 1 {
		t.Fatalf("an item that is shown again has its lines back: %+v", got)
	}
}

func TestTextAtAnOutOfRangeLineIsNothing(t *testing.T) {
	e := newEnv()
	l := NewList(&e.st)
	l.Reset([]Item{NewAssistant("a", "one line")})
	l.SetSize(40, 10)
	if _, ok := l.TextLineAt(0, 5); ok {
		t.Fatal("line 5 does not exist")
	}
	if _, ok := l.TextLineAt(9, 0); ok {
		t.Fatal("item 9 does not exist")
	}
	if got := l.TextOf(0, 0); got != "one line" {
		t.Fatalf("%q", got)
	}
}

// ---- soft wraps through the list (tasks 1.2 and 1.3) ----

// joinedText is what copying every line of an item gives: soft lines joined to the line before.
func joinedText(l *List, idx int) []string {
	var out []string
	for j := range l.textLines(idx) {
		tl, _ := l.TextLineAt(idx, j)
		txt := l.TextOf(idx, j)
		if tl.Soft() && len(out) > 0 {
			sep := " "
			if tl.Wrap == render.WrapGlued {
				sep = ""
			}
			out[len(out)-1] += sep + txt
			continue
		}
		out = append(out, txt)
	}
	return out
}

func TestPlainItemsRecordTheirWrapsAt60And100Columns(t *testing.T) {
	e := newEnv()
	long := "the quick brown fox jumps over the lazy dog and keeps on running through the field until night falls"
	for _, width := range []int{60, 100} {
		user := NewUser("u", long+"\nsecond paragraph is short")
		asst := NewAssistant("a", long)
		notice := NewNotice("n", "extension", long, false)
		bash := NewBash("b", "make", long+"\nshort line", 0, false, false)
		sum := NewSummary("s", "compaction", "1k → 1k", long)
		l := NewList(&e.st)
		l.Reset([]Item{user, asst, notice, bash, sum})
		l.SetSize(width+Gutter, 100)
		l.SetExpanded("b", true)
		l.SetExpanded("s", true)

		for idx, want := range map[int][]string{
			0: {long, "second paragraph is short"},
			1: {long},
			2: {"[extension]", long},
			3: {"$ make", long, "short line"},
			4: {"◆ compaction 1k → 1k", long},
		} {
			got := joinedText(l, idx)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("item %d at %d columns:\n got %q\nwant %q", idx, width, got, want)
			}
		}
		// the break at a line break of the source is a break, whatever the width
		if tl, _ := l.TextLineAt(0, len(l.textLines(0))-1); tl.Soft() {
			t.Errorf("at %d columns the second paragraph of the user message must start a line", width)
		}
		// at 60 columns the long text really wraps, at 100 it may not: both give the same text
		if width == 60 && len(l.textLines(1)) < 2 {
			t.Fatal("the fixture should wrap at 60 columns")
		}
	}
}

func TestAWordTooLongForTheWidthIsJoinedWithoutASpace(t *testing.T) {
	e := newEnv()
	url := "https://example.com/a/very/long/url/that/cannot/break/anywhere/and/goes/on/and/on/forever"
	l := NewList(&e.st)
	l.Reset([]Item{NewUser("u", "see "+url+" for details")})
	l.SetSize(40+Gutter, 50)
	if got := joinedText(l, 0); len(got) != 1 || got[0] != "see "+url+" for details" {
		t.Fatalf("%q", got)
	}
	glued := false
	for j := range l.textLines(0) {
		if tl, _ := l.TextLineAt(0, j); tl.Wrap == render.WrapGlued {
			glued = true
		}
	}
	if !glued {
		t.Fatal("a cut word should be recorded as glued")
	}
}

func TestMarkdownRepliesRecordTheirWrapsThroughTheList(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	a := NewAssistantText("m", md)
	a.Finish("A paragraph of **bold** words that is long enough that it wraps onto a second and a third line at this width.\n\n- item one that is long enough that it wraps onto a second line\n- item two\n\n```\ncode that is long enough that it wraps onto a second line at this narrow width yes\n```")
	l := NewList(&e.st)
	l.Reset([]Item{a})
	l.SetSize(40+Gutter, 50)
	got := joinedText(l, 0)
	want := []string{
		"A paragraph of bold words that is long enough that it wraps onto a second and a third line at this width.",
		"",
		"• item one that is long enough that it wraps onto a second line",
		"• item two",
		"",
	}
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Fatalf("line %d: got %q, want %q (all: %q)", i, got, w, got)
		}
	}
	// the code stays one line per rendered line
	codeLines := 0
	for j := range l.textLines(0) {
		if strings.Contains(l.TextOf(0, j), "code that") || strings.Contains(l.TextOf(0, j), "second line at") || strings.Contains(l.TextOf(0, j), "narrow width") {
			if tl, _ := l.TextLineAt(0, j); tl.Soft() {
				t.Errorf("a line of code is joined: %q", l.TextOf(0, j))
			}
			codeLines++
		}
	}
	if codeLines < 2 {
		t.Fatalf("the code should have wrapped at 40 columns: %d lines", codeLines)
	}
}

func TestAForcedMismatchFallsBackToLinesOfTheirOwn(t *testing.T) {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	a := NewAssistantText("m", md)
	a.Finish("a paragraph that wraps because it is long enough to need more than one line here")
	l := NewList(&e.st)
	l.Reset([]Item{a})
	l.SetSize(30+Gutter, 50)
	if len(l.textLines(0)) < 2 {
		t.Fatal("the fixture should wrap")
	}
	// lines that are not a rendering of the item's text do not line up with the wide rendering
	other := []string{"totally different words altogether", "and nothing in common at all"}
	if got := a.SoftLines(l.width, l.Styles, false, other); got != nil {
		t.Fatalf("a mismatch must answer nil, got %v", got)
	}
	// and the layer, given no answer, treats every line as a line of its own and still has the text
	b := NewAssistantText("m2", md)
	b.Finish("a paragraph that wraps because it is long enough to need more than one line here")
	l2 := NewList(&e.st)
	l2.Reset([]Item{noSoft{b}})
	l2.SetSize(30+Gutter, 50)
	for j, tl := range l2.textLines(0) {
		if tl.Soft() {
			t.Fatalf("line %d is soft with no answer", j)
		}
	}
	if l2.TextOf(0, 0) == "" {
		t.Fatal("the lines still have their text")
	}
}

// noSoft is an item that cannot say anything about its wraps.
type noSoft struct{ Item }
