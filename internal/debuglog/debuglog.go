// Package debuglog is creampi's private debug log: 0600, size-capped with one
// rotation. It can hold fragments of extension output, so it is never world
// readable and never grows without bound.
package debuglog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Log writes timestamped lines to a capped file. The zero value discards.
type Log struct {
	// Scrub, when set, is applied to every line before it is written (creampi hides secret values with it).
	Scrub func(string) string

	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open creates the log at path (parents 0700), capped at max bytes.
func Open(path string, max int64) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: path, max: max}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Log) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

// Printf appends one line. Errors are swallowed: logging must never break the UI.
func (l *Log) Printf(format string, args ...any) {
	if l == nil || l.f == nil {
		return
	}
	text := fmt.Sprintf(format, args...)
	if l.Scrub != nil {
		text = l.Scrub(text)
	}
	line := fmt.Sprintf("%s %s\n", time.Now().Format("15:04:05.000"), text)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size+int64(len(line)) > l.max {
		l.f.Close()
		_ = os.Rename(l.path, l.path+".1")
		if l.open() != nil {
			l.f = nil
			return
		}
	}
	n, _ := l.f.WriteString(line)
	l.size += int64(n)
}

// Close closes the file.
func (l *Log) Close() {
	if l != nil && l.f != nil {
		l.f.Close()
	}
}
