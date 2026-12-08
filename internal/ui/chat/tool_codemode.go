package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// scriptLines is a codemode script without its leading options line, which is
// configuration, not code.
func scriptLines(code string) []string {
	code = strings.TrimRight(code, "\n")
	if code == "" {
		return nil
	}
	lines := strings.Split(code, "\n")
	if strings.HasPrefix(strings.TrimSpace(lines[0]), "// @options:") {
		lines = lines[1:]
	}
	return lines
}

func codemodeMain(t *ToolRow) string {
	for _, l := range scriptLines(t.str("code")) {
		if s := strings.TrimSpace(l); s != "" {
			return s
		}
	}
	return ""
}

func codemodeSummary(t *ToolRow) (string, bool) {
	if n := len(scriptLines(t.str("code"))); n > 0 {
		return plural(n, "line"), false
	}
	return "", false
}

// codemodeBody shows the script. The calls the script makes are their own rows,
// nested under this one. Expanded, the script's output follows the script.
func codemodeBody(t *ToolRow, c bodyCtx) toolBody {
	script := strings.Join(scriptLines(t.str("code")), "\n")
	body := codeBody(script, "script.js", c)
	if c.want == 0 && t.Status >= ToolOK && strings.TrimSpace(t.result) != "" {
		style := c.st.Subtle
		if t.Status == ToolError {
			style = c.st.Err
		}
		body.lines = append(body.lines, c.st.Faint.Render(strings.Repeat("─", min(c.width, 24))))
		for _, ln := range strings.Split(ansi.Wrap(strings.TrimRight(t.result, "\n"), c.width, ""), "\n") {
			body.lines = append(body.lines, style.Render(ln))
		}
		body.total = len(body.lines)
	}
	return body
}

func init() {
	registry["codemode"] = toolRenderer{
		main:    codemodeMain,
		skip:    []string{"code"},
		summary: codemodeSummary,
		body:    codemodeBody,
		kind:    kindOther,
	}
}
