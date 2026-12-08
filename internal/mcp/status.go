package mcp

import (
	"regexp"
	"strconv"
	"strings"
)

// Status is one server's state as Pi's /mcp text reports it.
type Status struct {
	State    string // connected, connecting, failed, disabled, needs sign-in, or Pi's own word
	Tools    int
	Exposure string
	Detail   []string // the indented lines under it, such as the connection error
}

// NeedsSignIn reports whether the server asks the user to sign in.
func (s Status) NeedsSignIn() bool {
	return strings.Contains(s.State, "sign-in") || strings.Contains(s.State, "sign in") || s.State == "needs-auth"
}

var statusLine = regexp.MustCompile(`^([A-Za-z0-9_-]+): ([^,(]+?)(?:, (\d+) tools?)?(?: \(([^)]*)\))?\s*$`)

// ParseStatus reads the text of Pi's /mcp command (design S7a). Lines that do
// not fit are kept as detail of the server above them, so nothing Pi says is
// lost. The start-up warning, which repeats the failures, is skipped.
func ParseStatus(text string) map[string]Status {
	out := map[string]Status{}
	last := ""
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, "MCP servers need attention") {
			return map[string]Status{}
		}
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if ln[0] != ' ' && ln[0] != '\t' {
			if m := statusLine.FindStringSubmatch(ln); m != nil {
				n, _ := strconv.Atoi(m[3])
				exp := m[4]
				if i := strings.Index(exp, ","); i >= 0 {
					exp = exp[:i]
				}
				out[m[1]] = Status{State: strings.TrimSpace(m[2]), Tools: n, Exposure: exp}
				last = m[1]
				continue
			}
		}
		if last != "" {
			s := out[last]
			s.Detail = append(s.Detail, strings.TrimSpace(ln))
			out[last] = s
		}
	}
	return out
}

var (
	userinfo = regexp.MustCompile(`(://)[^/@\s]+@`)
	query    = regexp.MustCompile(`(https?://[^\s?]+)\?[^\s]*`)
	bearer   = regexp.MustCompile(`(?i)(bearer|basic|token|api[_-]?key)[ =:]+[A-Za-z0-9._~+/=-]{6,}`)
)

// Scrub removes credentials that a connection error might quote: URL userinfo,
// query strings and bearer-like values.
func Scrub(s string) string {
	s = userinfo.ReplaceAllString(s, "$1")
	s = query.ReplaceAllString(s, "$1")
	return bearer.ReplaceAllString(s, "$1 •••")
}
