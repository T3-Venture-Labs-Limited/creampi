package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Summary is one session in the picker.
type Summary struct {
	File     string
	ID       string
	Cwd      string
	Name     string // session_info name, else the first user message
	First    string // first user message, at most FirstMax runes
	Parent   string // header parentSession: the session this one was forked from
	Named    bool   // Name comes from a session_info entry, not the first message
	Messages int
	Mod      time.Time
}

// FirstMax is the longest first-message text kept in a summary, and so the
// longest message text the persisted index ever holds.
const FirstMax = 200

// Cache remembers a summary so an unchanged file is not read again.
type Cache map[string]cached

type cached struct {
	Mod time.Time
	Sum Summary
}

// Scan reads the session files in dir (newest first). Unchanged files are
// taken from cache.
func Scan(dir string, cache Cache) []Summary {
	files := ListSessions(dir)
	return scanFiles(files, cache)
}

// AllSessionFiles lists every session file under the profile's sessions root
// (newest names first). Run folders of subagents sit deeper and are not listed.
func AllSessionFiles(agentDir string) []string {
	matches, _ := filepath.Glob(filepath.Join(agentDir, "sessions", "*", "*.jsonl"))
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	return matches
}

// ScanAll reads every folder under the profile's sessions root.
func ScanAll(agentDir string, cache Cache) []Summary {
	return scanFiles(AllSessionFiles(agentDir), cache)
}

func scanFiles(files []string, cache Cache) []Summary {
	if cache == nil {
		cache = Cache{}
	}
	ready, todo := Plan(files, cache)
	for sum := range ReadAll(todo, 0) {
		cache.Put(sum)
		ready = append(ready, sum)
	}
	sort.SliceStable(ready, func(i, j int) bool { return ready[i].File > ready[j].File })
	return ready
}

// Pending is a session file whose summary is not in the cache (new or changed).
type Pending struct {
	File string
	Mod  time.Time
}

// Plan stats the files and splits them: the summaries the cache already has, and
// the files that must be read. It does no file reading, so it is fast even for
// thousands of sessions.
func Plan(files []string, cache Cache) (ready []Summary, todo []Pending) {
	for _, f := range files {
		if strings.HasSuffix(f, ".creampi.lock") || !strings.HasSuffix(f, ".jsonl") {
			continue
		}
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		if c, ok := cache[f]; ok && c.Mod.Equal(st.ModTime()) {
			ready = append(ready, c.Sum)
			continue
		}
		todo = append(todo, Pending{File: f, Mod: st.ModTime()})
	}
	return ready, todo
}

// Put remembers a summary read by ReadAll.
func (c Cache) Put(s Summary) { c[s.File] = cached{Mod: s.Mod, Sum: s} }

// ReadAll reads the files with several workers and sends each summary as it is
// done; the channel closes when all are read. Unreadable files and files that
// are not sessions are skipped. workers <= 0 means one per CPU (at most 8).
func ReadAll(todo []Pending, workers int) <-chan Summary {
	if workers <= 0 {
		workers = min(runtime.NumCPU(), 8)
	}
	out := make(chan Summary, workers*2)
	jobs := make(chan Pending)
	var wg sync.WaitGroup
	for range max(workers, 1) {
		wg.Go(func() {
			for p := range jobs {
				if sum, err := summarize(p.File, p.Mod); err == nil {
					out <- sum
				}
			}
		})
	}
	go func() {
		for _, p := range todo {
			jobs <- p
		}
		close(jobs)
		wg.Wait()
		close(out)
	}()
	return out
}

// lineBuf is the read buffer; a line longer than it is looked at by its start.
const lineBuf = 64 * 1024

// maxWholeLine is the longest line read whole (to get the first user message).
const maxWholeLine = 8 << 20

