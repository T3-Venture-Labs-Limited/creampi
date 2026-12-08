package pi

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// Prompt is one thing the user typed in a session.
type Prompt struct {
	Text string
	At   time.Time
	File string // the session it was typed in
}

// UserPrompts reads what the user typed in one session file, oldest first. Only the lines that
// are user messages are read whole, so a session full of long tool results costs little. A
// prompt longer than maxWholeLine is left out.
func UserPrompts(file string) []Prompt {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Prompt
	r := bufio.NewReaderSize(f, lineBuf)
	for {
		line, whole, err := readLine(r, func(prefix []byte) bool { return messageRole(prefix) == "user" })
		if len(line) > 0 && whole && messageRole(line) == "user" {
			var e struct {
				Timestamp time.Time `json:"timestamp"`
			}
			_ = json.Unmarshal(line, &e) // a line without a readable time is still a prompt
			if text := strings.TrimSpace(messageText(line)); text != "" {
				out = append(out, Prompt{Text: text, At: e.Timestamp, File: file})
			}
		}
		if err != nil {
			return out
		}
	}
}

// RecentPrompts reads the prompts of the newest sessions in dir, newest first: at most files
// sessions (the file skip is not one of them) and at most limit prompts. A prompt typed again
// is listed once, where it was typed last.
func RecentPrompts(dir, skip string, files, limit int) []Prompt {
	var out []Prompt
	seen := map[string]bool{}
	for _, file := range ListSessions(dir) {
		if file == skip {
			continue
		}
		if files--; files < 0 {
			break
		}
		ps := UserPrompts(file)
		for i := len(ps) - 1; i >= 0; i-- {
			if seen[ps[i].Text] {
				continue
			}
			seen[ps[i].Text] = true
			if out = append(out, ps[i]); len(out) >= limit {
				return out
			}
		}
	}
	return out
}
