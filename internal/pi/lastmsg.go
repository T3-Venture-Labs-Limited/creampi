package pi

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// lastMsgWindow is how much of the end of a session file is looked at for its
// latest user message: tool output can be megabytes, and the message wanted is
// near the end.
const lastMsgWindow = 256 * 1024

// LastUserMessage returns the latest user message of a session (clipped to
// FirstMax characters), read from the end of the file. It is for showing in the
// browser's side pane and is deliberately not part of the persisted index. It
// returns "" when the window holds no user message with text.
func LastUserMessage(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return ""
	}
	start := max(st.Size()-lastMsgWindow, 0)
	buf := make([]byte, st.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return ""
	}
	if start > 0 { // the window begins inside a line: drop that line
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		} else {
			return ""
		}
	}
	for end := len(buf); end > 0; {
		i := bytes.LastIndexByte(buf[:end], '\n')
		line := bytes.TrimRight(buf[i+1:end], "\r\n")
		end = max(i, 0)
		if i < 0 {
			end = 0
		}
		if messageRole(line) != "user" {
			continue
		}
		var msg struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &msg) == nil {
			if t := firstText(msg.Message.Content); t != "" {
				return t
			}
		}
	}
	return ""
}
