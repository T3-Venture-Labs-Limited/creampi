package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxHeaderLine bounds the first line read when checking a file: a real header is a few
// hundred bytes, and a file with no newline must not be read whole.
const maxHeaderLine = 64 << 10

// ErrNotSession is returned for a file whose first line is not a Pi session header.
var ErrNotSession = errors.New("not a Pi session file (the first line is not a session header)")

// SessionHeader is the first line of a session file.
type SessionHeader struct {
	ID        string
	Timestamp string
	Cwd       string
}

// ReadSessionHeader checks that path is a Pi session file and returns its header.
func ReadSessionHeader(path string) (SessionHeader, error) {
	f, err := os.Open(path)
	if err != nil {
		return SessionHeader{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return SessionHeader{}, err
	}
	if !st.Mode().IsRegular() {
		return SessionHeader{}, errors.New("not a file")
	}
	line, err := bufio.NewReaderSize(io.LimitReader(f, maxHeaderLine), 4096).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return SessionHeader{}, err
	}
	var h struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Timestamp string `json:"timestamp"`
		Cwd       string `json:"cwd"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &h) != nil || h.Type != "session" || h.ID == "" {
		return SessionHeader{}, ErrNotSession
	}
	return SessionHeader{ID: h.ID, Timestamp: h.Timestamp, Cwd: h.Cwd}, nil
}

// ImportSession copies the session file src into dir under Pi's own naming
// (<timestamp>_<id>.jsonl), so that opening it never writes to the user's original. A file
// already inside dir is used where it is, and a file already imported is reused. It returns
// the path to open and whether a new copy was made.
func ImportSession(src, dir string) (path string, copied bool, err error) {
	h, err := ReadSessionHeader(src)
	if err != nil {
		return "", false, err
	}
	if abs, aerr := filepath.Abs(src); aerr == nil {
		if rel, rerr := filepath.Rel(dir, abs); rerr == nil && !strings.HasPrefix(rel, "..") && !strings.Contains(rel, string(filepath.Separator)) {
			return abs, false, nil
		}
	}
	stamp := safeName(h.Timestamp)
	if stamp == "" {
		stamp = "imported"
	}
	id := safeName(h.ID)
	dest := filepath.Join(dir, fmt.Sprintf("%s_%s.jsonl", stamp, id))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", false, err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return dest, false, nil // imported before: open that copy
	}
	if err != nil {
		return "", false, err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return "", false, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dest)
		return "", false, err
	}
	return dest, true, nil
}

// safeName keeps the characters that are safe in a file name; what the file says about itself
// must not choose where it is written.
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, s)
}
