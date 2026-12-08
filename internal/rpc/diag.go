package rpc

import (
	"strings"
	"time"
)

// DiagWindow is how long after Pi starts its stderr lines can become notices; later
// output is a plugin talking, not a startup problem.
const DiagWindow = 30 * time.Second

// maxDiags bounds how many distinct lines one Pi process can raise as notices, so a
// chatty extension cannot fill the chat.
const maxDiags = 20

// ParseDiag recognises the problems Pi writes to stderr while it starts: lines that
// begin "Warning: " (a malformed extension package, for example) or "Error: " (an
// extension that failed to load). Hints and anything else are not notices; they stay in
// the stderr tail that a crash report shows. Pi's warning that --session-id created a
// new session is not one either: creampi passes --session-id only to start a new
// session, so that is the outcome it asked for.
func ParseDiag(line string) (level, text string, ok bool) {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "Warning: "):
		text = strings.TrimSpace(strings.TrimPrefix(line, "Warning: "))
		if strings.HasPrefix(text, "No project session found with id ") && strings.Contains(text, "creating a new session with that id") {
			return "", "", false
		}
		return "warning", text, true
	case strings.HasPrefix(line, "Error: "):
		return "error", strings.TrimSpace(strings.TrimPrefix(line, "Error: ")), true
	}
	return "", "", false
}

// StartupFailure turns the stderr tail of a Pi that did not start into one sentence:
// the first "Error:" line, which names the extension that failed, else the last line.
func StartupFailure(tail []string) string {
	for _, l := range tail {
		if level, text, ok := ParseDiag(l); ok && level == "error" {
			return text
		}
	}
	for i := len(tail) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(tail[i]); s != "" {
			return s
		}
	}
	return ""
}
