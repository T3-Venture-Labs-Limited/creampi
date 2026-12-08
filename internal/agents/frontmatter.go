// Package agents reads the subagent definitions pi-subagents would find for a folder and
// the settings overrides that change them, so creampi can show how each agent is set up and
// change it. It follows pi-subagents 0.73.1.
package agents

import (
	"strings"
)

// Entry is one top-level key of a frontmatter block with the lines it occupies, so an edit
// can replace exactly those lines and leave every other byte of the file alone.
type Entry struct {
	Key        string
	Value      string   // the text after "key:" on the first line, unquoted
	Block      []string // indented or "- item" lines that belong to the key
	First, End int      // line indexes in the file: [First, End)
}

// Doc is a parsed agent file.
type Doc struct {
	Lines       []string // the file, split on "\n" (no trailing newline element is invented)
	Entries     []Entry
	Open, Close int // line indexes of the two "---" lines; Open is -1 when there is no block
	Body        string
	CRLF        bool
}

// ParseDoc splits a file into its frontmatter entries and body. A file without a
// frontmatter block has no entries.
func ParseDoc(text string) Doc {
	d := Doc{Open: -1, Close: -1, CRLF: strings.Contains(text, "\r\n")}
	text = strings.TrimPrefix(text, "\ufeff")
	d.Lines = strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(d.Lines) == 0 || strings.TrimSpace(d.Lines[0]) != "---" {
		d.Body = strings.Join(d.Lines, "\n")
		return d
	}
	for i := 1; i < len(d.Lines); i++ {
		if strings.TrimSpace(d.Lines[i]) == "---" {
			d.Open, d.Close = 0, i
			break
		}
	}
	if d.Close < 0 {
		d.Body = strings.Join(d.Lines, "\n")
		return d
	}
	d.Body = strings.TrimSpace(strings.Join(d.Lines[d.Close+1:], "\n"))
	for i := 1; i < d.Close; {
		ln := d.Lines[i]
		trim := strings.TrimSpace(ln)
		if trim == "" || strings.HasPrefix(trim, "#") || ln[0] == ' ' || ln[0] == '\t' || ln[0] == '-' {
			i++ // a comment, a blank, or a stray continuation with no key: left alone
			continue
		}
		key, val, ok := strings.Cut(ln, ":")
		if !ok {
			i++
			continue
		}
		e := Entry{Key: strings.TrimSpace(key), First: i}
		e.Value = unquote(strings.TrimSpace(val))
		j := i + 1
		for j < d.Close {
			nl := d.Lines[j]
			nt := strings.TrimSpace(nl)
			if nt == "" {
				// a blank line belongs to the block only when more block follows
				k := j
				for k < d.Close && strings.TrimSpace(d.Lines[k]) == "" {
					k++
				}
				if k < d.Close && (d.Lines[k][0] == ' ' || d.Lines[k][0] == '\t' || d.Lines[k][0] == '-') && strings.HasPrefix(strings.TrimLeft(d.Lines[k], " \t"), "-") == strings.HasPrefix(strings.TrimLeft(nl, " \t"), "-") {
					j = k
					continue
				}
				break
			}
			if nl[0] == ' ' || nl[0] == '\t' || (nl[0] == '-' && e.Value == "") {
				e.Block = append(e.Block, nl)
				j++
				continue
			}
			break
		}
		e.End = j
		d.Entries = append(d.Entries, e)
		i = j
	}
	return d
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	if i := strings.Index(s, " #"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// Find returns the entry for a key.
func (d Doc) Find(key string) (Entry, bool) {
	for _, e := range d.Entries {
		if e.Key == key {
			return e, true
		}
	}
	return Entry{}, false
}

// Scalar is a key's value as one string: the text after the colon, or for a folded or
// literal block the block's text. A key that holds a list reads as its comma-joined items.
func (d Doc) Scalar(key string) (string, bool) {
	e, ok := d.Find(key)
	if !ok {
		return "", false
	}
	switch e.Value {
	case ">", "|", ">-", "|-", ">+", "|+":
		var parts []string
		for _, l := range e.Block {
			parts = append(parts, strings.TrimSpace(l))
		}
		sep := " "
		if strings.HasPrefix(e.Value, "|") {
			sep = "\n"
		}
		return strings.TrimSpace(strings.Join(parts, sep)), true
	case "":
		if len(e.Block) > 0 {
			return strings.Join(d.listOf(e), ", "), true
		}
	}
	return e.Value, true
}

// List is a key's value as a list: comma-separated on one line, or one "- item" per line.
func (d Doc) List(key string) ([]string, bool) {
	e, ok := d.Find(key)
	if !ok {
		return nil, false
	}
	return d.listOf(e), true
}

func (d Doc) listOf(e Entry) []string {
	var out []string
	add := func(s string) {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(unquote(strings.TrimSpace(p))); p != "" {
				out = append(out, p)
			}
		}
	}
	if e.Value != "" {
		add(e.Value)
	}
	for _, l := range e.Block {
		t := strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(t, "-"); ok {
			add(rest)
		}
	}
	return out
}
