// Package overrides keeps the session-only switches (skills turned off, memory
// injection off) per session file, so they can be re-sent to the bridge after
// every hello: after Apply, a reload, or a restart of Pi (design S5). It is a
// creampi file; no Pi settings file is touched.
package overrides

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
)

// Session is the switches of one session.
type Session struct {
	SkillsOff []string `json:"skillsOff,omitempty"`
	MemoryOff bool     `json:"memoryOff,omitempty"`
}

// Empty reports whether nothing is switched.
func (s Session) Empty() bool { return len(s.SkillsOff) == 0 && !s.MemoryOff }

// Store reads and writes session-overrides.json (mode 0600).
type Store struct {
	path string
	mu   sync.Mutex
	data map[string]Session
}

// Path is <state>/creampi/session-overrides.json under the XDG state folder.
func Path(stateDir string) string { return filepath.Join(stateDir, "session-overrides.json") }

// Open loads the store; a missing or unreadable file is an empty store.
func Open(path string) *Store {
	s := &Store{path: path, data: map[string]Session{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.data)
		if s.data == nil {
			s.data = map[string]Session{}
		}
	}
	return s
}

// sessionID matches Pi's session file names: <timestamp>_<id>.jsonl.
var sessionID = regexp.MustCompile(`_([0-9a-fA-F]{8}-[0-9a-fA-F-]{27})\.jsonl$`)

// key identifies a session by its id when the file name has one. A session that
// has no messages yet gets a new file name (a new timestamp, the same id) each
// time Pi restarts, so the path alone would lose the switches on Apply.
func key(sessionFile string) string {
	if m := sessionID.FindStringSubmatch(sessionFile); m != nil {
		return "id:" + m[1]
	}
	return sessionFile
}

// Get returns a session's switches.
func (s *Store) Get(sessionFile string) Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.data[key(sessionFile)]; ok {
		return cur
	}
	return s.data[sessionFile] // switches saved before sessions were keyed by id
}

// SetSkill turns one skill off (or back on) for a session.
func (s *Store) SetSkill(sessionFile, skillPath string, off bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.get(sessionFile)
	set := map[string]bool{}
	for _, p := range cur.SkillsOff {
		set[p] = true
	}
	if off {
		set[skillPath] = true
	} else {
		delete(set, skillPath)
	}
	cur.SkillsOff = nil
	for p := range set {
		cur.SkillsOff = append(cur.SkillsOff, p)
	}
	sort.Strings(cur.SkillsOff)
	return s.put(sessionFile, cur)
}

// SetMemoryOff turns memory injection off (or on) for a session.
func (s *Store) SetMemoryOff(sessionFile string, off bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.get(sessionFile)
	cur.MemoryOff = off
	return s.put(sessionFile, cur)
}

// get is Get without the lock.
func (s *Store) get(sessionFile string) Session {
	if cur, ok := s.data[key(sessionFile)]; ok {
		return cur
	}
	return s.data[sessionFile]
}

func (s *Store) put(sessionFile string, cur Session) error {
	if sessionFile == "" {
		return errors.New("no session file yet: send a message first")
	}
	delete(s.data, sessionFile) // an old path-keyed entry moves to the id key
	if cur.Empty() {
		delete(s.data, key(sessionFile))
	} else {
		s.data[key(sessionFile)] = cur
	}
	return s.save()
}

func (s *Store) save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".overrides-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}
