package dialog

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func styles() *theme.Styles { s := theme.Build(theme.Charm()); return &s }

func sample() Frame {
	return Frame{
		Title: "Commands", Tabs: []string{"Commands", "Skills", "Prompts"}, Tab: 0,
		ShowFilter: true, Filter: "comp",
		Items: []Item{
			{Label: "Compact session", Hint: "creampi"},
			{Label: "Copy last reply", Hint: "creampi"},
			{Label: "anthropic", Header: true},
			{Label: "claude-sonnet", Hint: "200k"},
		},
		Cursor: 0,
		Help:   "↑↓ choose  enter select  esc close",
	}
}

func TestFrameGolden(t *testing.T) {
	got := ansi.Strip(Render(sample(), 48, styles()))
	golden.RequireEqual(t, []byte(got))
	if !strings.Contains(got, "Commands") || !strings.Contains(got, "╱") || !strings.Contains(got, "/ comp") || !strings.Contains(got, "esc clears") {
		t.Fatalf("frame missing parts:\n%s", got)
	}
	if !strings.Contains(got, "Compact session") || !strings.Contains(got, "creampi") {
		t.Fatalf("row or hint missing:\n%s", got)
	}
}

func TestScrollbarWhenTheListOverflows(t *testing.T) {
	f := sample()
	f.Items = nil
	for i := 0; i < 12; i++ {
		f.Items = append(f.Items, Item{Label: "item", Hint: "h"})
	}
	f.Cursor = 10
	raw := Render(f, 40, styles())
	if !strings.Contains(raw, "┃") {
		t.Fatal("overflowing list should show a scrollbar")
	}
}

func TestStackRestoresFocusAndEditorText(t *testing.T) {
	var s Stack
	s.Open(sample(), keys.Editor, "half written")
	s.Open(Frame{Title: "Models"}, keys.Dialog, "half written")
	if s.Len() != 2 || s.Top().Title != "Models" {
		t.Fatalf("top %+v len %d", s.Top(), s.Len())
	}
	focus, text, ok := s.Close()
	if !ok || focus != keys.Dialog || text != "half written" || s.Top().Title != "Commands" {
		t.Fatalf("first close focus=%v text=%q top=%v", focus, text, s.Top())
	}
	focus, text, ok = s.Close()
	if !ok || focus != keys.Editor || text != "half written" || s.Len() != 0 {
		t.Fatalf("second close focus=%v text=%q len=%d", focus, text, s.Len())
	}
	if _, _, ok := s.Close(); ok {
		t.Fatal("close on an empty stack should report it")
	}
}

func TestMoveSkipsHeaders(t *testing.T) {
	f := sample()
	f.Move(1)
	it, ok := f.Selected()
	if !ok || it.Label != "Copy last reply" {
		t.Fatalf("got %+v", it)
	}
	f.Move(1)
	it, _ = f.Selected()
	if it.Label != "claude-sonnet" {
		t.Fatalf("header was selectable: %+v", it)
	}
}

// ---- large frames -------------------------------------

func longFrame(n int) Frame {
	f := Frame{Title: "Settings", Large: true, Help: "↑↓ move · esc close"}
	for i := 0; i < n; i++ {
		if i%10 == 0 {
			f.Items = append(f.Items, Item{Label: "Section", Header: true})
		}
		f.Items = append(f.Items, Item{Label: "row", Hint: "value"})
	}
	return f
}

func TestSizeSmallStaysAPickerAndLargeGrowsWithTheScreen(t *testing.T) {
	if w, _ := Size(Frame{}, 150, 46); w != 64 {
		t.Fatalf("a small frame is %d wide", w)
	}
	cases := []struct{ sw, sh, wantW, wantH int }{
		{80, 24, 70, 20},   // never below the minimum, never past the screen
		{150, 46, 120, 39}, // capped width, 85% height
		{250, 60, 120, 40}, // capped both ways
		{100, 30, 85, 25},
	}
	for _, c := range cases {
		w, h := Size(Frame{Large: true}, c.sw, c.sh)
		if w != c.wantW || h != c.wantH {
			t.Errorf("%dx%d: got %dx%d want %dx%d", c.sw, c.sh, w, h, c.wantW, c.wantH)
		}
		if w > c.sw-2 || h > c.sh-2 {
			t.Errorf("%dx%d: %dx%d does not fit", c.sw, c.sh, w, h)
		}
	}
}

