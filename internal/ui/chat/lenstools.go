package chat

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// pi-lens tool rows (design W6): a call shows what it asked about, and the
// result collapses to one line that says what came back. Expanding shows the
// full text. The summary comes from the result text plus the numbers pi-lens
// puts in details (totalDiagnostics, filesChecked).

func init() {
	reg := func(name string, main func(t *ToolRow) string, skip ...string) {
		registry[name] = toolRenderer{main: main, skip: skip, body: lensBody}
	}
	reg("lens_diagnostics", func(t *ToolRow) string {
		if p := t.str("path"); p != "" {
			return p
		}
		if ps, ok := t.args["paths"].([]any); ok && len(ps) > 0 {
			if s, ok := ps[0].(string); ok {
				if len(ps) > 1 {
					return fmt.Sprintf("%s +%d", s, len(ps)-1)
				}
				return s
			}
		}
		return t.firstStr("scope", "mode", "source")
	}, "path", "paths", "scope", "mode", "source", "severity", "waitMs", "concurrency")
	reg("lsp_navigation", func(t *ToolRow) string {
		op := t.firstStr("operation", "action")
		where := t.firstStr("filePath", "path", "query")
		if l, ok := t.args["line"].(float64); ok && where != "" {
			where = fmt.Sprintf("%s:%d", where, int(l))
		}
		return strings.TrimSpace(op + " " + where)
	}, "operation", "action", "filePath", "path", "query", "line", "character", "column")
	for _, n := range []string{"ast_grep_replace", "ast_grep_outline"} { // ast_grep_search is drawn as a search
		reg(n, func(t *ToolRow) string { return t.firstStr("pattern", "path", "lang") }, "pattern", "path", "lang", "rewrite", "paths", "selector")
	}
	reg("module_report", func(t *ToolRow) string { return t.str("path") }, "path", "view", "focus", "callGraph", "blastRadius")
	reg("read_symbol", func(t *ToolRow) string {
		return strings.TrimSpace(t.str("path") + " " + t.str("symbol"))
	}, "path", "symbol", "kind")
	reg("read_enclosing", func(t *ToolRow) string {
		p := t.str("path")
		if l, ok := t.args["line"].(float64); ok {
			p = fmt.Sprintf("%s:%d", p, int(l))
		}
		return p
	}, "path", "line", "maxLines", "onOversize")
	reg("symbol_search", func(t *ToolRow) string { return t.str("query") }, "query", "lang", "paths", "limit")
	reg("project_report", func(t *ToolRow) string { return t.firstStr("focus", "view") }, "focus", "view", "limit")
}

// lensSummary is the one line a collapsed pi-lens result shows.
func lensSummary(t *ToolRow) string {
	if t.Status == ToolError {
		return firstNonEmptyLine(t.result)
	}
	if total, ok := detailInt(t.details, "totalDiagnostics"); ok {
		files, hasFiles := detailInt(t.details, "filesChecked")
		switch {
		case total == 0 && hasFiles:
			return fmt.Sprintf("clean · %s checked", plural(files, "file"))
		case total == 0:
			return "clean"
		case hasFiles:
			return fmt.Sprintf("%s in %s", plural(total, "diagnostic"), plural(files, "file"))
		}
		return plural(total, "diagnostic")
	}
	if files, ok := detailInt(t.details, "filesChecked"); ok {
		return fmt.Sprintf("%s checked", plural(files, "file"))
	}
	lines := nonEmptyLines(t.result)
	switch len(lines) {
	case 0:
		return "no output"
	case 1:
		return lines[0]
	}
	return fmt.Sprintf("%s · %s", plural(len(lines), "line"), lines[0])
}

func lensBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status < ToolOK { // still running: nothing to say yet
		return toolBody{}
	}
	if c.want == 0 { // expanded: everything
		return plainBody(t, c)
	}
	sum := ansi.Truncate(lensSummary(t), max(c.width, 1), "…")
	style := c.st.Subtle
	if t.Status == ToolError {
		style = c.st.Err
	}
	total := len(nonEmptyLines(t.result))
	return toolBody{lines: []string{style.Render(sum)}, total: max(total, 1)}
}

func detailInt(d map[string]any, key string) (int, bool) {
	if v, ok := d[key].(float64); ok {
		return int(v), true
	}
	return 0, false
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, strings.TrimSpace(ln))
		}
	}
	return out
}

func firstNonEmptyLine(s string) string {
	if l := nonEmptyLines(s); len(l) > 0 {
		return l[0]
	}
	return ""
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
