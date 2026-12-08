package chat

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// When Pi cuts a read short it ends the text with one bracketed notice, either
// "[Showing lines 1-2000 of 5000. Use offset=2001 to continue.]" or
// "[40 more lines in file. Use offset=41 to continue.]".
var (
	readShowingRe = regexp.MustCompile(`\n*\[Showing lines (\d+)-(\d+) of (\d+)[^\]]*\]\s*$`)
	readMoreRe    = regexp.MustCompile(`\n*\[(\d+) more lines? in file[^\]]*\]\s*$`)
)

// readInfo is what a read result says about itself.
type readInfo struct {
	text         string // the file text, without Pi's notice
	first, count int    // the first line number shown and how many lines came back
	total        int    // the file's line count when Pi said it (0 = unknown)
	ranged       bool   // offset or limit was given, or Pi cut the read short
}

func readOf(t *ToolRow) readInfo {
	in := readInfo{text: t.result, first: 1}
	if off, ok := t.args["offset"].(float64); ok && off >= 1 {
		in.first, in.ranged = int(off), true
	}
	if _, ok := t.args["limit"].(float64); ok {
		in.ranged = true
	}
	if m := readShowingRe.FindStringSubmatchIndex(in.text); m != nil {
		in.first, _ = strconv.Atoi(in.text[m[2]:m[3]])
		in.total, _ = strconv.Atoi(in.text[m[6]:m[7]])
		in.text, in.ranged = in.text[:m[0]], true
	} else if m := readMoreRe.FindStringIndex(in.text); m != nil {
		in.text, in.ranged = in.text[:m[0]], true
	}
	in.text = strings.TrimRight(in.text, "\n")
	if strings.TrimSpace(in.text) != "" {
		in.count = strings.Count(in.text, "\n") + 1
	}
	return in
}

func readSummary(t *ToolRow) (string, bool) {
	if t.Status < ToolOK || t.Status == ToolError {
		return "", false
	}
	in := readOf(t)
	n := plural(in.count, "line")
	if !in.ranged || in.count == 0 {
		return n, false
	}
	rng := fmt.Sprintf("%d–%d", in.first, in.first+in.count-1)
	if in.total > 0 {
		rng += fmt.Sprintf(" of %d", in.total)
	}
	return rng + " · " + n, false
}

// numberedCode is source with a line-number gutter that starts at first. The
// number column is as wide as the last line number of the whole text, so it does
// not change width when a collapsed body is expanded.
func numberedCode(code, file string, first int, c bodyCtx) toolBody {
	code = strings.TrimRight(code, "\n")
	if strings.TrimSpace(code) == "" {
		return toolBody{}
	}
	all := strings.Split(code, "\n")
	show := all
	if c.want > 0 && len(all) > c.want {
		show = all[:c.want]
	}
	nw := len(strconv.Itoa(first + len(all) - 1))
	hl := c.hl.Lines(strings.Join(show, "\n"), file)
	out := make([]string, len(show))
	for i := range show {
		line := ""
		if i < len(hl) {
			line = hl[i]
		}
		num := c.st.Faint.Render(fmt.Sprintf("%*d", nw, first+i))
		out[i] = ansi.Truncate(num+"  "+line, c.width, "…")
	}
	return toolBody{lines: out, total: len(all)}
}

func init() {
	registry["read"] = toolRenderer{
		main:    func(t *ToolRow) string { return t.str("path") },
		skip:    []string{"path", "offset", "limit"},
		summary: readSummary,
		body: func(t *ToolRow, c bodyCtx) toolBody {
			if t.Status == ToolError {
				return plainBody(t, c)
			}
			in := readOf(t)
			return numberedCode(in.text, t.str("path"), in.first, c)
		},
		kind: kindRead,
	}
}