func TestLargeFrameShowsManyRowsAndFitsItsHeight(t *testing.T) {
	f := longFrame(60)
	out := RenderBox(&f, 150, 46, styles())
	lines := strings.Split(ansi.Strip(out), "\n")
	_, h := Size(f, 150, 46)
	if len(lines) > h {
		t.Fatalf("%d rows, wanted at most %d", len(lines), h)
	}
	rows := 0
	for _, l := range lines {
		if strings.Contains(l, "value") {
			rows++
		}
	}
	if rows < 25 {
		t.Fatalf("only %d rows of settings visible in a 150x46 terminal", rows)
	}
	if !strings.Contains(out, "┃") {
		t.Fatal("a list longer than the window needs a scroll bar")
	}
	if w := ansi.StringWidth(strings.Split(out, "\n")[0]); w < 100 {
		t.Fatalf("window is %d wide", w)
	}
}

// The highlight must not stick to the bottom edge when the user moves up.
func TestMovingUpDoesNotJumpTheList(t *testing.T) {
	f := longFrame(80)
	RenderBox(&f, 150, 46, styles())
	for i := 0; i < 50; i++ { // far down
		f.Move(1)
		RenderBox(&f, 150, 46, styles())
	}
	before := f.scroll
	f.Move(-1)
	RenderBox(&f, 150, 46, styles())
	if f.scroll != before {
		t.Fatalf("one step up moved the window from %d to %d", before, f.scroll)
	}
	// going up through the window keeps it still until the highlight reaches the top edge
	for i := 0; i < 5; i++ {
		f.Move(-1)
		RenderBox(&f, 150, 46, styles())
	}
	if f.scroll != before {
		t.Fatalf("scrolled to %d after 6 steps up inside the window (was %d)", f.scroll, before)
	}
	for i := 0; i < 80; i++ { // all the way up
		f.Move(-1)
		RenderBox(&f, 150, 46, styles())
	}
	if f.scroll != 0 {
		t.Fatalf("at the top the window should start at 0, got %d", f.scroll)
	}
}

func TestSectionHeaderStaysInViewWhenTheHighlightReachesTheTop(t *testing.T) {
	f := longFrame(40)
	for i := 0; i < 30; i++ {
		f.Move(1)
		RenderBox(&f, 150, 46, styles())
	}
	// walk up until the window has to scroll
	for i := 0; i < 40; i++ {
		f.Move(-1)
		RenderBox(&f, 150, 46, styles())
		if f.scroll > 0 && f.Items[f.scroll].Header == false && f.Items[f.scroll-1].Header {
			t.Fatalf("the header just above the first visible row was cut off at scroll %d", f.scroll)
		}
	}
}

func TestDetailPaneSitsBesideTheListWhenWideAndUnderItWhenNarrow(t *testing.T) {
	f := Frame{Title: "Memory", Large: true, Items: []Item{{Label: "MEMORY.md", Hint: "68 B"}}, Preview: []string{"first line of the file", "second line"}}
	wide := ansi.Strip(RenderBox(&f, 200, 50, styles()))
	var hit string
	for _, l := range strings.Split(wide, "\n") {
		if strings.Contains(l, "MEMORY.md") {
			hit = l
		}
	}
	if !strings.Contains(hit, "│") || !strings.Contains(wide, "first line of the file") {
		t.Fatalf("wide: detail not beside the list:\n%s", wide)
	}
	if !strings.Contains(hit, "first line of the file") {
		t.Fatalf("wide: the detail should be on the list row's line:\n%s", hit)
	}
	narrow := ansi.Strip(RenderBox(&f, 90, 40, styles()))
	if !strings.Contains(narrow, "first line of the file") {
		t.Fatal("narrow: the detail must still be shown, under the list")
	}
	for _, l := range strings.Split(narrow, "\n") {
		if strings.Contains(l, "MEMORY.md") && strings.Contains(l, "first line") {
			t.Fatal("narrow: the detail should not be beside the list")
		}
	}
}

func TestDetailPaneScrolls(t *testing.T) {
	f := Frame{Title: "Memory", Large: true, Items: []Item{{Label: "a"}}}
	for i := 0; i < 80; i++ {
		f.Preview = append(f.Preview, "content line")
	}
	f.Preview[79] = "THE END"
	RenderBox(&f, 200, 40, styles())
	f.DetailScroll = 1000 // far past the end: clamped to the last page
	out := ansi.Strip(RenderBox(&f, 200, 40, styles()))
	if !strings.Contains(out, "THE END") || !strings.Contains(out, "↑ more") {
		t.Fatalf("scrolled to the end:\n%s", out)
	}
}

func TestLargeFrameGolden(t *testing.T) {
	f := Frame{Title: "Settings", Large: true, Sub: "save to [User] Project", Help: "↑↓ move · / search · esc close",
		Items: []Item{
			{Label: "Appearance", Header: true}, {Label: "Theme", Hint: "charm ›"}, {Label: "Sidebar layout", Hint: "sidebar ›"},
			{Label: "Session", Header: true}, {Label: "Thinking level", Hint: "medium · default"}, {Label: "Auto-compaction", Hint: "on"},
		},
		Cursor: 1, Preview: []string{"Theme", "The colours creampi draws with."}}
	golden.RequireEqual(t, []byte(ansi.Strip(RenderBox(&f, 130, 30, styles()))))
}

