package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

type env struct {
	st    theme.Styles
	clock *Clock
	hl    *render.Highlighter
	now   time.Time
}

func newEnv() *env {
	e := &env{now: time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)}
	e.st = theme.Build(theme.Charm())
	e.clock = NewClock(&e.st)
	e.clock.Now = func() time.Time { return e.now }
	e.hl = render.NewHighlighter(theme.Charm())
	return e
}

func (e *env) row(id, name, args string) *ToolRow {
	r := NewToolRow(id, name, e.clock, e.hl)
	r.SetArgs(json.RawMessage(args))
	return r
}

func plain(ls []string) []byte { return []byte(ansi.Strip(strings.Join(ls, "\n")) + "\n") }

func TestBashRunningThenFailed(t *testing.T) {
	e := newEnv()
	r := e.row("c1", "bash", `{"command":"go test ./..."}`)
	r.Start()
	e.now = e.now.Add(3 * time.Second)
	running := ansi.Strip(strings.Join(r.Render(80, &e.st, false), "\n"))
	if !strings.Contains(running, "$ go test ./...") || strings.Contains(running, "bash") || !strings.Contains(running, "3s") {
		t.Fatalf("running row: %q", running)
	}
	if strings.ContainsAny(running, "✓×") {
		t.Fatal("running row must show a spinner, not a result icon")
	}
	r.End("FAIL: TestFoo\nexit status 1\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12\n\nCommand exited with code 1", true, 2400, nil)
	raw := strings.Join(r.Render(80, &e.st, false), "\n")
	got := ansi.Strip(raw)
	// the end of the output is shown (the first two lines are above the fold), and the exit code is in the header
	for _, want := range []string{"× $ go test ./... exit 1", "2.4s", "line12", "… 2 more lines"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(raw, "38;2;") { // error colour applied
		t.Error("no colour in error row")
	}
	if strings.Contains(got, "Command exited with code") {
		t.Errorf("the status paragraph is in the header, not the body:\n%s", got)
	}
	golden.RequireEqual(t, plain(r.Render(80, &e.st, false)))
}

func TestToolRowsGolden(t *testing.T) {
	e := newEnv()
	var all []string
	add := func(r *ToolRow) { all = append(all, r.Render(70, &e.st, false)...); all = append(all, "") }

	ok := e.row("a", "bash", `{"command":"ls","timeout":5}`)
	ok.Start()
	ok.End("a.go\nb.go", false, 12, nil)
	add(ok)

	pending := e.row("b", "read", `{"path":"internal/x.go","offset":10,"limit":50}`)
	add(pending)

	unknown := e.row("c", "mcp__github__search_issues", `{"query":"label:bug state:open","repo":"acme/app","perPage":100,"page":2,"sort":"updated"}`)
	unknown.Start()
	unknown.End("3 issues", false, 800, nil)
	add(unknown)

	grep := e.row("d", "grep", `{"pattern":"TODO","path":"internal"}`)
	grep.Start()
	grep.End("a.go:3:// TODO\nb.go:9:// TODO", false, 40, nil)
	add(grep)

	nested := e.row("d/1", "read", `{"path":"nested.txt"}`)
	nested.Start()
	nested.End("inner", false, 3, nil)
	add(nested)

	golden.RequireEqual(t, plain(all))
}

func TestBodyCollapsesToTenLinesAndExpands(t *testing.T) {
	e := newEnv()
	r := e.row("x", "bash", `{"command":"seq 1 20"}`)
	r.Start()
	var sb strings.Builder
	for i := 1; i <= 20; i++ {
		sb.WriteString(strings.Repeat("x", 3) + "\n")
	}
	r.End(sb.String(), false, 5, nil)
	c := r.Render(60, &e.st, false)
	if len(c) != 1+10+1 {
		t.Fatalf("collapsed rows: %d", len(c))
	}
	// bash shows the end of its output, so the hint sits above the lines it counts
	if !strings.Contains(ansi.Strip(c[1]), "… 10 more lines · space or click to expand") {
		t.Fatalf("hint: %q", ansi.Strip(c[1]))
	}
	if x := r.Render(60, &e.st, true); len(x) != 1+20 {
		t.Fatalf("expanded rows: %d", len(x))
	}
}

const goSrc = "package main\n\nimport \"fmt\"\n\n// main prints.\nfunc main() {\n\tfmt.Println(\"hi\", 42)\n}\n"

func TestReadHighlightsGoAndCachesTheLexer(t *testing.T) {
	e := newEnv()
	r := e.row("r", "read", `{"path":"main.go"}`)
	r.Start()
	r.End(goSrc, false, 2, nil)
	raw := strings.Join(r.Render(70, &e.st, true), "\n")
	if !strings.Contains(raw, "\x1b[38;2;") {
		t.Fatal("expected syntax colours")
	}
	if got := ansi.Strip(raw); !strings.Contains(got, `fmt.Println("hi", 42)`) {
		t.Fatalf("code text altered:\n%s", got)
	}
	golden.RequireEqual(t, plain(r.Render(70, &e.st, true)))
	n := e.hl.CachedLexers()
	e.hl.Lines("package x", "other.go")
	e.hl.Lines("package y", "third.go")
	if e.hl.CachedLexers() != n {
		t.Errorf("a second .go file looked up a new lexer (%d -> %d)", n, e.hl.CachedLexers())
	}
	if got := e.hl.Lines("hello\nworld", "notes.unknownext"); len(got) != 2 || got[0] != "hello" {
		t.Errorf("unknown type must pass through: %q", got)
	}
}

func TestWriteShowsContentHighlighted(t *testing.T) {
	e := newEnv()
	r := e.row("w", "write", `{"path":"a.py","content":"def f():\n    return 1\n"}`)
	r.Start()
	r.End("Wrote 2 lines", false, 3, nil)
	got := ansi.Strip(strings.Join(r.Render(60, &e.st, false), "\n"))
	if !strings.Contains(got, "write a.py") || !strings.Contains(got, "def f():") || strings.Contains(got, "content=") {
		t.Fatalf("write row:\n%s", got)
	}
}

func TestEditDiffUsesPiDiffWithLineNumbersAndColours(t *testing.T) {
	e := newEnv()
	r := e.row("e", "edit", `{"path":"a.go","edits":[{"oldText":"x := 1","newText":"x := 2"}]}`)
	r.Start()
	// while running: preview from the call itself (go-udiff), no line numbers
	prev := ansi.Strip(strings.Join(r.Render(60, &e.st, false), "\n"))
	if !strings.Contains(prev, "-x := 1") || !strings.Contains(prev, "+x := 2") {
		t.Fatalf("preview:\n%s", prev)
	}
	det := `{"diff":" 9 func f() {\n-10 \tx := 1\n+10 \tx := 2\n 11 \treturn x\n 12 }","firstChangedLine":10}`
	r.End("Successfully replaced 1 block(s) in a.go.", false, 7, json.RawMessage(det))
	raw := strings.Join(r.Render(60, &e.st, true), "\n")
	got := ansi.Strip(raw)
	if !strings.Contains(got, "edit a.go +1 −1") {
		t.Fatalf("header should carry the line counts:\n%s", got)
	}
	// a removed line has its old number only, an added line its new number only, context both
	for _, want := range []string{" 9  9  func f() {", "10    -", "   10 +", "11 11  "} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	// additions and deletions carry different colours
	add := lineWith(strings.Split(raw, "\n"), "x := 2")
	del := lineWith(strings.Split(raw, "\n"), "x := 1")
	if add == "" || del == "" || tintOf(add) == "" || tintOf(add) == tintOf(del) {
		t.Fatalf("add/del colours not distinct:\nadd=%q\ndel=%q", add, del)
	}
	golden.RequireEqual(t, plain(r.Render(60, &e.st, true)))
}

func lineWith(ls []string, s string) string {
	for _, l := range ls {
		if strings.Contains(ansi.Strip(l), s) {
			return l
		}
	}
	return ""
}

func colourOf(l string) string {
	i := strings.LastIndex(l, "\x1b[38;2;")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(l[i:], 'm')
	return l[i : i+j]
}

func TestSummaryRowsCollapse(t *testing.T) {
	e := newEnv()
	s := NewSummary("s", "compaction", "150k → ~32k tokens", "one\ntwo\nthree\nfour\nfive\nsix")
	c := ansi.Strip(strings.Join(s.Render(60, &e.st, false), "\n"))
	if !strings.Contains(c, "◆ compaction 150k → ~32k tokens") || !strings.Contains(c, "… 2 more lines") || strings.Contains(c, "six") {
		t.Fatalf("collapsed:\n%s", c)
	}
	if x := ansi.Strip(strings.Join(s.Render(60, &e.st, true), "\n")); !strings.Contains(x, "six") {
		t.Fatal("expanded must show all")
	}
	golden.RequireEqual(t, plain(s.Render(60, &e.st, false)))
}

func TestThinkingLabelsAndExpansion(t *testing.T) {
	e := newEnv()
	th := NewThinking("k", e.clock)
	th.Append("planning the approach")
	e.now = e.now.Add(4 * time.Second)
	live := ansi.Strip(strings.Join(th.Render(60, &e.st, false), "\n"))
	if !strings.Contains(live, "Thinking…") || !strings.Contains(live, "4s") {
		t.Fatalf("streaming label: %q", live)
	}
	if !th.Animating() {
		t.Fatal("must animate while streaming")
	}
	th.Finish("planning the approach, done")
	if th.Animating() {
		t.Fatal("must stop animating when done")
	}
	done := ansi.Strip(strings.Join(th.Render(60, &e.st, false), "\n"))
	if !strings.Contains(done, "Thought for 4.0s") || strings.Contains(done, "planning") {
		t.Fatalf("collapsed label: %q", done)
	}
	open := ansi.Strip(strings.Join(th.Render(60, &e.st, true), "\n"))
	if !strings.Contains(open, "planning the approach, done") {
		t.Fatalf("expanded text: %q", open)
	}
}

func TestThreeAnimatedItemsShareOneClockAndVersionTracksFrames(t *testing.T) {
	e := newEnv()
	a := e.row("a", "bash", `{"command":"x"}`)
	b := e.row("b", "bash", `{"command":"y"}`)
	th := NewThinking("k", e.clock)
	a.Start()
	b.Start()
	spin := func(ls []string) string { return strings.TrimPrefix(ansi.Strip(ls[0]), "│ ")[:3] }
	for i := 0; i < 6; i++ {
		la, lb, lt := a.Render(60, &e.st, false), b.Render(60, &e.st, false), th.Render(60, &e.st, false)
		if spin(la) != spin(lb) || spin(la) != spin(lt) {
			t.Fatalf("frame %d: spinners differ %q %q %q", i, spin(la), spin(lb), spin(lt))
		}
		v := a.Version()
		e.clock.Tick()
		if a.Version() == v {
			t.Fatal("an animating item's version must change with the frame")
		}
	}
	a.End("done", false, 1, nil)
	v := a.Version()
	e.clock.Tick()
	if a.Version() != v {
		t.Fatal("a finished item must not change with the frame")
	}
}

func TestCollapsedEditShowsTheChangeNotJustContext(t *testing.T) {
	e := newEnv()
	r := e.row("e2", "edit", `{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := 2"}]}`)
	r.Start()
	det := `{"diff":"  1 package x\n  2 \n  3 func f() int {\n- 4 \ta := 1\n+ 4 \ta := 2\n  5 \treturn a\n  6 }"}`
	r.End("ok", false, 2, json.RawMessage(det))
	got := ansi.Strip(strings.Join(r.Render(70, &e.st, false), "\n"))
	if !strings.Contains(got, "a := 1") || !strings.Contains(got, "a := 2") {
		t.Fatalf("collapsed diff hides the change:\n%s", got)
	}
}

// A tool is drawn by its own renderer, then by a known alias, then by the shape of
// its arguments (a pattern with a path is a search), and otherwise generically. A
// search renderer shows the pattern; the generic row would show the path first.
func TestRendererLookupGoesByNameThenAliasThenShapeThenGeneric(t *testing.T) {
	e := newEnv()
	const args = `{"pattern":"Spinner","path":"internal"}`
	for _, tc := range []struct{ name, args, want string }{
		{"grep", args, "Spinner in internal"},                                                         // its own name
		{"ffgrep", args, "Spinner in internal"},                                                       // alias of grep
		{"fffind", args, "Spinner in internal"},                                                       // alias of find
		{"ast_grep_search", args, "Spinner in internal"},                                              // alias of grep
		{"mcp__code__find_text", args, "Spinner in internal"},                                         // the shape of a search
		{"mcp__code__lookup", `{"path":"internal"}`, "internal"},                                      // generic: no pattern
		{"web_search", `{"search_queries":["charm crush","bubble tea"]}`, "charm crush · bubble tea"}, // alias of web
		{"bash", `{"command":"ls","path":"x"}`, "$ ls"},                                               // a name wins over the shape
	} {
		r := e.row("x", tc.name, tc.args)
		if got := r.renderer().main(r); got != tc.want {
			t.Errorf("%s: main %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestBashRowShowsTheDollarTheExitCodeAndTheEndOfTheOutput(t *testing.T) {
	e := newEnv()
	// the rows as plain text without the rail, so the first column is the status icon
	text := func(r *ToolRow) string {
		ls := r.Render(80, &e.st, false)
		for i := range ls {
			ls[i] = strings.TrimPrefix(ansi.Strip(ls[i]), "│ ")
		}
		return strings.Join(ls, "\n")
	}

	// a success: no exit marker, the tail of a long output
	var long strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&long, "step %d\n", i)
	}
	ok := e.row("a", "bash", `{"command":"make"}`)
	ok.Start()
	ok.End(long.String(), false, 900, nil)
	got := text(ok)
	if !strings.HasPrefix(got, "✓ $ make") || strings.Contains(got, "exit") {
		t.Errorf("success header:\n%s", got)
	}
	if !strings.Contains(got, "step 200") || strings.Contains(got, "step 1\n") || !strings.Contains(got, "… 190 more lines") {
		t.Errorf("a long output must show its last lines and say how many are above:\n%s", got)
	}

	// a failure: the exit code in the error colour, and not repeated in the body
	bad := e.row("b", "bash", `{"command":"go test ./..."}`)
	bad.Start()
	bad.End("--- FAIL: TestX\nFAIL\n\nCommand exited with code 1", true, 3000, nil)
	raw := strings.Join(bad.Render(80, &e.st, false), "\n")
	if !strings.Contains(ansi.Strip(raw), "× $ go test ./... exit 1") || strings.Contains(ansi.Strip(raw), "Command exited") {
		t.Errorf("failure row:\n%s", ansi.Strip(raw))
	}
	if !strings.Contains(raw, e.st.Err.Render("exit 1")) {
		t.Error("the exit code is not in the error colour")
	}

	// a timeout and an abort say so
	for text, want := range map[string]string{
		"partial\n\nCommand timed out after 30 seconds": "timed out",
		"partial\n\nCommand aborted":                    "aborted",
	} {
		r := e.row("c", "bash", `{"command":"sleep 99"}`)
		r.Start()
		r.End(text, true, 100, nil)
		if g := ansi.Strip(strings.Join(r.Render(80, &e.st, false), "\n")); !strings.Contains(g, want) || !strings.Contains(g, "partial") {
			t.Errorf("%q:\n%s", want, g)
		}
	}

	// a multi-line command is cut to its first line with an ellipsis
	multi := e.row("d", "bash", `{"command":"set -e\nmake\nmake test"}`)
	multi.Start()
	multi.End("", false, 5, nil)
	if g := text(multi); !strings.HasPrefix(g, "✓ $ set -e…") || strings.Contains(g, "make test") {
		t.Errorf("multi-line command:\n%s", g)
	}

	// while it runs, the live output shows its end too
	live := e.row("e", "bash", `{"command":"tail -f log"}`)
	live.Start()
	live.Partial("one\ntwo\nthree")
	if g := text(live); !strings.Contains(g, "three") {
		t.Errorf("running output:\n%s", g)
	}
}

func TestReadRowShowsPathRangeAndLineCountAndHidesTheContentsUntilExpanded(t *testing.T) {
	e := newEnv()
	plainRows := func(r *ToolRow, expanded bool) string {
		ls := r.Render(90, &e.st, expanded)
		for i := range ls {
			ls[i] = strings.TrimPrefix(ansi.Strip(ls[i]), "│ ")
		}
		return strings.Join(ls, "\n")
	}
	body := func(from, n int) string {
		var sb strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&sb, "line %d\n", from+i)
		}
		return sb.String()
	}

	// a whole read: the line count, no range, no contents until expanded
	full := e.row("a", "read", `{"path":"main.go"}`)
	full.Start()
	full.End(goSrc, false, 2, nil)
	got := plainRows(full, false)
	if !strings.HasPrefix(got, "✓ read main.go 8 lines") || strings.Contains(got, "package main") {
		t.Errorf("whole read, collapsed:\n%s", got)
	}

	// a partial read: the range, and the numbers start at the offset when expanded
	part := e.row("b", "read", `{"path":"internal/ui/chat/tools.go","offset":120,"limit":40}`)
	part.Start()
	part.End(body(120, 40), false, 2, nil)
	if g := plainRows(part, false); !strings.Contains(g, "120–159 · 40 lines") || strings.Contains(g, "line 120") {
		t.Errorf("partial read, collapsed:\n%s", g)
	}
	g := plainRows(part, true)
	if !strings.Contains(g, "120  line 120") || !strings.Contains(g, "159  line 159") || strings.Contains(g, "119  ") {
		t.Errorf("partial read, expanded:\n%s", g)
	}

	// Pi cut the read short: its notice gives the range and the file length, and is not shown as a line
	cut := e.row("c", "read", `{"path":"big.txt"}`)
	cut.Start()
	cut.End(body(1, 3)+"\n[Showing lines 1-3 of 5000. Use offset=4 to continue.]", false, 2, nil)
	if g := plainRows(cut, true); !strings.Contains(g, "1–3 of 5000 · 3 lines") || strings.Contains(g, "Use offset") {
		t.Errorf("cut read:\n%s", g)
	}

	// an error is never hidden
	bad := e.row("d", "read", `{"path":"nope.go"}`)
	bad.Start()
	bad.End("ENOENT: no such file", true, 2, nil)
	if g := plainRows(bad, false); !strings.HasPrefix(g, "× read nope.go") || !strings.Contains(g, "ENOENT") {
		t.Errorf("failed read:\n%s", g)
	}
}

