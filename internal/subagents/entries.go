package subagents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// EntryBytes bounds how much of a transcript's end the inspector reads.
const EntryBytes = 1 << 20

// Entry is one thing in a child's transcript, for the inspector.
type Entry struct {
	Kind string // task, user, assistant, tool
	Text string // the message text; for a tool, its name and the argument preview
	Tool string
	Args string
	Err  bool // a tool that failed
}

// ReadEntries reads a child's transcript as structured entries, from the end of the file (so a
// large transcript costs the same as a small one). A tool that ends in error marks the
// matching start. A missing or unreadable file gives nil, so a caller can keep what it had.
func ReadEntries(path string) []Entry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := max(st.Size()-EntryBytes, 0)
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	if off > 0 { // started mid-line
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	var out []Entry
	for _, ln := range bytes.Split(buf, []byte("\n")) {
		if len(bytes.TrimSpace(ln)) == 0 {
			continue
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
		if json.Unmarshal(ln, &r) != nil {
			continue
		}
		switch r.RecordType {
		case "tool_start":
			out = append(out, Entry{Kind: "tool", Tool: r.ToolName, Args: r.Args, Text: strings.TrimSpace(r.ToolName + " " + oneLine(r.Args, 80))})
		case "tool_end":
			if r.IsError {
				for i := len(out) - 1; i >= 0; i-- {
					if out[i].Kind == "tool" && out[i].Tool == r.ToolName && !out[i].Err {
						out[i].Err = true
						break
					}
				}
			}
		case "message":
			if strings.TrimSpace(r.Text) == "" {
				continue
			}
			switch r.Role {
			case "assistant":
				out = append(out, Entry{Kind: "assistant", Text: strings.TrimSpace(r.Text)})
			case "user":
				k := "user"
				if r.Source == "initial_prompt" {
					k = "task"
				}
				out = append(out, Entry{Kind: k, Text: strings.TrimSpace(r.Text)})
			}
		}
	}
	return out
}
