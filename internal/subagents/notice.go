package subagents

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Failure is one failed run named in a pi-subagents completion message.
type Failure struct {
	Key   string // the run id, else the child's session file; "" when the message names neither
	Agent string
	Err   string // the first line of the error, "" when the message has none
}

var (
	// the first line of a single completion (formatSingleCompletion) or of a workflow child's (formatIncrementalChildCompletion)
	failedHead = regexp.MustCompile(`^(?:Background task|Detached foreground task|Workflow child) failed: \*\*(.+?)\*\*`)
	// one entry of a "Child runs:" line: key=runId (status)
	childRun = regexp.MustCompile(`([^,\s=]+)=([^,\s]+) \(([a-z]+)\)`)
)

// ParseNotice reads the failed runs out of the text pi-subagents (0.73) sends as `subagent-notify` or
// `subagent-incremental-child-notify`. Those messages carry no status field, so the text is all there is.
func ParseNotice(content string) []Failure {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var out []Failure
	if m := failedHead.FindStringSubmatch(lines[0]); m != nil {
		f := Failure{Agent: m[1]}
		var session string
		for _, ln := range lines[1:] {
			switch {
			case strings.HasPrefix(ln, "Retention-managed async directory: "):
				f.Key = runID(filepath.Base(strings.TrimSpace(strings.TrimPrefix(ln, "Retention-managed async directory: "))))
			case strings.HasPrefix(ln, "Child run: "):
				if id := runID(strings.TrimSpace(strings.TrimPrefix(ln, "Child run: "))); id != "" {
					f.Key = id
				}
			case strings.HasPrefix(ln, "Session file: "), strings.HasPrefix(ln, "Session: "):
				session = strings.TrimSpace(ln[strings.Index(ln, ": ")+2:])
			}
		}
		if strings.HasPrefix(lines[0], "Workflow child") { // its error is an "Error:" line among the head lines
			for i, ln := range lines {
				if strings.HasPrefix(ln, "Error: ") {
					f.Err = errorLine(append([]string{strings.TrimPrefix(ln, "Error: ")}, lines[i+1:]...))
					break
				}
			}
		}
		if f.Key == "" {
			f.Key = session
		}
		if f.Err == "" {
			f.Err = summaryError(lines, f.Agent)
		}
		out = append(out, f)
	}
	// a completed workflow or multi-child run can still name a failed child
	for _, ln := range lines {
		if !strings.HasPrefix(ln, "Child runs: ") {
			continue
		}
		for _, m := range childRun.FindAllStringSubmatch(ln, -1) {
			if m[3] != "failed" {
				continue
			}
			id := runID(m[2])
			if len(out) > 0 && id != "" && out[0].Key == id {
				continue
			}
			out = append(out, Failure{Key: id, Agent: m[1]})
		}
	}
	return out
}

// Failed reports whether a completion message's text says a run failed.
func Failed(content string) bool { return len(ParseNotice(content)) > 0 }

func runID(s string) string {
	if s == "unavailable" {
		return ""
	}
	return s
}

// summaryError is the first line of a failed run's summary: the text after the blank line under the head, without
// the "<agent>:" line pi-subagents puts before a child's output.
func summaryError(lines []string, agent string) string {
	i := 1
	for i < len(lines) && strings.TrimSpace(lines[i]) != "" { // a receipt line may follow the head
		i++
	}
	var rest []string
	for _, ln := range lines[min(i, len(lines)):] {
		if strings.TrimSpace(ln) == agent+":" {
			continue
		}
		rest = append(rest, ln)
	}
	return errorLine(rest)
}

// errorLine is the first line that says something: not blank, not pi-subagents' fan-out count, without an "Error: "
// prefix. It stops at the lines pi-subagents adds after a summary.
func errorLine(lines []string) string {
	for _, ln := range lines {
		ln = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "Error: "))
		switch {
		case ln == "", strings.HasPrefix(ln, "Run fan-out: "):
			continue
		case ln == "(no output)", strings.HasPrefix(ln, "Retention-managed async directory: "), strings.HasPrefix(ln, "Session file: "),
			strings.HasPrefix(ln, "Status: "):
			return ""
		}
		return ln
	}
	return ""
}
