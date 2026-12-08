package render

import (
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func md() *Markdown { return NewMarkdown(theme.Charm()) }

func cut(src string) string { return src[:SafeBoundary(src, 0)] }

func TestSafeBoundary(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"two paragraphs", "one\n\ntwo\n\nthree", "one\n\ntwo\n\n"},
		{"no blank line yet", "one\ntwo", ""},
		{"incomplete last line is never a boundary", "one\n\ntw", "one\n\n"},
		{"open fence is never cut", "intro\n\n```go\nfmt.Println()\n\nmore\n", "intro\n\n"},
		{"blank lines inside a fence", "```\na\n\nb\n```\ntext\n\nnext\n\n", "```\na\n\nb\n```\ntext\n\nnext\n\n"},
		{"closed fence is a boundary", "```\na\n```\nafter", "```\na\n```\n"},
		{"loose list continues across blank lines", "para\n\n- a\n\n- b\n\n", "para\n\n"},
		{"ordered list", "para\n\n1. a\n\n2. b\n\n", "para\n\n"},
		{"table", "para\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n", "para\n\n"},
		{"block quote", "para\n\n> quoted\n\n", "para\n\n"},
		{"tilde fence", "~~~\nx\n~~~\n", "~~~\nx\n~~~\n"},
		{"longer closing fence", "````\na\n```\nb\n````\n", "````\na\n```\nb\n````\n"},
		{"inline triple backticks are not a fence", "use ```x``` here\n\nnext\n\n", "use ```x``` here\n\nnext\n\n"},
		{"indented code continues", "para\n\n    code\n\n    more\n\n", "para\n\n"},
	}
	for _, c := range cases {
		if got := cut(c.src); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestSafeBoundaryResumesFromEarlierCut(t *testing.T) {
	src := "a\n\nb\n\nc\n\n"
	b1 := SafeBoundary(src, 0)
	b2 := SafeBoundary(src, 3)
	if b1 != len(src) || b2 != len(src) || SafeBoundary(src, len(src)) != len(src) {
		t.Errorf("%d %d", b1, b2)
	}
}

func TestOpenFenceStart(t *testing.T) {
	if OpenFenceStart("a\n```go\nx\n```\n") != -1 {
		t.Error("closed fence reported open")
	}
	if got := OpenFenceStart("a\n```go\nx\n"); got != 2 {
		t.Errorf("got %d", got)
	}
}

const doc = `# Title

Some **bold** text and a paragraph that is long enough to wrap onto a second line when the width is small.

- item one
- item two

` + "```go\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n```" + `

| a | b |
|---|---|
| 1 | 2 |

Last paragraph.
`

func collapse(ls []string) string {
	var out []string
	for _, l := range ls {
		if s := strings.TrimSpace(ansi.Strip(l)); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

// Feeding the message in small deltas ends with the same text as rendering it
// in one go (blank lines aside), and stable chunks are rendered only once.
func TestStreamEndsWhereOneShotDoes(t *testing.T) {
	m := md()
	var s Stream
	var last []string
	for i := 1; i <= len(doc); i += 7 {
		last = s.Lines(m, doc[:min(i, len(doc))], 60)
	}
	last = s.Lines(m, doc, 60)
	want := collapse(m.Lines(doc, 60))
	if got := collapse(last); got != want {
		t.Errorf("stitched:\n%s\n--- one shot:\n%s", got, want)
	}
}

func TestStableChunksRenderOnce(t *testing.T) {
	m := md()
	var s Stream
	src := ""
	for i := 0; i < 30; i++ {
		src += fmt.Sprintf("paragraph number %d with some words\n\n", i)
		s.Lines(m, src, 60)
	}
	// one render per completed paragraph, plus tail renders (none: tail empty)
	if m.Renders > 31 {
		t.Errorf("%d glamour renders for 30 paragraphs", m.Renders)
	}
	before := m.Renders
	for i := 0; i < 20; i++ {
		s.Lines(m, src, 60) // unchanged: nothing to do
	}
	if m.Renders != before {
		t.Error("unchanged content re-rendered")
	}
}

func TestOpenFenceIsPlainUntilClosed(t *testing.T) {
	m := md()
	var s Stream
	open := "Intro paragraph.\n\n```go\nfunc a() {}\nfunc b() {}\n"
	got := s.Lines(m, open, 60)
	txt := collapse(got)
	if !strings.Contains(txt, "func a() {}") || strings.Contains(txt, "```") {
		t.Errorf("open fence rendering: %q", txt)
	}
	before := m.Renders
	s.Lines(m, open+"func c() {}\n", 60)
	if m.Renders != before {
		t.Errorf("growing an open fence called glamour %d times", m.Renders-before)
	}
	closed := s.Lines(m, open+"```\nAfter.\n", 60)
	if !strings.Contains(collapse(closed), "After.") || strings.Contains(collapse(closed), "```") {
		t.Errorf("closed: %q", collapse(closed))
	}
}

func TestWidthChangeAndRewriteReset(t *testing.T) {
	m := md()
	var s Stream
	a := s.Lines(m, "alpha beta gamma delta epsilon zeta eta theta iota kappa\n\nsecond\n\n", 20)
	b := s.Lines(m, "alpha beta gamma delta epsilon zeta eta theta iota kappa\n\nsecond\n\n", 70)
	if len(b) >= len(a) {
		t.Errorf("wider render should have fewer lines: %d vs %d", len(b), len(a))
	}
	c := s.Lines(m, "completely different\n\n", 70) // not an extension of the cached prefix
	if strings.Contains(collapse(c), "alpha") {
		t.Error("stale cache after a rewrite")
	}
}

func bigReply(n int) string {
	var b strings.Builder
	for b.Len() < n {
		i := b.Len()
		switch i % 4 {
		case 0:
			b.WriteString("A paragraph of explanatory text with `inline code`, **bold** and a [link](http://x.y) that wraps around.\n\n")
		case 1:
			b.WriteString("- first item\n- second item\n- third item\n\n")
		case 2:
			b.WriteString("```go\nfunc f(a, b int) int {\n\treturn a + b\n}\n\nfunc g() {}\n```\n\n")
		default:
			b.WriteString("1. one\n2. two\n\nplain text after list.\n\n")
		}
	}
	return b.String()
}

// The streaming frame cost (everything the model does when a delta arrives)
// stays under the 16 ms budget even late in a ~2,000-line reply.
func TestStreamFrameBudgetOnLongReply(t *testing.T) {
	m := md()
	var s Stream
	src := bigReply(120_000)
	lines := strings.Count(src, "\n")
	if lines < 2000 {
		t.Fatalf("test reply has only %d lines", lines)
	}
	var worst, total time.Duration
	frames := 0
	for i := 24; i <= len(src); i += 24 { // one delta per frame
		t0 := time.Now()
		_ = s.Lines(m, src[:i], 100)
		d := time.Since(t0)
		total += d
		frames++
		if i > len(src)/2 && d > worst { // late in the reply is the hard part
			worst = d
		}
	}
	t.Logf("%d lines, %d frames, mean %v, worst late frame %v", lines, frames, total/time.Duration(frames), worst)
	if worst > 16*time.Millisecond {
		if harness.TimingBudgetsEnforced() {
			t.Errorf("worst late frame %v exceeds 16 ms", worst)
		} else {
			t.Logf("worst late frame %v exceeds 16 ms (not enforced on CI)", worst)
		}
	}
}

func BenchmarkStreamFrame(b *testing.B) {
	m := md()
	var s Stream
	src := bigReply(120_000)
	s.Lines(m, src[:len(src)-40], 100)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Lines(m, src[:len(src)-40+i%40], 100)
	}
}
