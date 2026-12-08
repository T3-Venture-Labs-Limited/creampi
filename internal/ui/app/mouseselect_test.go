package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// hilite shows the reverse-video runs of a rendered screen as ⟦…⟧ and drops every other colour,
// so a test (and a golden) can see exactly which cells are highlighted.
func hilite(s string) string {
	var out strings.Builder
	rev := false
	last := 0
	set := func(on bool) {
		if on != rev {
			if on {
				out.WriteString("⟦")
			} else {
				out.WriteString("⟧")
			}
			rev = on
		}
	}
	for _, loc := range sgr.FindAllStringIndex(s, -1) {
		txt := s[last:loc[0]]
		out.WriteString(txt)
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
		// a highlight that starts or ends between two cells of text is marked there
		set(on)
		last = loc[1]
	}
	out.WriteString(s[last:])
	set(false)
	return out.String()
}

// replyModel is a conversation holding one Markdown reply, at w×h, with a recording clipboard.
func replyModel(w, h int, markdown string) (*Model, *string) {
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	a := chat.NewAssistantText("a1", m.md)
	a.Finish(markdown)
	m.list.Append(a)
	var copied string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
	}
	m.Render()
	return m, &copied
}

// rowOf finds the screen row that holds text.
func rowOf(m *Model, text string) int {
	for y, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, text) {
			return y
		}
	}
	return -1
}

// dragText drags from the first character of `from` (on its row) to the end of the row of
// `to` (past the text, into the padding), then releases and runs the copy.
func dragText(m *Model, from, to string) {
	l := m.Layout()
	y1, y2 := rowOf(m, from), rowOf(m, to)
	row := strings.Split(screen(m), "\n")[y1]
	x1 := ansi.StringWidth(row[:strings.Index(row, from)]) // a screen column, not a byte offset
	x2 := l.Chat.Max.X - 1
	if cmd := dragSelect(m, x1, y1, x2, y2); cmd != nil {
		m.Update(cmd())
	}
}

const wrappedPara = "A paragraph of plain words that is long enough that the chat has to wrap it onto a second and a third line at this width, so a drag over it crosses soft wraps."

func TestDragOverAWrappedParagraphCopiesOneLineWithoutPadding(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		m, copied := replyModel(sz[0], sz[1], wrappedPara)
		first := strings.Fields(wrappedPara)[0]
		dragText(m, first, "drag over it crosses soft wraps.")
		if *copied != wrappedPara {
			t.Fatalf("%dx%d: copied %q\nwant   %q", sz[0], sz[1], *copied, wrappedPara)
		}
		hl := hilite(m.Render())
		if !strings.Contains(hl, "⟦") {
			t.Fatalf("nothing highlighted:\n%s", hl)
		}
		for y, ln := range strings.Split(hl, "\n") {
			for _, seg := range regexp.MustCompile("⟦([^⟧]*)⟧").FindAllStringSubmatch(ln, -1) {
				if seg[1] != strings.TrimSpace(seg[1]) {
					t.Errorf("%dx%d row %d: highlight %q has padding", sz[0], sz[1], y, seg[1])
				}
			}
			if i := strings.Index(ln, "⟦"); i >= 0 && ansi.StringWidth(ln[:i]) < chat.Gutter {
				t.Errorf("%dx%d row %d: highlight starts inside the gutter: %q", sz[0], sz[1], y, ln)
			}
		}
	}
}

func TestDragOverAListKeepsOneLinePerItem(t *testing.T) {
	m, copied := replyModel(100, 30, "- first item of the list\n- second item of the list\n- third item of the list")
	dragText(m, "• first item", "third item of the list")
	want := "• first item of the list\n• second item of the list\n• third item of the list"
	if *copied != want {
		t.Fatalf("copied %q\nwant   %q", *copied, want)
	}
}

func TestDragPartOfALineCopiesJustThatPart(t *testing.T) {
	m, copied := replyModel(100, 30, "alpha beta gamma delta")
	l := m.Layout()
	y := rowOf(m, "alpha")
	if cmd := dragSelect(m, l.Chat.Min.X+chat.Gutter+6, y, l.Chat.Min.X+chat.Gutter+10, y); cmd != nil {
		m.Update(cmd())
	}
	if *copied != "beta" {
		t.Fatalf("copied %q", *copied)
	}
	if hl := hilite(m.Render()); !strings.Contains(hl, "alpha ⟦beta⟧ gamma") {
		t.Fatalf("the highlight should be exactly the word:\n%s", hl)
	}
}

