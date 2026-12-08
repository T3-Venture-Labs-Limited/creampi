// Package openable finds what a text points at that creampi can open: web links and file paths. It
// works on plain text only and runs nothing; whether a path names a real file is for Resolver (see
// resolve.go), because that needs the file system.
package openable

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Kind says what a target is.
type Kind int

const (
	Link Kind = iota // an http or https address with a host and no user or password
	Path             // something that may be a file or a folder: Resolver says
)

func (k Kind) String() string {
	if k == Link {
		return "link"
	}
	return "file"
}

// Target is something in a text that can be opened.
type Target struct {
	Kind Kind
	Raw  string // as written, without the wrappers around it: "internal/app/hello.go:3"
	Text string // the link, or the path without its :line and :column
	Line int    // the line the path names, or 0
	Col  int    // the column, or 0
}

// maxCandidate is the longest path or link considered. A longer run of text is not a name.
const maxCandidate = 2048

var (
	linkRe   = regexp.MustCompile("https?://[^\\s<>\"`]+")
	spanRe   = regexp.MustCompile("`([^`\\n]{1,256})`|\"([^\"\\n]{1,256})\"")
	lineColR = regexp.MustCompile(`^(.+):(\d+):(\d+)$`)
	lineR    = regexp.MustCompile(`^(.+):(\d+)$`)
	numberR  = regexp.MustCompile(`^[\d.,]+$`)
	schemeR  = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*://|javascript:|data:|mailto:|file:|vbscript:)`)
)

type found struct {
	at int
	t  Target
}

// Find lists every link and path candidate in text, in reading order, each once. A path candidate
// is a guess: it is a target only when Resolver finds it on disk.
func Find(text string) []Target {
	var all []found
	mask := []byte(text)
	blank := func(a, b int) {
		for i := a; i < b && i < len(mask); i++ {
			mask[i] = ' '
		}
	}

	// links first: they hold slashes and dots that would otherwise look like paths
	for _, m := range linkRe.FindAllStringIndex(text, -1) {
		raw := trimLink(text[m[0]:m[1]])
		blank(m[0], m[1])
		if t, ok := link(raw); ok {
			all = append(all, found{m[0], t})
		}
	}
	// spans in backticks or double quotes may hold spaces: they are one candidate each
	masked := string(mask)
	for _, m := range spanRe.FindAllStringSubmatchIndex(masked, -1) {
		s, e := m[2], m[3]
		if s < 0 {
			s, e = m[4], m[5]
		}
		if raw := strings.TrimSpace(masked[s:e]); looksLikePath(raw) {
			if t, ok := path(raw); ok {
				all = append(all, found{s, t})
			}
		}
		blank(m[0], m[1])
	}
	// the rest, word by word; a Markdown link "[label](path)" is two words
	masked = strings.ReplaceAll(string(mask), "](", "  ")
	for _, w := range words(masked) {
		raw := trimPath(w.text)
		if !looksLikePath(raw) {
			continue
		}
		if t, ok := path(raw); ok {
			all = append(all, found{w.at, t})
		}
	}

	sort.SliceStable(all, func(i, j int) bool { return all[i].at < all[j].at })
	seen := map[string]bool{}
	var out []Target
	for _, f := range all {
		key := f.t.Kind.String() + "\x00" + f.t.Raw
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f.t)
	}
	return out
}

// Contains says whether t holds fragment, the run of characters the cursor is on, once the
// wrappers around the fragment are taken off. A target wrapped over several rows is held by each
// row's fragment.
func (t Target) Contains(fragment string) bool {
	f := trimPath(fragment)
	if t.Kind == Link {
		f = trimLink(strings.TrimLeft(fragment, "`'\"([{<"))
	}
	return f != "" && strings.Contains(t.Raw, f)
}

// Candidate turns a run of text into a target, whatever it looks like: the word under the cursor may
// name a file that has no dot or slash in it, such as Makefile.
func Candidate(fragment string) (Target, bool) {
	raw := trimPath(fragment)
	if raw == "" || (schemeR.MatchString(raw) && !strings.HasPrefix(strings.ToLower(raw), "http")) {
		return Target{}, false
	}
	if t, ok := link(trimLink(strings.TrimLeft(fragment, "`'\"([{<"))); ok {
		return t, true
	}
	return path(raw)
}

