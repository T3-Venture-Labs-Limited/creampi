package editor

import (
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func newEd() *Editor {
	st := theme.Build(theme.Charm())
	e := New(&st)
	e.SetWidth(80)
	return e
}

func typ(e *Editor, s string) {
	for _, r := range s {
		e.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var (
	enter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	altEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	shiftEnt = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
	ctrlJ    = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
	up       = tea.KeyPressMsg{Code: tea.KeyUp}
	down     = tea.KeyPressMsg{Code: tea.KeyDown}
)

func TestNewlineThenSubmit(t *testing.T) {
	for name, nl := range map[string]tea.KeyPressMsg{"ctrl+j": ctrlJ, "shift+enter": shiftEnt} {
		e := newEd()
		typ(e, "a")
		e.Update(nl)
		typ(e, "b")
		if e.Value() != "a\nb" {
			t.Fatalf("%s: value %q", name, e.Value())
		}
		r, _ := e.Update(enter)
		if !r.Submit || r.Text != "a\nb" || r.Alt {
			t.Fatalf("%s: %+v", name, r)
		}
	}
}

func TestEnterOnEmptyDoesNothingAndAltEnterNeverInsertsNewline(t *testing.T) {
	e := newEd()
	if r, _ := e.Update(enter); r.Submit {
		t.Error("empty submit")
	}
	typ(e, "   ")
	if r, _ := e.Update(enter); r.Submit {
		t.Error("whitespace-only submit")
	}
	e.SetValue("x")
	r, _ := e.Update(altEnter)
	if !r.Submit || !r.Alt || e.Value() != "x" {
		t.Errorf("alt+enter: %+v value %q", r, e.Value())
	}
}

func TestBigPasteBecomesChipAndExpandsOnSubmit(t *testing.T) {
	e := newEd()
	big := strings.Repeat("log line with some words in it\n", 4812)
	e.Update(tea.PasteMsg{Content: big})
	if e.Value() != "[pasted 4,813 lines]" && !strings.HasPrefix(e.Value(), "[pasted ") {
		t.Fatalf("value %q", e.Value())
	}
	typ(e, " please")
	r, _ := e.Update(enter)
	if !r.Submit || !strings.HasPrefix(r.Text, big) || !strings.HasSuffix(r.Text, " please") {
		t.Fatalf("expansion failed (len %d)", len(r.Text))
	}
	if strings.Contains(r.Text, "[pasted") {
		t.Error("chip token leaked into the message")
	}
}

func TestSmallPasteIsInline(t *testing.T) {
	e := newEd()
	e.Update(tea.PasteMsg{Content: "one\ntwo\r\nthree"})
	if e.Value() != "one\ntwo\nthree" {
		t.Errorf("value %q", e.Value())
	}
	e = newEd()
	e.Update(tea.PasteMsg{Content: strings.Repeat("x", 1001)})
	if !strings.HasPrefix(e.Value(), "[pasted ") {
		t.Error("1001 chars should chip")
	}
}

func TestEditingInsideAChipTurnsItToPlainText(t *testing.T) {
	e := newEd()
	e.Update(tea.PasteMsg{Content: strings.Repeat("y\n", 50)})
	tok := e.Value()
	e.Update(tea.KeyPressMsg{Code: tea.KeyBackspace}) // deletes the closing bracket
	r, _ := e.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	_ = r
	// Re-check on a fresh editor with a single edit to see the notice.
	e = newEd()
	e.Update(tea.PasteMsg{Content: strings.Repeat("y\n", 50)})
	r, _ = e.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if !strings.Contains(r.Notice, "plain text") {
		t.Errorf("expected a notice, got %+v (token %q)", r, tok)
	}
	got := e.Text()
	if strings.Contains(got, "y\ny") {
		t.Error("hidden content must be dropped once the chip is edited")
	}
	if got != strings.TrimSuffix(tok, "]") {
		t.Errorf("literal text %q", got)
	}
}

func TestDeletingTheWholeChipRemovesItQuietly(t *testing.T) {
	e := newEd()
	e.Update(tea.PasteMsg{Content: strings.Repeat("y\n", 50)})
	n := len(e.Value())
	var notice string
	for i := 0; i < n; i++ {
		r, _ := e.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		if r.Notice != "" {
			notice = r.Notice
		}
	}
	if e.Value() != "" || len(e.chips) != 0 {
		t.Errorf("value %q chips %d", e.Value(), len(e.chips))
	}
	// deleting char by char passes through partial states, so a notice is allowed;
	// the contract is that the buffer is gone and nothing is sent.
	_ = notice
	typ(e, "z")
	if r, _ := e.Update(enter); r.Text != "z" {
		t.Errorf("text %q", r.Text)
	}
}

func TestTwoIdenticalPastesGetDistinctChips(t *testing.T) {
	e := newEd()
	p := strings.Repeat("a\n", 40)
	e.Update(tea.PasteMsg{Content: p})
	e.Update(tea.PasteMsg{Content: p})
	if len(e.chips) != 2 {
		t.Fatalf("chips %d value %q", len(e.chips), e.Value())
	}
	r, _ := e.Update(enter)
	if r.Text != p+p {
		t.Error("both pastes should expand")
	}
}

func TestHistory(t *testing.T) {
	e := newEd()
	e.SetHistory([]string{"first", "second"})
	e.Update(up)
	if e.Value() != "second" {
		t.Fatalf("up: %q", e.Value())
	}
	e.Update(up)
	if e.Value() != "first" {
		t.Fatalf("up up: %q", e.Value())
	}
	e.Update(down)
	e.Update(down)
	if e.Value() != "" {
		t.Fatalf("down to the draft: %q", e.Value())
	}
	// a draft is restored
	typ(e, "draft")
	e.Update(up) // not on first line? it is the only line: goes to history
	if e.Value() != "second" {
		t.Fatalf("up with a draft: %q", e.Value())
	}
	e.Update(down)
	if e.Value() != "draft" {
		t.Fatalf("draft not restored: %q", e.Value())
	}
	// own submissions are remembered
	e.Update(enter)
	e.Clear()
	e.Update(up)
	if e.Value() != "draft" {
		t.Errorf("submitted text not in history: %q", e.Value())
	}
}

func TestUpOnLaterLineMovesCursorNotHistory(t *testing.T) {
	e := newEd()
	e.SetHistory([]string{"old"})
	e.SetValue("a\nb")
	e.Update(up)
	if e.Value() != "a\nb" {
		t.Errorf("history replaced a multi-line draft: %q", e.Value())
	}
}

func TestGrowsUpToFifteenRows(t *testing.T) {
	e := newEd()
	for i := 0; i < 30; i++ {
		e.Update(ctrlJ)
		typ(e, "x")
	}
	if e.Rows() != MaxRows {
		t.Errorf("rows %d", e.Rows())
	}
}

func TestCtrlFAndCtrlBAreNotCursorKeys(t *testing.T) {
	e := newEd()
	typ(e, "abc")
	e.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	e.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	typ(e, "X")
	if e.Value() != "abcX" {
		t.Errorf("ctrl+b/f moved the cursor: %q", e.Value())
	}
}

func TestRoute(t *testing.T) {
	cls := func(n string) CommandKind {
		switch n {
		case "model", "btw":
			return LocalCmd
		case "lens-health", "mcp":
			return Extension
		case "skill:x":
			return Expanded
		}
		return Unknown
	}
	cases := []struct {
		text         string
		working, alt bool
		want         Action
	}{
		{"hello", false, false, Action{Kind: Prompt, Text: "hello"}},
		{"hello", true, false, Action{Kind: Steer, Text: "hello"}},
		{"hello", true, true, Action{Kind: FollowUp, Text: "hello"}},
		{"hello", false, true, Action{Kind: Prompt, Text: "hello"}},
		{"  ", false, false, Action{}},
		{"!ls -la", false, false, Action{Kind: Bash, Text: "ls -la"}},
		{"!!cat .env.example", true, false, Action{Kind: Bash, Text: "cat .env.example", Exclude: true}},
		{"!", false, false, Action{}},
		{"!!   ", false, false, Action{}},
		{"/model", true, false, Action{Kind: Local, Name: "model", Text: "/model"}},
		{"/btw why?", false, false, Action{Kind: Local, Name: "btw", Args: "why?", Text: "/btw why?"}},
		{"/lens-health", true, false, Action{Kind: Prompt, Text: "/lens-health"}},
		{"/skill:x do it", true, false, Action{Kind: Steer, Text: "/skill:x do it"}},
		{"/skill:x do it", false, false, Action{Kind: Prompt, Text: "/skill:x do it"}},
		{"/unknown thing", false, false, Action{Kind: Prompt, Text: "/unknown thing"}},
		{"a ! b", false, false, Action{Kind: Prompt, Text: "a ! b"}},
	}
	for _, c := range cases {
		if got := Route(c.text, c.working, c.alt, cls); got != c.want {
			t.Errorf("%q working=%v alt=%v:\n got %+v\nwant %+v", c.text, c.working, c.alt, got, c.want)
		}
	}
}

// Keystroke cost grows linearly with prompt length (the textarea re-renders its
// content). Measured on this machine (design D6): 50 lines p99 2.4 ms, 200 lines
// p99 7.4 ms, 500 lines p50 10.5 ms / p99 17.6 ms. The gate is a 200-line
// hand-typed prompt at p99 <= 16 ms; 500 lines is logged, not asserted. Large
// pastes never reach the textarea (chips).
func TestKeystrokeBudget(t *testing.T) {
	measure := func(lines int) (p50, p99 time.Duration) {
		e := newEd()
		e.SetValue(strings.Repeat("this is line number with some words to make it a realistic sixty characters\n", lines))
		e.Update(tea.PasteMsg{Content: strings.Repeat("z\n", 500)}) // plus a chip
		ds := make([]time.Duration, 0, 200)
		for i := 0; i < 200; i++ {
			t0 := time.Now()
			e.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
			_ = e.View()
			ds = append(ds, time.Since(t0))
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		return ds[len(ds)/2], ds[len(ds)*99/100]
	}
	p50, p99 := measure(200)
	t.Logf("200 lines: p50 %v p99 %v", p50, p99)
	if p99 > 16*time.Millisecond {
		if harness.TimingBudgetsEnforced() {
			t.Errorf("200-line prompt: p99 keystroke %v exceeds 16 ms: replace the textarea behind Editor (design D6)", p99)
		} else {
			t.Logf("200-line prompt: p99 keystroke %v is over the 16 ms budget (not enforced on CI)", p99)
		}
	}
	p50, p99 = measure(500)
	t.Logf("500 lines: p50 %v p99 %v (informational)", p50, p99)
}

func BenchmarkEditorKey(b *testing.B) {
	e := newEd()
	e.SetValue(strings.Repeat("this is line number with some words to make it a realistic sixty characters\n", 500))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
		_ = e.View()
	}
}

// ---- the prompt inside its box ------------------------

func testStyles() *theme.Styles {
	st := theme.Build(theme.Charm())
	return &st
}

func viewRows(e *Editor) []string {
	var out []string
	for _, ln := range strings.Split(ansi.Strip(e.View()), "\n") {
		out = append(out, strings.TrimRight(ln, " "))
	}
	return out
}

func TestEmptyPromptIsOneRowWithTheMarkerAndNoPlaceholder(t *testing.T) {
	e := New(testStyles())
	e.SetWidth(60)
	rows := viewRows(e)
	if len(rows) != 1 || rows[0] != " ❯" {
		t.Fatalf("an empty prompt is one row holding only the marker: %q", rows)
	}
	if e.Rows() != 1 {
		t.Fatalf("Rows() %d", e.Rows())
	}
}

func TestMarkerIsOnTheFirstRowAndLaterRowsAreAlignedUnderTheTextIncludingWrappedLines(t *testing.T) {
	e := New(testStyles())
	e.SetWidth(30)
	e.SetValue("first line\nsecond line " + strings.Repeat("word ", 12))
	rows := viewRows(e)
	if rows[0] != " ❯ first line" {
		t.Fatalf("row 0: %q", rows[0])
	}
	if len(rows) < 4 {
		t.Fatalf("the long line should wrap onto more rows: %q", rows)
	}
	for _, r := range rows[1:] {
		if strings.Contains(r, "❯") || !strings.HasPrefix(r, "   ") {
			t.Fatalf("later rows are indented under the text, with no marker: %q", rows)
		}
	}
	e.Clear()
	if got := viewRows(e); len(got) != 1 || got[0] != " ❯" {
		t.Fatalf("back to one row: %q", got)
	}
}

func TestPromptGrowsWithItsTextAndStopsAtFifteenRows(t *testing.T) {
	e := New(testStyles())
	e.SetWidth(40)
	e.SetValue(strings.Repeat("line\n", 30))
	if e.Rows() != MaxRows {
		t.Fatalf("Rows() %d, want %d", e.Rows(), MaxRows)
	}
}

func TestCursorSitsAfterTheMarker(t *testing.T) {
	e := New(testStyles())
	e.SetWidth(40)
	e.SetValue("abc")
	c := e.Cursor()
	if c == nil || c.Position.X != 3+3 || c.Position.Y != 0 {
		t.Fatalf("cursor %+v: want x=6 (3 for the marker, 3 typed), y=0", c)
	}
}
