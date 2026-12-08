package render

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func plainLines(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = strings.TrimSpace(ansi.Strip(l))
	}
	return out
}

// rejoin joins the narrow lines the way a copy does: a line that continues the one before is
// appended to it, with a space or (in the middle of a word) with nothing.
func rejoin(narrow []string, wraps []Wrap) []string {
	var out []string
	for i, l := range plainLines(narrow) {
		if l == "" {
			out = append(out, "")
			continue
		}
		if i > 0 && wraps[i] != WrapNone && len(out) > 0 && out[len(out)-1] != "" {
			// the bar a quote draws on each line is decoration, not text: the text layer drops it
			for strings.HasPrefix(l, "│") {
				l = strings.TrimSpace(strings.TrimPrefix(l, "│"))
			}
			sep := " "
			if wraps[i] == WrapGlued {
				sep = ""
			}
			out[len(out)-1] += sep + l
			continue
		}
		out = append(out, l)
	}
	return out
}

func words(ls []string) string { return strings.Join(strings.Fields(strings.Join(ls, " ")), " ") }

func nonBlank(ls []string) []string {
	var out []string
	for _, l := range ls {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

var corpus = map[string]string{
	"paragraph":    "A paragraph of **bold** text and `inline code` and a [link](https://example.com/a/rather/long/url/that/will/not/fit/on/one/line) that wraps around the edge.",
	"heading":      "# A heading that is long enough to wrap at thirty columns\n\nbody",
	"bullets":      "- first item that is long enough to wrap onto the next line\n- second\n- third item that is long enough to wrap onto the next line as well",
	"nested":       "- outer item that is long enough to wrap onto the next line\n  - nested item that is also long enough to wrap onto the next line\n    - deeper item that is long enough to wrap onto the next line\n- next",
	"numbered":     "1. numbered one that is long enough to wrap onto the next line\n2. two\n3. three that is long enough to wrap onto the next line too",
	"quote":        "> a quote that is long enough that it wraps onto a second line of the quote\n>\n> and a second paragraph of the quote that is long enough to wrap again",
	"two paras":    "First paragraph that is long enough to wrap onto a second line.\n\nSecond paragraph that is long enough to wrap onto a second line too.",
	"cjk":          "你好世界你好世界你好世界你好世界你好世界你好世界 and some English words after it that wrap",
	"emoji":        "party 🎉🎉🎉 time with some more words after it so that the line has to wrap around",
	"long word":    "see https://example.com/a/very/long/url/that/cannot/break/anywhere/and/goes/on/and/on/forever for details",
	"rule":         "above\n\n---\n\nbelow the rule with enough words that it has to wrap onto a second line",
	"hard break":   "line one that is long enough to wrap onto the next line  \nline two",
	"soft newline": "one line of a paragraph\nthe next line of the same paragraph that is long enough to wrap",
	"mixed":        "# Title that wraps at narrow widths because it is long\n\nIntro text that is long enough to wrap onto a second line.\n\n- item one that is long enough to wrap\n- item two\n\nOutro that is long enough to wrap onto a second line too.",
}

func TestSoftWrapsRejoinToTheUnwrappedRendering(t *testing.T) {
	md := NewMarkdown(theme.Charm())
	for name, src := range corpus {
		for _, w := range []int{24, 30, 40, 60} {
			narrow := md.Lines(src, w)
			wide := md.Lines(src, WideWidth(src, w))
			got := SoftWraps(src, narrow, wide)
			if got == nil {
				t.Errorf("%s at %d: the renderings should line up", name, w)
				continue
			}
			if len(got) != len(narrow) {
				t.Fatalf("%s at %d: %d flags for %d lines", name, w, len(got), len(narrow))
			}
			joined := nonBlank(rejoin(narrow, got))
			want := nonBlank(plainLines(wide))
			// a horizontal rule is as wide as its rendering: it is the same line at any width
			for i := range want {
				if isRule(want[i]) && i < len(joined) {
					want[i] = joined[i]
				}
			}
			// the same words: the padding Glamour puts round inline code makes two spaces where a wrap fell
			if words(joined) != words(want) {
				t.Errorf("%s at %d: joining the soft lines does not give the unwrapped text\n got:\n%s\nwant:\n%s",
					name, w, strings.Join(joined, "\n"), strings.Join(want, "\n"))
			}
			if got[0] != WrapNone {
				t.Errorf("%s at %d: the first line cannot continue anything", name, w)
			}
		}
	}
}

func TestSoftWrapsKindsAtASpaceAndInsideAWord(t *testing.T) {
	md := NewMarkdown(theme.Charm())
	src := "words words words words words words words words words words words"
	narrow := md.Lines(src, 20)
	got := SoftWraps(src, narrow, md.Lines(src, WideWidth(src, 20)))
	if len(narrow) < 3 || got[0] != WrapNone || got[1] != WrapSpace || got[2] != WrapSpace {
		t.Fatalf("lines %q wraps %v", plainLines(narrow), got)
	}
	src = "https://example.com/a/very/long/url/that/cannot/break/anywhere/and/goes/on/and/on"
	narrow = md.Lines(src, 24)
	got = SoftWraps(src, narrow, md.Lines(src, WideWidth(src, 24)))
	if len(narrow) < 2 || got[1] != WrapGlued {
		t.Fatalf("a cut word joins with nothing: lines %q wraps %v", plainLines(narrow), got)
	}
	if joined := rejoin(narrow, got); len(joined) != 1 || joined[0] != src {
		t.Fatalf("the URL must come back whole: %q", joined)
	}
}

func TestFencedCodeAndTablesAreNeverJoined(t *testing.T) {
	md := NewMarkdown(theme.Charm())
	src := "Intro text.\n\n```go\nfunc main() { println(\"a very long line of code that is longer than the width\") }\n\tprintln(\"second\")\n```\n\nAfter the code, text that is long enough to wrap onto another line.\n\n| a | b |\n|---|---|\n| one long cell text here that is long | two |\n"
	for _, w := range []int{24, 30, 40} {
		narrow := md.Lines(src, w)
		got := SoftWraps(src, narrow, md.Lines(src, WideWidth(src, w)))
		if got == nil {
			// tables whose cells wrapped may not line up; then nothing is joined, which is the same promise
			continue
		}
		inCode := false
		for i, l := range plainLines(narrow) {
			if strings.HasPrefix(l, "func main") || strings.Contains(l, "println") || strings.Contains(l, "longer than") || strings.Contains(l, "line of code") {
				inCode = true
			}
			if strings.HasPrefix(l, "After the code") {
				inCode = false
			}
			if inCode && got[i] != WrapNone {
				t.Errorf("width %d: line %d of the code block is joined: %q", w, i, l)
			}
			if strings.Contains(l, "│") && got[i] != WrapNone {
				t.Errorf("width %d: table row %q is joined", w, l)
			}
		}
		// and the prose after the code still joins
		var after bool
		for i, l := range plainLines(narrow) {
			if strings.HasPrefix(l, "After the code") {
				after = true
				continue
			}
			if after && l != "" && strings.Contains("text that is long enough to wrap onto another line.", strings.TrimSuffix(l, " ")) && got[i] == WrapNone && !strings.HasPrefix(l, "text") {
				t.Errorf("width %d: %q should continue the paragraph", w, l)
			}
		}
	}
}

func TestAMismatchFallsBackToNoWrapsWithoutAnError(t *testing.T) {
	md := NewMarkdown(theme.Charm())
	src := "some words that wrap around at this narrow width for sure"
	narrow := md.Lines(src, 20)
	other := md.Lines("completely different words here", 4000)
	if got := SoftWraps(src, narrow, other); got != nil {
		t.Fatalf("a rendering of other text must not line up: %v", got)
	}
	if got := SoftWraps(src, nil, nil); len(got) != 0 {
		t.Fatalf("empty input: %v", got)
	}
	if got := SoftWraps("```\nnot in the render\n```", narrow, md.Lines(src, 4000)); got != nil {
		t.Fatalf("a fenced block that is not in the rendering means they do not line up: %v", got)
	}
}

func TestFencedBlocksAreFoundWithTheirLines(t *testing.T) {
	got := fencedBlocks("a\n```go\none\n  two\n```\nb\n~~~\nthree\n~~~\n````\nfour\n```\nstill four\n````\n```\nunclosed\n")
	want := [][]string{{"one", "two"}, {"three"}, {"four", "```", "still four"}, {"unclosed"}}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("block %d: %q, want %q", i, got[i], want[i])
		}
	}
}
