package pi

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// EncodeCwd is Pi's folder name for a working directory: the leading
// separator is dropped, "/", "\" and ":" become "-", wrapped in "--…--".
func EncodeCwd(cwd string) string {
	s := strings.TrimLeft(cwd, "/\\")
	s = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(s)
	return "--" + s + "--"
}

// SessionDirOpts are the inputs Pi uses to find its session folder.
type SessionDirOpts struct {
	AgentDir string
	Cwd      string
	Flag     string   // --session-dir
	Env      []string // process environment
}

// SessionDir resolves where Pi stores sessions for cwd. Precedence (settings.md,
// cli.md): --session-dir, PI_CODING_AGENT_SESSION_DIR, settings.json
// "sessionDir" (relative paths resolve from cwd), then
// <agentDir>/sessions/<encoded cwd>. The first three name the folder itself
// (verified: Pi writes session files directly into it).
func SessionDir(o SessionDirOpts) string {
	if o.Flag != "" {
		return abs(o.Flag, o.Cwd)
	}
	for _, kv := range o.Env {
		if v, ok := strings.CutPrefix(kv, "PI_CODING_AGENT_SESSION_DIR="); ok && v != "" {
			return abs(v, o.Cwd)
		}
	}
	if b, err := os.ReadFile(filepath.Join(o.AgentDir, "settings.json")); err == nil {
		var s struct {
			SessionDir string `json:"sessionDir"`
		}
		if json.Unmarshal(b, &s) == nil && s.SessionDir != "" {
			return abs(s.SessionDir, o.Cwd)
		}
	}
	return filepath.Join(o.AgentDir, "sessions", EncodeCwd(o.Cwd))
}

func abs(p, cwd string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		p = filepath.Join(h, p[2:])
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// Header is the first line of a session file.
type Header struct {
	ID            string `json:"id"`
	Cwd           string `json:"cwd"`
	ParentSession string `json:"parentSession"`
	Timestamp     string `json:"timestamp"`
}

// ReadHeader reads and validates a session file's header line.
func ReadHeader(file string) (Header, error) {
	f, err := os.Open(file)
	if err != nil {
		return Header{}, err
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, 64<<10).ReadBytes('\n')
	if len(line) == 0 && err != nil {
		return Header{}, fmt.Errorf("%s: empty session file", file)
	}
	var h struct {
		Type string `json:"type"`
		Header
	}
	if err := json.Unmarshal(line, &h); err != nil || h.Type != "session" {
		return Header{}, fmt.Errorf("%s: not a session file", file)
	}
	return h.Header, nil
}

// ListSessions returns the session files in dir, newest first. File names start
// with a sortable timestamp.
func ListSessions(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	sort.Sort(sort.Reverse(sort.StringSlice(m)))
	return m
}

// Target is what to open.
type Target struct {
	File string // existing session file, or ""
	Fork string // existing session file to copy into a new session (pi --fork)
	ID   string // for a new session: the id to pass as --session-id
	New  bool
}

// ResolveOpts describes the user's request.
type ResolveOpts struct {
	SessionDirOpts
	Continue bool
	Session  string // --session <path|id>
}

// ErrAmbiguous is returned when an id prefix matches several sessions.
var ErrAmbiguous = errors.New("ambiguous session id")

// Resolve turns -c / --session into one concrete file before Pi starts, so the
// lock and conflict checks can run first (design D9). With neither option it
// returns a new session with a fresh id.
func Resolve(o ResolveOpts) (Target, error) {
	dir := SessionDir(o.SessionDirOpts)
	switch {
	case o.Session != "":
		if st, err := os.Stat(o.Session); err == nil && !st.IsDir() {
			p, _ := filepath.Abs(o.Session)
			return Target{File: p}, nil
		}
		return findByID(o, dir)
	case o.Continue:
		if l := ListSessions(dir); len(l) > 0 {
			return Target{File: l[0]}, nil
		}
	}
	return Target{ID: NewID(), New: true}, nil
}

func findByID(o ResolveOpts, dir string) (Target, error) {
	var hits []string
	scan := func(d string) {
		m, _ := filepath.Glob(filepath.Join(d, "*_"+o.Session+"*.jsonl"))
		hits = append(hits, m...)
	}
	scan(dir)
	if len(hits) == 0 { // other folders under the default root
		if root := filepath.Join(o.AgentDir, "sessions"); !strings.HasPrefix(dir, root) || dir == root {
			scan(root)
		} else {
			m, _ := filepath.Glob(filepath.Join(root, "*", "*_"+o.Session+"*.jsonl"))
			hits = append(hits, m...)
		}
	}
	switch len(hits) {
	case 0:
		return Target{}, fmt.Errorf("no session matches %q", o.Session)
	case 1:
		return Target{File: hits[0]}, nil
	}
	sort.Strings(hits)
	return Target{}, fmt.Errorf("%w %q: %s", ErrAmbiguous, o.Session, strings.Join(hits, ", "))
}

// NewID makes a random UUID (v4) for --session-id.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