func TestLargeWindowKeepsItsHeightWhateverTheListHolds(t *testing.T) {
	short := Frame{Title: "S", Large: true, Items: []Item{{Label: "one"}}}
	long := longFrame(80)
	a := strings.Count(RenderBox(&short, 150, 46, styles()), "\n")
	b := strings.Count(RenderBox(&long, 150, 46, styles()), "\n")
	if a != b {
		t.Fatalf("heights differ: %d vs %d", a, b)
	}
}

// ---- hit-testing for the mouse -------------------------

func TestHitFindsTheListRowUnderAPointInTheBox(t *testing.T) {
	st := styles()
	f := Frame{Title: "T", Tabs: []string{"A", "B"}, ShowFilter: true, Large: true}
	for i := 0; i < 60; i++ {
		f.Items = append(f.Items, Item{Label: fmt.Sprintf("row %02d", i)})
	}
	box := RenderBox(&f, 140, 40, st)
	lines := strings.Split(ansi.Strip(box), "\n")
	for y, ln := range lines { // find where each row really is, then ask Hit
		for i := 0; i < 60; i++ {
			if strings.Contains(ln, fmt.Sprintf("│ row %02d", i)) {
				x := strings.Index(ln, fmt.Sprintf("row %02d", i))
				row, inList, _ := f.Hit(x, y)
				if !inList || row != i {
					t.Fatalf("row %d drawn at (%d,%d): Hit says row %d list=%v", i, x, y, row, inList)
				}
			}
		}
	}
	if _, inList, _ := f.Hit(0, 0); inList {
		t.Fatal("the border is not a list row")
	}
	if _, inList, _ := f.Hit(5, 2); inList {
		t.Fatal("the tab line is not a list row")
	}
}

func TestHitFollowsTheScrollAndReportsThePane(t *testing.T) {
	st := styles()
	f := Frame{Title: "T", Large: true, Preview: []string{"detail"}}
	for i := 0; i < 80; i++ {
		f.Items = append(f.Items, Item{Label: fmt.Sprintf("item %02d", i)})
	}
	f.Cursor = 70 // scrolls the list down
	box := RenderBox(&f, 150, 40, st)
	lines := strings.Split(ansi.Strip(box), "\n")
	found := false
	for y, ln := range lines {
		if x := strings.Index(ln, "item 70"); x >= 0 {
			found = true
			if row, inList, _ := f.Hit(x, y); !inList || row != 70 {
				t.Fatalf("after scrolling: row %d list=%v", row, inList)
			}
			if _, _, pane := f.Hit(len(ln)-8, y); !pane {
				t.Fatalf("a point in the detail pane should say so: %q", ln)
			}
		}
	}
	if !found {
		t.Fatal("row 70 was not drawn")
	}
}

func TestSelectItemSkipsHeaders(t *testing.T) {
	f := Frame{Items: []Item{{Label: "H", Header: true}, {Label: "a"}, {Label: "b"}}}
	if f.SelectItem(0) {
		t.Fatal("a header cannot be highlighted")
	}
	if !f.SelectItem(2) || f.Cursor != 1 {
		t.Fatalf("cursor %d", f.Cursor)
	}
}

// The stripes after the title run to the right edge of the box, whatever its width.
func TestTitleStripesFillTheWidthAt60And160Columns(t *testing.T) {
	for _, w := range []int{60, 160} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			got := ansi.Strip(Render(sample(), w, styles()))
			lines := strings.Split(got, "\n")
			title := lines[1] // below the top border
			inner := strings.TrimSuffix(strings.TrimPrefix(title, "│ "), " │")
			stripes := strings.Count(inner, "╱")
			if want := ansi.StringWidth(strings.TrimRight(inner, " ")) - len("Commands") - 1; stripes != want {
				t.Fatalf("%d stripes, want %d (the rest of the line):\n%q", stripes, want, title)
			}
			if !strings.HasSuffix(strings.TrimRight(inner, " "), "╱") || ansi.StringWidth(strings.TrimRight(inner, " ")) < w-6 {
				t.Fatalf("the stripes stop short of the edge at %d columns:\n%q", w, title)
			}
			for i, ln := range lines {
				if ansi.StringWidth(ln) != w {
					t.Fatalf("row %d is %d wide, not %d: %q", i, ansi.StringWidth(ln), w, ln)
				}
			}
			golden.RequireEqual(t, []byte(got))
		})
	}
}