// summarize reads a session file for the picker: its folder, name, first user
// message and message count. The files can be tens of MB, mostly tool output,
// so a line is parsed only when it can matter: the header, a session_info, and
// the first user message. Other message lines are classified by their start.
func summarize(file string, mod time.Time) (Summary, error) {
	f, err := os.Open(file)
	if err != nil {
		return Summary{}, err
	}
	defer f.Close()
	s := Summary{File: file, Mod: mod}
	r := bufio.NewReaderSize(f, lineBuf)
	first := true
	for {
		line, whole, err := readLine(r, func(prefix []byte) bool {
			return first || (s.First == "" && messageRole(prefix) == "user") || isSessionInfo(prefix)
		})
		if len(line) > 0 {
			if first {
				first = false
				var h struct {
					Header
					Type string `json:"type"`
				}
				if json.Unmarshal(line, &h) != nil || h.Type != "session" {
					return Summary{}, errNotSession
				}
				s.ID, s.Cwd, s.Parent = h.ID, h.Cwd, h.ParentSession
			} else if isSessionInfo(line) {
				var info struct {
					Name string `json:"name"`
				}
				if whole && json.Unmarshal(line, &info) == nil && info.Name != "" {
					s.Name, s.Named = info.Name, true
				}
			} else if role := messageRole(line); role != "" {
				if role == "user" || role == "assistant" {
					s.Messages++
				}
				if role == "user" && s.First == "" && whole {
					var msg struct {
						Message struct {
							Content json.RawMessage `json:"content"`
						} `json:"message"`
					}
					if json.Unmarshal(line, &msg) == nil {
						s.First = firstText(msg.Message.Content)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if first {
		return Summary{}, errNotSession
	}
	if s.Name == "" {
		s.Name = s.First
	}
	return s, nil
}

// readLine returns the next line. A line that fits the buffer comes back whole.
// A longer one comes back as its start only (whole=false) unless wantWhole says
// the start shows it is needed, in which case up to maxWholeLine bytes are read.
// The returned slice is valid until the next call.
func readLine(r *bufio.Reader, wantWhole func(prefix []byte) bool) (line []byte, whole bool, err error) {
	chunk, err := r.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return bytes.TrimRight(chunk, "\r\n"), true, err
	}
	var buf []byte
	need := wantWhole(chunk)
	if need {
		buf = append(buf, chunk...)
	}
	start := append([]byte(nil), chunk[:min(len(chunk), 4096)]...) // the chunk is overwritten by the next read
	whole = true
	for err == bufio.ErrBufferFull {
		chunk, err = r.ReadSlice('\n')
		if need && len(buf) < maxWholeLine {
			buf = append(buf, chunk...)
		} else {
			whole = false
		}
	}
	if need && whole {
		return bytes.TrimRight(buf, "\r\n"), true, err
	}
	return start, false, err
}

var (
	typeMessage     = []byte(`"type":"message"`)
	typeSessionInfo = []byte(`"type":"session_info"`)
	messageKey      = []byte(`"message":{"role":"`)
)

// isSessionInfo tells a session_info entry from the start of its line.
func isSessionInfo(line []byte) bool {
	return bytes.Contains(line[:min(len(line), 80)], typeSessionInfo)
}

// messageRole reads the role of a message entry from the start of its line:
// "user", "assistant", "toolResult" … or "" when the line is not a message.
func messageRole(line []byte) string {
	head := line[:min(len(line), 1024)]
	if !bytes.Contains(head[:min(len(head), 80)], typeMessage) {
		return ""
	}
	i := bytes.Index(head, messageKey)
	if i < 0 {
		return ""
	}
	rest := head[i+len(messageKey):]
	j := bytes.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return string(rest[:j])
}

func firstText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return clip(oneLine(text), FirstMax)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			return clip(oneLine(b.Text), FirstMax)
		}
	}
	return ""
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n"); i >= 0 {
		s = s[:i]
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

var errNotSession = errString("not a session")

type errString string

func (e errString) Error() string { return string(e) }
