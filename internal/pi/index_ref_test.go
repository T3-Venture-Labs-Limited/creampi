package pi

import (
	"bufio"
	"encoding/json"
	"os"
	"time"
)

// summarizeReference is the original, simple reader: it parses every line. The
// fast reader must give the same answers.
func summarizeReference(file string, mod time.Time) (Summary, error) {
	f, err := os.Open(file)
	if err != nil {
		return Summary{}, err
	}
	defer f.Close()
	s := Summary{File: file, Mod: mod}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	first := true
	for sc.Scan() {
		line := sc.Bytes()
		var head struct {
			Type string `json:"type"`
			ID   string `json:"id"`
			Cwd  string `json:"cwd"`
			Name string `json:"name"`
		}
		if json.Unmarshal(line, &head) != nil {
			continue
		}
		if first {
			first = false
			if head.Type != "session" {
				return Summary{}, errNotSession
			}
			var h Header
			_ = json.Unmarshal(line, &h)
			s.ID, s.Cwd, s.Parent = h.ID, h.Cwd, h.ParentSession
			continue
		}
		if head.Type == "session_info" && head.Name != "" {
			s.Name, s.Named = head.Name, true
		}
		if head.Type != "message" {
			continue
		}
		var msg struct {
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		if msg.Message.Role == "user" || msg.Message.Role == "assistant" {
			s.Messages++
		}
		if s.First == "" && msg.Message.Role == "user" {
			s.First = firstText(msg.Message.Content)
		}
	}
	if s.Name == "" {
		s.Name = s.First
	}
	return s, nil
}
