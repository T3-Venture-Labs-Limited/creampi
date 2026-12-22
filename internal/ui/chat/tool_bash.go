package chat

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Pi's bash tool ends a failed command's output with one status paragraph.
var bashStatusRe = regexp.MustCompile(`(?s)\n*(Command exited with code (-?\d+)|Command timed out after [\d.]+ seconds|Command aborted|Command terminated without an exit code)\s*$`)

// bashStatus splits the status paragraph off a result: the output, the exit code
// (-1 when there is none or it is not an exit), and the status text ("" when absent).
func bashStatus(result string) (out string, code int, status string) {
	m := bashStatusRe.FindStringSubmatchIndex(result)
	if m == nil {
		return result, 0, ""
	}
	status = result[m[2]:m[3]]
	code = -1
	if m[4] >= 0 {
		code, _ = strconv.Atoi(result[m[4]:m[5]])
	}
	return result[:m[0]], code, status
}

func bashSummary(t *ToolRow) (string, bool) {
	if t.Status < ToolOK {
		return "", false
	}
	_, code, status := bashStatus(t.result)
	switch {
	case status == "":
		return "", false
	case code >= 0:
		return fmt.Sprintf("exit %d", code), true
	case strings.HasPrefix(status, "Command timed out"):
		return "timed out", true
	case strings.HasPrefix(status, "Command aborted"):
		return "aborted", true
	}
	return "no exit code", true
}

// bashBody shows the end of the output, where a build or test run says what happened.
func bashBody(t *ToolRow, c bodyCtx) toolBody {
	txt, _, _ := bashStatus(t.result)
	txt = strings.TrimRight(txt, "\n")
	if strings.TrimSpace(txt) == "" {
		return toolBody{}
	}
	all := strings.Split(ansi.Wrap(txt, c.width, ""), "\n")
	show := all
	if c.want > 0 && len(all) > c.want {
		show = all[len(all)-c.want:]
	}
	// a failed command says so in its header; in its output only the lines that name a failure are red
	line := outputStyler(txt, c.st.Subtle, c.st)
	out := make([]string, len(show))
	for i, s := range show {
		out[i] = line(s)
	}
	return toolBody{lines: out, total: len(all), tail: true}
}

func init() {
	registry["bash"] = toolRenderer{
		main:    func(t *ToolRow) string { return "$ " + t.str("command") },
		skip:    []string{"command"},
		summary: bashSummary,
		body:    bashBody,
		kind:    kindBash,
		bare:    true,
	}
}
