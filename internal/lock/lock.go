// Package lock keeps two creampi windows from writing one Pi session at the
// same time (design D9). The lock is a small sidecar file beside the session:
// "<session>.jsonl.creampi.lock". Its suffix is not ".jsonl", so Pi's own
// session listing never sees it, and creampi never writes session entries.
package lock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Suffix is appended to the session file name.
const Suffix = ".creampi.lock"

// Info is what the lock file records about its owner.
type Info struct {
	PID        int    `json:"pid"`
	Host       string `json:"host"`
	StartTicks uint64 `json:"startTicks"` // /proc/<pid>/stat field 22; 0 = unknown
	Version    string `json:"creampiVersion"`
}

// HeldError says another live creampi owns the session.
type HeldError struct {
	File string
	By   Info
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("session is open in another creampi (pid %d on %s)", e.By.PID, e.By.Host)
}

// Path is the lock file for a session file.
func Path(sessionFile string) string { return sessionFile + Suffix }

// Lock is a held lock.
type Lock struct {
	session string
	path    string
	me      Info
}

// Hooks are replaceable for tests.
var (
	hostname = os.Hostname
	pid      = os.Getpid
)

// Self describes this process.
func self(version string) Info {
	h, _ := hostname()
	p := pid()
	return Info{PID: p, Host: h, StartTicks: StartTicks(p), Version: version}
}

// Acquire takes the lock for sessionFile. The file need not exist yet (a brand
// new session). It returns *HeldError when a live creampi holds it. A lock left
// by a dead process, or by a recycled pid, is replaced without asking.
func Acquire(sessionFile, version string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(sessionFile), 0o755); err != nil {
		return nil, err
	}
	l := &Lock{session: sessionFile, path: Path(sessionFile), me: self(version)}
	body, _ := json.Marshal(l.me)
	for attempt := 0; attempt < 5; attempt++ {
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, werr := f.Write(append(body, '\n'))
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(l.path)
				return nil, errors.Join(werr, cerr)
			}
			return l, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		owner, ok := readOwner(l.path)
		if !ok { // gone already, or caught mid-write: look again shortly
			time.Sleep(20 * time.Millisecond)
			if _, err := os.Stat(l.path); err == nil {
				if _, ok := readOwner(l.path); !ok {
					_ = os.Remove(l.path) // still unreadable after the wait: garbage
				}
			}
			continue
		}
		if alive(owner) {
			return nil, &HeldError{File: sessionFile, By: owner}
		}
		// Stale: remove only if it is still the same stale lock.
		if again, ok := readOwner(l.path); ok && again == owner {
			_ = os.Remove(l.path)
		}
	}
	return nil, fmt.Errorf("could not take the session lock %s", l.path)
}

// Session is the locked session file.
func (l *Lock) Session() string { return l.session }

// Release removes the lock if it is still ours. It is safe to call twice.
func (l *Lock) Release() {
	if l == nil {
		return
	}
	if o, ok := readOwner(l.path); ok && o.PID == l.me.PID && o.StartTicks == l.me.StartTicks && o.Host == l.me.Host {
		_ = os.Remove(l.path)
	}
}

// Holder keeps the lock of whichever session a creampi window currently has
// open, and moves it when the session changes.
type Holder struct {
	Version string
	cur     *Lock
}

// Adopt makes an already-acquired lock the current one.
func (h *Holder) Adopt(l *Lock) { h.cur = l }

// Switch locks the new session first, then releases the old one, so a window
// never sits unlocked between two sessions. Switching to the same file is a
// no-op. On error the old lock is kept.
func (h *Holder) Switch(file string) error {
	if file == "" || (h.cur != nil && h.cur.session == file) {
		return nil
	}
	l, err := Acquire(file, h.Version)
	if err != nil {
		return err
	}
	h.cur.Release()
	h.cur = l
	return nil
}

// Current is the locked session file ("" when none).
func (h *Holder) Current() string {
	if h.cur == nil {
		return ""
	}
	return h.cur.session
}

// Release drops the current lock.
func (h *Holder) Release() { h.cur.Release(); h.cur = nil }

// Read returns the owner recorded in a session's lock file, if any.
func Read(sessionFile string) (Info, bool) { return readOwner(Path(sessionFile)) }

// Live returns the owner of a session's lock only if that process still runs.
func Live(sessionFile string) (Info, bool) {
	i, ok := Read(sessionFile)
	if !ok || !alive(i) {
		return Info{}, false
	}
	return i, true
}

func readOwner(path string) (Info, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Info{}, false
	}
	var i Info
	if json.Unmarshal(b, &i) != nil || i.PID <= 0 {
		return Info{}, false
	}
	return i, true
}

// alive reports whether the recorded owner still runs. A lock from another
// host is treated as live: we cannot tell, and a shared disk is the only way
// that happens.
func alive(o Info) bool {
	h, _ := hostname()
	if o.Host != h {
		return true
	}
	if err := syscall.Kill(o.PID, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	if o.StartTicks != 0 {
		if now := StartTicks(o.PID); now != 0 && now != o.StartTicks {
			return false // pid reused by a different process
		}
	}
	return true
}
