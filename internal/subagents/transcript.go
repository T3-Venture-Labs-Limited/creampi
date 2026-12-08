package subagents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// TailBytes bounds how much of a transcript is read from its end.
const TailBytes = 256 << 10

// Tail returns the last n lines of a child's transcript as plain text: what the
// child said, and the tools it ran. The file is JSON lines (pi-subagents'
// transcript); only the end is read, so a large file costs the same as a small
// one. A missing file gives nothing.
func Tail(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := max(st.Size()-TailBytes, 0)
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	if off > 0 { // we started mid-line: drop the partial first line
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	var out []string
	for _, ln := range bytes.Split(buf, []byte("\n")) {
		out = append(out, transcriptLines(ln)...)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// transcriptLines turns one record into zero or more display lines.
func transcriptLines(raw []byte) []string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var r struct {
		RecordType string `json:"recordType"`
		Role       string `json:"role"`
		Text       string `json:"text"`
		ToolName   string `json:"toolName"`
		Args       string `json:"argsPreview"`
		IsError    bool   `json:"isError"`
		Source     string `json:"sourceEventType"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	switch r.RecordType {
	case "tool_start":
		return []string{"▸ " + strings.TrimSpace(r.ToolName+" "+oneLine(r.Args, 80))}
	case "tool_end":
		if r.IsError {
			return []string{"  ✗ " + r.ToolName + " failed"}
		}
		return nil
	case "message":
		if r.Text == "" {
			return nil
		}
		switch r.Role {
		case "assistant":
			return prefixed("› ", r.Text)
		case "user":
			if r.Source == "initial_prompt" {
				return prefixed("task: ", r.Text)
			}
			return prefixed("user: ", r.Text)
		}
	}
	return nil
}

func prefixed(p, text string) []string {
	var out []string
	for i, ln := range strings.Split(strings.TrimSpace(text), "\n") {
		ln = strings.TrimRight(ln, " \t")
		if ln == "" {
			continue
		}
		ln = oneLine(ln, 150)
		if i == 0 {
			ln = p + ln
		} else {
			ln = strings.Repeat(" ", len([]rune(p))) + ln
		}
		out = append(out, ln)
	}
	return out
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}
