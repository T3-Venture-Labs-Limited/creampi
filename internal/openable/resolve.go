package openable

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Resolver finds the file or folder a path candidate names, and refuses what must never be opened. It
// touches the file system, so callers run it off the UI loop: a folder can be on a slow network mount.
type Resolver struct {
	Cwd     string // the session's folder
	Top     string // the repository's top folder, "" when there is none
	Home    string // the user's home folder, for a path that starts with ~/
	State   string // creampi's state folder: nothing inside it opens
	Secrets string // the profile's secrets file: it does not open by any name
}

// Why a path did not open.
var (
	ErrNotFound   = errors.New("no such file or folder")
	ErrNotRegular = errors.New("not a file or a folder")
	// ErrProtected is for creampi's own state and the secrets file, which have their own command.
	ErrProtected = errors.New("that is creampi's own state or the secrets file: use /secrets to edit secrets")
)

// Resolved is a path that may be opened: absolute, with its links followed.
type Resolved struct {
	Path string
	Dir  bool
}

// Resolve looks t up as given when it is absolute or starts with ~/, else in the session's folder, then
// in the repository's top folder. Only ~/ is expanded, never ~user. Links are followed before any check
// is made, and only a regular file or a folder opens.
func (r Resolver) Resolve(t Target) (Resolved, error) {
	var tried []string
	p := t.Text
	switch {
	case filepath.IsAbs(p):
		tried = []string{p}
	case strings.HasPrefix(p, "~/"):
		if r.Home == "" {
			return Resolved{}, ErrNotFound
		}
		tried = []string{filepath.Join(r.Home, p[2:])}
	default:
		if r.Cwd != "" {
			tried = append(tried, filepath.Join(r.Cwd, p))
		}
		if r.Top != "" && r.Top != r.Cwd {
			tried = append(tried, filepath.Join(r.Top, p))
		}
	}
	for _, cand := range tried {
		real, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		real = filepath.Clean(real)
		st, err := os.Stat(real)
		if err != nil {
			continue
		}
		if r.protected(real, st) {
			return Resolved{}, ErrProtected
		}
		if !st.Mode().IsRegular() && !st.IsDir() {
			return Resolved{}, ErrNotRegular
		}
		return Resolved{Path: real, Dir: st.IsDir()}, nil
	}
	return Resolved{}, ErrNotFound
}

// protected says whether a resolved path is inside creampi's state folder or is the secrets file (the
// same file under another name, even a hard link, counts).
func (r Resolver) protected(real string, st os.FileInfo) bool {
	if r.State != "" {
		state := filepath.Clean(r.State)
		if s, err := filepath.EvalSymlinks(state); err == nil {
			state = s
		}
		if real == state || strings.HasPrefix(real, state+string(filepath.Separator)) {
			return true
		}
	}
	if r.Secrets != "" {
		if sec, err := os.Stat(r.Secrets); err == nil && os.SameFile(sec, st) {
			return true
		}
	}
	return false
}