// Fragment is the run of non-space characters at cell column col of row, or "" when the cell is a space.
func Fragment(row string, col int) string {
	rs := []rune(row)
	w := 0
	at := -1
	for i, r := range rs {
		rw := runeWidth(r)
		if col >= w && col < w+max(rw, 1) {
			at = i
			break
		}
		w += rw
	}
	if at < 0 || unicode.IsSpace(rs[at]) {
		return ""
	}
	a, b := at, at+1
	for a > 0 && !unicode.IsSpace(rs[a-1]) {
		a--
	}
	for b < len(rs) && !unicode.IsSpace(rs[b]) {
		b++
	}
	return string(rs[a:b])
}

func runeWidth(r rune) int {
	switch {
	case r < 0x20 || r == 0x7f:
		return 0
	case r >= 0x1100 && (r <= 0x115f || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe30 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60) || (r >= 0xffe0 && r <= 0xffe6) || (r >= 0x1f300 && r <= 0x1faff)):
		return 2
	}
	return 1
}

type word struct {
	at   int
	text string
}

func words(s string) []word {
	var out []word
	start := -1
	for i, r := range s {
		if unicode.IsSpace(r) {
			if start >= 0 {
				out = append(out, word{start, s[start:i]})
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, word{start, s[start:]})
	}
	return out
}

// trimLink takes off what is not part of an address: a full stop, comma, semicolon, colon, quote or
// closing bracket after it. A closing parenthesis stays when the address opened one itself.
func trimLink(s string) string {
	for s != "" {
		switch last := s[len(s)-1:]; {
		case strings.ContainsAny(last, ".,;:!?'\"]}>`*"):
			s = s[:len(s)-1]
		case last == ")" && strings.Count(s, ")") > strings.Count(s, "("):
			s = s[:len(s)-1]
		default:
			return s
		}
	}
	return s
}

// trimPath takes off the quotes, backticks and brackets around a path and the punctuation after it.
func trimPath(s string) string {
	s = strings.TrimLeft(s, "`'\"([{<*")
	for s != "" {
		t := strings.TrimRight(s, ".,;:!?`'\")]}>*")
		if t == s {
			break
		}
		s = t
	}
	return s
}

func link(raw string) (Target, bool) {
	if raw == "" || len(raw) > maxCandidate {
		return Target{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return Target{}, false
	}
	return Target{Kind: Link, Raw: raw, Text: raw}, true
}

// looksLikePath says whether a word is worth looking for on disk: it has a slash or a dot, a letter or
// digit, and is not a number such as 3.14 or a version.
func looksLikePath(s string) bool {
	if s == "" || len(s) > maxCandidate || !strings.ContainsAny(s, "/.") || numberR.MatchString(s) || schemeR.MatchString(s) {
		return false // a web address, or file:, javascript:, data: and the like, is never a path
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// path splits an optional :line and :line:column off a path candidate. They count only when they are
// whole numbers of one or more; anything else stays part of the name.
func path(raw string) (Target, bool) {
	if raw == "" || len(raw) > maxCandidate || strings.ContainsRune(raw, 0) {
		return Target{}, false
	}
	t := Target{Kind: Path, Raw: raw, Text: raw}
	if m := lineColR.FindStringSubmatch(raw); m != nil {
		l, e1 := strconv.Atoi(m[2])
		c, e2 := strconv.Atoi(m[3])
		if e1 == nil && e2 == nil {
			t.Text, t.Line, t.Col = m[1], max(l, 0), max(c, 0)
			if t.Line < 1 {
				t.Line, t.Col = 0, 0
			}
			return t, true
		}
	}
	if m := lineR.FindStringSubmatch(raw); m != nil {
		if l, err := strconv.Atoi(m[2]); err == nil {
			t.Text, t.Line = m[1], max(l, 0)
		}
	}
	return t, true
}
