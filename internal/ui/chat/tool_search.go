package chat

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Pi's grep prints "path:line: text" for a match and "path-line- text" for a line of
// context, and ends with one bracketed notice when it cut the result short. Other
// search tools with the same shape print the same.
var (
	grepMatchRe   = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?: ?(.*)$`)
	grepCtxRe     = regexp.MustCompile(`^(.+?)-(\d+)- ?(.*)$`)
	trailNoticeRe = regexp.MustCompile(`\n*(\[[^\]]*\])\s*$`)
)

type grepHit struct {
	line    string
	text    string
	context bool
}

type grepGroup struct {
	file string
	hits []grepHit
}

// grepResult is a parsed search result.
type grepResult struct {
	groups  []grepGroup
	matches int
	notice  string
	none    bool // the tool said it found nothing
	ok      bool // the text was in the "path:line: text" shape
}

func splitNotice(text string) (body, notice string) {
	if m := trailNoticeRe.FindStringSubmatchIndex(text); m != nil {
		return text[:m[0]], text[m[2]:m[3]]
	}
	return text, ""
}

func parseGrep(text string) grepResult {
	body, notice := splitNotice(strings.TrimRight(text, "\n"))
	res := grepResult{notice: notice}
	if strings.EqualFold(strings.TrimSpace(body), "No matches found") {
		res.none, res.ok = true, true
		return res
	}
	idx := map[string]int{}
	add := func(file string, h grepHit) {
		i, ok := idx[file]
		if !ok {
			i = len(res.groups)
			idx[file] = i
			res.groups = append(res.groups, grepGroup{file: file})
		}
		res.groups[i].hits = append(res.groups[i].hits, h)
	}
	lines := strings.Split(body, "\n")
	matchFiles := map[string]bool{} // context only counts for a file that has a match
	for _, ln := range lines {
		if m := grepMatchRe.FindStringSubmatch(ln); m != nil {
			matchFiles[m[1]] = true
		}
	}
	for _, ln := range lines {
		if ln == "" || ln == "--" {
			continue
		}
		if m := grepMatchRe.FindStringSubmatch(ln); m != nil {
			add(m[1], grepHit{line: m[2], text: m[3]})
			res.matches++
			continue
		}
		if m := grepCtxRe.FindStringSubmatch(ln); m != nil {
			if matchFiles[m[1]] {
				add(m[1], grepHit{line: m[2], text: m[3], context: true})
				continue
			}
		}
		return grepResult{} // not the shape: show the text as it is
	}
	res.ok = res.matches > 0
	return res
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func grepSummary(t *ToolRow) (string, bool) {
	if t.Status < ToolOK || t.Status == ToolError {
		return "", false
	}
	if strings.TrimSpace(t.result) == "" {
		return "no output", false
	}
	r := parseGrep(t.result)
	switch {
	case !r.ok:
		return "", false
	case r.none:
		return "no matches", false
	}
	return countOf(r.matches, "match", "matches") + " · " + countOf(len(r.groups), "file", "files"), false
}

// searchMain is "pattern in path" for a search call.
func searchMain(t *ToolRow) string {
	what := t.firstStr("pattern", "name", "query")
	where := t.str("path")
	if where == "" {
		if ps, ok := t.args["paths"].([]any); ok && len(ps) > 0 {
			if s, ok := ps[0].(string); ok {
				where = s
				if len(ps) > 1 {
					where += fmt.Sprintf(" +%d", len(ps)-1)
				}
			}
		}
	}
	switch {
	case what != "" && where != "":
		return what + " in " + where
	case what != "":
		return what
	}
	return where
}

var searchSkip = []string{"pattern", "name", "query", "path", "paths"}

// grepBody lists the matches under their file's name.
func grepBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status == ToolError {
		return plainBody(t, c)
	}
	r := parseGrep(t.result)
	if !r.ok || r.none {
		return plainBody(t, c)
	}
	nw := 0
	for _, g := range r.groups {
		for _, h := range g.hits {
			nw = max(nw, len(h.line))
		}
	}
	var all []string
	for _, g := range r.groups {
		all = append(all, ansi.Truncate(c.st.Accent.Render(g.file), c.width, "…"))
		for _, h := range g.hits {
			num := c.st.Faint.Render(fmt.Sprintf("%*s", nw, h.line))
			txt := c.st.Subtle.Render(strings.TrimRight(h.text, " \t"))
			if h.context {
				txt = c.st.Faint.Render(strings.TrimRight(h.text, " \t"))
			}
			all = append(all, ansi.Truncate("  "+num+"  "+txt, c.width, "…"))
		}
	}
	if r.notice != "" {
		all = append(all, c.st.Muted.Render(ansi.Truncate(r.notice, c.width, "…")))
	}
	return capLines(all, c.want, func(s string) string { return s })
}

// listResult is a result that is one path or entry per line.
func listLines(t *ToolRow) (lines []string, notice string, empty bool) {
	body, notice := splitNotice(strings.TrimRight(t.result, "\n"))
	body = strings.TrimSpace(body)
	switch body {
	case "", "(empty directory)", "No files found matching pattern":
		return nil, notice, true
	}
	return strings.Split(body, "\n"), notice, false
}

func listSummary(one, many string) func(t *ToolRow) (string, bool) {
	return func(t *ToolRow) (string, bool) {
		if t.Status < ToolOK || t.Status == ToolError {
			return "", false
		}
		lines, _, empty := listLines(t)
		if empty {
			return "none", false
		}
		return countOf(len(lines), one, many), false
	}
}

func listBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status == ToolError {
		return plainBody(t, c)
	}
	lines, notice, empty := listLines(t)
	if empty {
		return toolBody{}
	}
	all := make([]string, 0, len(lines)+1)
	for _, l := range lines {
		all = append(all, ansi.Truncate(c.st.Subtle.Render(l), c.width, "…"))
	}
	if notice != "" {
		all = append(all, c.st.Muted.Render(ansi.Truncate(notice, c.width, "…")))
	}
	return capLines(all, c.want, func(s string) string { return s })
}

func init() {
	registry["grep"] = toolRenderer{main: searchMain, skip: searchSkip, summary: grepSummary, body: grepBody, kind: kindSearch}
	registry["find"] = toolRenderer{main: searchMain, skip: searchSkip, summary: listSummary("file", "files"), body: listBody, kind: kindSearch}
	registry["ls"] = toolRenderer{main: searchMain, skip: searchSkip, summary: listSummary("entry", "entries"), body: listBody, kind: kindSearch}
}
