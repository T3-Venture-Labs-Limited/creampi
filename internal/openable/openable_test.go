package openable

import (
	"reflect"
	"strings"
	"testing"
)

func lines(ts []Target) []string {
	var out []string
	for _, t := range ts {
		s := t.Kind.String() + " " + t.Text
		if t.Line > 0 {
			s += " line=" + itoa(t.Line)
		}
		if t.Col > 0 {
			s += " col=" + itoa(t.Col)
		}
		out = append(out, s)
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestFind(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"a path with a line in backticks", "the bug is in `internal/app/hello.go:3`", []string{"file internal/app/hello.go line=3"}},
		{"a path in prose followed by a full stop", "see internal/app/hello.go.", []string{"file internal/app/hello.go"}},
		{"line and column", "at pkg/x.go:12:5, then", []string{"file pkg/x.go line=12 col=5"}},
		{"a link followed by a full stop", "docs: https://example.com/docs/setup.", []string{"link https://example.com/docs/setup"}},
		{"a link in brackets", "(https://example.com/a)", []string{"link https://example.com/a"}},
		{"a link whose address has parentheses", "https://en.wikipedia.org/wiki/Foo_(bar) and more", []string{"link https://en.wikipedia.org/wiki/Foo_(bar)"}},
		{"a Markdown link", "[the guide](https://example.com/guide) is good", []string{"link https://example.com/guide"}},
		{"a Markdown link to a file", "see [readme](docs/README.md) first", []string{"file docs/README.md"}},
		{"a local address", "http://localhost:3000/health", []string{"link http://localhost:3000/health"}},
		{"a link with a user part is refused", "https://user:pw@example.com/x", nil},
		{"file and javascript are refused", "file:///etc/passwd javascript:alert(1)", nil},
		{"a non-number line stays in the name", "x.go:3abc", []string{"file x.go:3abc"}},
		{"line zero is no line", "x.go:0", []string{"file x.go"}},
		{"a huge line number is no line", "x.go:99999999999999999999999", []string{"file x.go:99999999999999999999999"}},
		{"a plain word is not a path", "because it was wrong", nil},
		{"a number is not a path", "version 3.14 and 1.2.3", nil},
		{"a path with spaces in backticks", "open `docs/my notes.md` now", []string{"file docs/my notes.md"}},
		{"a name that looks like an option", "run -c.txt or +q.txt", []string{"file -c.txt", "file +q.txt"}},
		{"in reading order, each once", "b.go:10 then a.go and https://example.com and a.go again", []string{"file b.go line=10", "file a.go", "link https://example.com"}},
		{"a quoted path", `edit "src/a b.go" please`, []string{"file src/a b.go"}},
		{"a home path", "see ~/notes/todo.md", []string{"file ~/notes/todo.md"}},
		{"an absolute path", "see /etc/hosts", []string{"file /etc/hosts"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lines(Find(c.text)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Find(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestAWrappedTargetIsHeldByEachRowsFragment(t *testing.T) {
	text := "see https://example.com/a/very/long/path/docs/setup for more"
	ts := Find(text)
	if len(ts) != 1 {
		t.Fatalf("targets %v", lines(ts))
	}
	for _, frag := range []string{"https://example.com/a/very/", "long/path/docs/setup", "docs/setup.", "(long/path"} {
		if !ts[0].Contains(frag) {
			t.Errorf("the target should hold the fragment %q", frag)
		}
	}
	if ts[0].Contains("elsewhere") || ts[0].Contains("") {
		t.Error("an unrelated or empty fragment is held")
	}
	p := Find("`internal/app/hello.go:3`")[0]
	for _, frag := range []string{"internal/app/hello.go:3,", "`internal/app/hello.go:3`", "app/hello.go:3"} {
		if !p.Contains(frag) {
			t.Errorf("the path should hold %q", frag)
		}
	}
}

func TestFragmentIsTheRunOfNonSpaceCharactersUnderTheColumn(t *testing.T) {
	row := "  the bug is in internal/app/hello.go:3, really"
	for col, want := range map[int]string{16: "internal/app/hello.go:3,", 39: "internal/app/hello.go:3,", 38: "internal/app/hello.go:3,", 40: "", 14: "in", 12: "", 0: "", 2: "the"} {
		if got := Fragment(row, col); got != want {
			t.Errorf("column %d: %q, want %q", col, got, want)
		}
	}
	if Fragment("abc", 9) != "" {
		t.Error("a column past the end has no fragment")
	}
}

func TestCandidateTakesAnyWordTheCursorIsOn(t *testing.T) {
	if c, ok := Candidate("Makefile,"); !ok || c.Kind != Path || c.Text != "Makefile" {
		t.Errorf("Makefile: %+v %v", c, ok)
	}
	if c, ok := Candidate("https://example.com/x."); !ok || c.Kind != Link || c.Text != "https://example.com/x" {
		t.Errorf("link: %+v %v", c, ok)
	}
	if _, ok := Candidate("..."); ok {
		t.Error("punctuation is not a candidate")
	}
	if _, ok := Candidate(strings.Repeat("a", 5000)); ok {
		t.Error("a very long word is not a candidate")
	}
}
