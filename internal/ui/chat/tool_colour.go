package chat

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// toolStyle is the colour of a tool's name, by what the tool does, so the kinds of work can be told apart at a glance:
// what changes files, what reads, what searches, what goes to the web and what hands work to another agent.
func toolStyle(name string, st *theme.Styles) lipgloss.Style {
	if to, ok := aliases[name]; ok {
		name = to
	}
	switch name {
	case "edit", "write":
		return st.Warn
	case "read":
		return st.Info
	case "grep", "find", "ls":
		return st.Accent
	case "web":
		return st.Secondary
	case "bash", "shell":
		return st.OK
	case "subagent", "codemode":
		return st.Primary
	}
	return st.ToolName
}

var countsRe = regexp.MustCompile(`\+\d+ −\d+`)

// countsColoured draws a result summary, with the "+N −M" of a change in the added and removed colours.
func countsColoured(s string, k bodyKind, st *theme.Styles) string {
	at := countsRe.FindStringIndex(s)
	if at == nil || (k != kindEdit && k != kindBash) {
		return st.ToolMeta.Render(s)
	}
	out := ""
	if at[0] > 0 {
		out = st.ToolMeta.Render(s[:at[0]])
	}
	out += changeCounts(s[at[0]:at[1]], st)
	if at[1] < len(s) {
		out += st.ToolMeta.Render(s[at[1]:])
	}
	return out
}

// changeCounts draws "+N −M".
func changeCounts(s string, st *theme.Styles) string {
	add, del, _ := strings.Cut(s, " ")
	return lipgloss.NewStyle().Foreground(st.T.DiffAdd).Render(add) + " " + lipgloss.NewStyle().Foreground(st.T.DiffDel).Render(del)
}

// shellColoured draws "$ command" with the prompt mark and the command's syntax in colour.
func shellColoured(s string, hl *render.Highlighter, st *theme.Styles) string {
	cmd, ok := strings.CutPrefix(s, "$ ")
	if !ok {
		return st.Base.Render(s)
	}
	if ls := hl.Lines(cmd, "command.sh"); len(ls) == 1 {
		cmd = ls[0]
	}
	return st.OK.Bold(true).Render("$") + " " + cmd
}

var (
	outBadRe  = regexp.MustCompile(`^\s*(?:--- FAIL|FAIL\b|FAILED\b|[Ee]rror(?:\[\w+\])?:|ERROR\b|fatal:|panic:|✗|✘|×|not ok\b)`)
	outGoodRe = regexp.MustCompile(`^\s*(?:--- PASS|PASS\b|PASSED\b|ok\s|✓|✔)`)
	outWarnRe = regexp.MustCompile(`^\s*(?:[Ww]arning(?:\[\w+\])?:|WARN(?:ING)?\b)`)
)

// outputStyler colours the lines of a command's output that say how something went, and the lines of a diff when the
// output holds one. Every other line keeps the plain style.
func outputStyler(text string, plain lipgloss.Style, st *theme.Styles) func(string) string {
	isDiff := strings.HasPrefix(text, "diff --git ") || strings.Contains(text, "\ndiff --git ") || strings.Contains(text, "\n@@ -") || strings.HasPrefix(text, "@@ -")
	add, del := lipgloss.NewStyle().Foreground(st.T.DiffAdd), lipgloss.NewStyle().Foreground(st.T.DiffDel)
	return func(s string) string {
		if isDiff {
			switch {
			case strings.HasPrefix(s, "diff --git "), strings.HasPrefix(s, "+++ "), strings.HasPrefix(s, "--- "), strings.HasPrefix(s, "index "):
				return st.Muted.Render(s)
			case strings.HasPrefix(s, "@@ -"):
				return st.Info.Render(s)
			case strings.HasPrefix(s, "+"):
				return add.Render(s)
			case strings.HasPrefix(s, "-"):
				return del.Render(s)
			}
		}
		switch {
		case outBadRe.MatchString(s):
			return st.Err.Render(s)
		case outGoodRe.MatchString(s):
			return st.OK.Render(s)
		case outWarnRe.MatchString(s):
			return st.Warn.Render(s)
		}
		return plain.Render(s)
	}
}