func TestNestedListAndCodeKeepTheirIndentationAndLeaveTheMarginOut(t *testing.T) {
	m, copied := replyModel(100, 30, "- outer\n  - inner\n\n```go\nfunc main() {\n    run()\n}\n```")
	dragText(m, "• outer", "}")
	want := "• outer\n  • inner\n\nfunc main() {\n    run()\n}"
	if *copied != want {
		t.Fatalf("copied %q\nwant   %q", *copied, want)
	}
}

func TestParagraphsStayParagraphsAndTwoMessagesStayTwoLines(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.list.Append(chat.NewUser("u", "a question that\nspans two lines of the source"))
	a := chat.NewAssistantText("a", m.md)
	a.Finish("First paragraph.\n\nSecond paragraph.")
	m.list.Append(a)
	var copied string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/x", nil }, Run: func(_ string, _ []string, in string) error { copied = in; return nil }}
	m.Render()
	dragText(m, "a question that", "Second paragraph.")
	want := "a question that\nspans two lines of the source\nFirst paragraph.\n\nSecond paragraph."
	if copied != want {
		t.Fatalf("copied %q\nwant   %q", copied, want)
	}
}

func TestAKeyPressClearsAMouseHighlightButNotAKeyboardOne(t *testing.T) {
	m, _ := replyModel(100, 30, "alpha beta")
	l := m.Layout()
	y := rowOf(m, "alpha")
	dragSelect(m, l.Chat.Min.X+chat.Gutter, y, l.Chat.Min.X+chat.Gutter+4, y)
	if !m.list.HasMouseSelection() {
		t.Fatal("no mouse highlight")
	}
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.list.HasSelection() {
		t.Fatal("a key did not clear the mouse highlight")
	}
	a := chat.Cell{Idx: 0, Line: 0, Col: 0}
	b := chat.Cell{Idx: 0, Line: 0, Col: 4}
	m.list.SetVisual(a, b, false)
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !m.list.HasVisual() {
		t.Fatal("a key cleared a keyboard selection: its own motion keys must not")
	}
}

func TestMouseHighlightGoldens(t *testing.T) {
	cases := map[string]struct{ md, from, to string }{
		"paragraph": {wrappedPara, "A", "drag over it crosses soft wraps."},
		"list":      {"- first item of the list that is long enough to wrap onto a second line\n- second item\n- third item of the list", "• first item", "third item"},
	}
	for name, c := range cases {
		for _, sz := range [][2]int{{100, 30}, {60, 15}} {
			t.Run(fmt.Sprintf("%s-%dx%d", name, sz[0], sz[1]), func(t *testing.T) {
				m, _ := replyModel(sz[0], sz[1], c.md)
				plainBefore := strings.Split(ansi.Strip(m.Render()), "\n")
				dragText(m, c.from, c.to)
				m.toast = "" // the "copied" toast is not part of what is being checked
				after := m.Render()
				plainAfter := strings.Split(ansi.Strip(after), "\n")
				if len(plainAfter) != len(plainBefore) {
					t.Fatalf("the highlight changed the row count: %d → %d", len(plainBefore), len(plainAfter))
				}
				for i := range plainAfter {
					if ansi.StringWidth(plainAfter[i]) != ansi.StringWidth(plainBefore[i]) || plainAfter[i] != plainBefore[i] {
						t.Fatalf("the highlight changed row %d: %q → %q", i, plainBefore[i], plainAfter[i])
					}
				}
				golden.RequireEqual(t, []byte(hilite(after)))
			})
		}
	}
}

func TestTripleClickSelectsTheWholeWrappedLineNotOneScreenRow(t *testing.T) {
	m, copied := replyModel(60, 20, wrappedPara+"\n\nA second paragraph that stays out of it.")
	l := m.Layout()
	y := rowOf(m, "width, so a drag") // the middle of the wrapped paragraph
	x := l.Chat.Min.X + chat.Gutter + 3
	click := func() {
		if cmd := dragSelect(m, x, y, x, y); cmd != nil {
			m.Update(cmd())
		}
	}
	click()
	click()
	click()
	if *copied != wrappedPara {
		t.Fatalf("a triple click copied %q\nwant %q", *copied, wrappedPara)
	}
	if hl := hilite(m.Render()); strings.Contains(hl, "second paragraph") && strings.Contains(strings.SplitN(hl, "second paragraph", 2)[0], "⟦") && !strings.Contains(strings.SplitN(hl, "second paragraph", 2)[0], "⟧") {
		t.Fatalf("the highlight leaked into the next paragraph:\n%s", hl)
	}
}