func TestATitleAsWideAsTheBoxHasNoStripesAndDoesNotOverflow(t *testing.T) {
	f := sample()
	f.Title = strings.Repeat("W", 60)
	got := ansi.Strip(Render(f, 30, styles()))
	for i, ln := range strings.Split(got, "\n") {
		if ansi.StringWidth(ln) > 30 {
			t.Fatalf("row %d overflows: %q", i, ln)
		}
	}
}

func TestSearchFieldGoldens(t *testing.T) {
	idle := sample()
	idle.Filter = ""
	kept := sample() // a filter typed earlier, search idle
	typing := sample()
	typing.Searching = true
	for name, f := range map[string]Frame{"idle-empty": idle, "idle-kept": kept, "searching": typing} {
		t.Run(name, func(t *testing.T) {
			got := ansi.Strip(Render(f, 48, styles()))
			golden.RequireEqual(t, []byte(got))
		})
	}
	if got := ansi.Strip(Render(idle, 48, styles())); !strings.Contains(got, "/ to search") || strings.Contains(got, "▌") {
		t.Fatalf("idle empty search:\n%s", got)
	}
	if got := ansi.Strip(Render(typing, 48, styles())); !strings.Contains(got, "/ comp▌") {
		t.Fatalf("searching shows a cursor:\n%s", got)
	}
}

func TestSearchKeyTypesBackspacesMovesAndEscKeepsTheFilter(t *testing.T) {
	f := sample()
	f.Filter, f.Searching = "", true
	for _, k := range []string{"a", "b", "space", "c"} {
		if !f.SearchKey(k) {
			t.Fatalf("%q was not handled", k)
		}
	}
	if f.Filter != "ab c" {
		t.Fatalf("filter %q", f.Filter)
	}
	f.SearchKey("backspace")
	if f.Filter != "ab " || !f.Searching {
		t.Fatalf("after backspace: %q searching %v", f.Filter, f.Searching)
	}
	f.Cursor = 0
	f.SearchKey("down")
	f.SearchKey("ctrl+n")
	if f.Cursor != 2 { // three rows are selectable: the header is skipped
		t.Fatalf("down moved to %d", f.Cursor)
	}
	f.SearchKey("ctrl+p")
	f.SearchKey("up")
	if f.Cursor != 0 {
		t.Fatalf("up moved to %d", f.Cursor)
	}
	if f.SearchKey("enter") || f.SearchKey("tab") || f.SearchKey("ctrl+r") {
		t.Fatal("enter, tab and other keys belong to the caller")
	}
	f.SearchKey("esc")
	if f.Searching || f.Filter != "ab " {
		t.Fatalf("esc: searching %v filter %q", f.Searching, f.Filter)
	}
}

func TestSearchCannotStartWithASpaceAndBackspaceOnAnEmptyFilterLeavesIt(t *testing.T) {
	f := sample()
	f.Filter, f.Searching = "", true
	f.SearchKey("space")
	if f.Filter != "" {
		t.Fatalf("filter %q", f.Filter)
	}
	f.SearchKey("backspace")
	if f.Searching {
		t.Fatal("backspace on an empty search should leave it")
	}
}

func TestStartSearchOnlyWhereThereIsASearchField(t *testing.T) {
	f := Frame{Title: "x", Items: []Item{{Label: "a"}}}
	f.StartSearch()
	if f.Searching {
		t.Fatal("a frame without a search field cannot search")
	}
	in := Frame{Title: "x", ShowFilter: true, Input: true}
	in.StartSearch()
	if in.Searching {
		t.Fatal("an input frame types into its field already")
	}
	g := sample()
	g.StartSearch()
	if !g.Searching {
		t.Fatal("a frame with a search field starts searching")
	}
}

func TestFirstLastAndHalfPage(t *testing.T) {
	f := Frame{Title: "x"}
	for i := 0; i < 30; i++ {
		f.Items = append(f.Items, Item{Label: fmt.Sprint("row", i)})
	}
	Render(f, 40, styles()) // a value render does not keep the list height; use the box
	RenderBox(&f, 100, 40, styles())
	f.Last()
	if f.Cursor != 29 {
		t.Fatalf("last: %d", f.Cursor)
	}
	f.First()
	if f.Cursor != 0 {
		t.Fatalf("first: %d", f.Cursor)
	}
	f.Half(1)
	if f.Cursor != 4 { // the box shows 8 rows
		t.Fatalf("half page down: %d", f.Cursor)
	}
	f.Half(-1)
	f.Half(-1)
	if f.Cursor != 0 {
		t.Fatalf("half page up stops at the top: %d", f.Cursor)
	}
}