func TestSearchRowsSummariseCountsAndGroupMatchesByFile(t *testing.T) {
	e := newEnv()
	rows := func(r *ToolRow, expanded bool) string {
		ls := r.Render(90, &e.st, expanded)
		for i := range ls {
			ls[i] = strings.TrimPrefix(ansi.Strip(ls[i]), "│ ")
		}
		return strings.Join(ls, "\n")
	}
	finish := func(name, args, text string) *ToolRow {
		r := e.row(name, name, args)
		r.Start()
		r.End(text, false, 5, nil)
		return r
	}

	// 7 matches in 3 files: the header says so, the body (expanded) groups them under each file once
	grepText := "internal/a.go:3: Spinner()\ninternal/a.go:9: x.Spinner\ninternal/a.go:12: Spinner\n" +
		"internal/b.go:4: Spinner\ninternal/b.go:5: Spinner\ninternal/c.go:1: Spinner\ninternal/c.go:2: Spinner"
	g := finish("grep", `{"pattern":"Spinner","path":"internal"}`, grepText)
	if h := rows(g, false); !strings.HasPrefix(h, "✓ grep Spinner in internal 7 matches · 3 files") || strings.Contains(h, "a.go") {
		t.Errorf("collapsed grep:\n%s", h)
	}
	body := rows(g, true)
	for _, f := range []string{"internal/a.go", "internal/b.go", "internal/c.go"} {
		if strings.Count(body, f) != 1 {
			t.Errorf("%s should be listed once:\n%s", f, body)
		}
	}
	if !strings.Contains(body, "   3  Spinner()") && !strings.Contains(body, "3  Spinner()") {
		t.Errorf("the matching lines are listed with their numbers:\n%s", body)
	}

	// context lines belong to their file and are not counted as matches
	ctx := finish("grep", `{"pattern":"x","path":"."}`, "a.go-1- before\na.go:2: x\na.go-3- after")
	if h := rows(ctx, false); !strings.Contains(h, "1 match · 1 file") {
		t.Errorf("context lines are not matches:\n%s", h)
	}

	// nothing found
	none := finish("grep", `{"pattern":"zzz","path":"."}`, "No matches found")
	if h := rows(none, false); !strings.Contains(h, "no matches") {
		t.Errorf("no matches:\n%s", h)
	}

	// a truncated result keeps Pi's notice, and it is not counted as a match
	cut := finish("grep", `{"pattern":"x","path":"."}`, "a.go:1: x\n\n[100 matches limit reached. Use limit=200 for more, or refine pattern]")
	if h := rows(cut, true); !strings.Contains(h, "1 match") || !strings.Contains(h, "limit reached") {
		t.Errorf("truncated:\n%s", h)
	}

	// output that is not in the path:line: text shape falls back to the plain body with no summary
	odd := finish("ffgrep", `{"pattern":"x","path":"."}`, "## Results\n- foo.go (3 hits)\n- bar.go (1 hit)")
	h := rows(odd, true)
	if strings.Contains(h, "matches") || !strings.Contains(h, "foo.go (3 hits)") {
		t.Errorf("unparseable output must show as it is:\n%s", h)
	}

	// find and ls count files and entries
	f := finish("find", `{"pattern":"*.go","path":"internal"}`, "a.go\nb.go\nc.go")
	if h := rows(f, false); !strings.Contains(h, "*.go in internal 3 files") {
		t.Errorf("find:\n%s", h)
	}
	l := finish("ls", `{"path":"internal"}`, "ui/\nrpc/")
	if h := rows(l, false); !strings.Contains(h, "✓ ls internal 2 entries") {
		t.Errorf("ls:\n%s", h)
	}
	empty := finish("ls", `{"path":"empty"}`, "(empty directory)")
	if h := rows(empty, false); !strings.Contains(h, "none") {
		t.Errorf("empty ls:\n%s", h)
	}

	// an error is shown, not hidden by the density
	bad := e.row("bad", "grep", `{"pattern":"(","path":"."}`)
	bad.Start()
	bad.End("regex parse error", true, 5, nil)
	if h := rows(bad, false); !strings.Contains(h, "regex parse error") {
		t.Errorf("error hidden:\n%s", h)
	}
}

// tintOf is the first background colour code of a line.
func tintOf(line string) string {
	i := strings.Index(line, "\x1b[48;2;")
	if i < 0 {
		return ""
	}
	return line[i : i+strings.IndexByte(line[i:], 'm')]
}
