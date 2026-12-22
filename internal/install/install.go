// Package install puts creampi where the shell can find it: the binary in
// ~/.local/bin.
// Nothing here touches Pi's own settings or sessions.
package install

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Result says what was done.
type Result struct {
	Binary        string
	BinaryChanged bool
	OnPath        bool
}

// Options locate the source and the destinations.
type Options struct {
	Exe     string // the running binary to copy
	BinDir  string // usually ~/.local/bin
	PathEnv string // $PATH, to say whether BinDir is on it
}

// Defaults fills the usual locations under home.
func Defaults(home, exe, pathEnv string) Options {
	return Options{
		Exe: exe, BinDir: filepath.Join(home, ".local", "bin"),
		PathEnv: pathEnv,
	}
}

// Run installs. It is safe to run again: unchanged files are left alone, and
// each file is replaced atomically so a running creampi is not corrupted.
func Run(o Options) (Result, error) {
	var r Result
	r.Binary = filepath.Join(o.BinDir, "creampi")
	if o.Exe == "" {
		return r, fmt.Errorf("cannot tell which binary is running")
	}
	src, err := os.ReadFile(o.Exe)
	if err != nil {
		return r, err
	}
	if r.BinaryChanged, err = writeIfChanged(r.Binary, src, 0o755); err != nil {
		return r, fmt.Errorf("install binary: %w", err)
	}
	for _, d := range filepath.SplitList(o.PathEnv) {
		if filepath.Clean(d) == filepath.Clean(o.BinDir) {
			r.OnPath = true
		}
	}
	return r, nil
}

func writeIfChanged(path string, data []byte, mode os.FileMode) (bool, error) {
	if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, data) {
		_ = os.Chmod(path, mode)
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".creampi-*.tmp")
	if err != nil {
		return false, err
	}
	name := tmp.Name()
	if _, err := io.Copy(tmp, bytes.NewReader(data)); err != nil {
		tmp.Close()
		os.Remove(name)
		return false, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return false, err
	}
	if err := os.Chmod(name, mode); err != nil {
		os.Remove(name)
		return false, err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return false, err
	}
	return true, nil
}

// Report is the text shown after installing.
func (r Result) Report() string {
	var b strings.Builder
	say := func(changed bool, what, path string) {
		verb := "up to date"
		if changed {
			verb = "installed"
		}
		fmt.Fprintf(&b, "%-10s %s  %s\n", what, verb, path)
	}
	say(r.BinaryChanged, "creampi", r.Binary)
	if !r.OnPath {
		fmt.Fprintf(&b, "note: %s is not on your PATH\n", filepath.Dir(r.Binary))
	}
	b.WriteString("next: creampi doctor   (checks your setup and the terminal)\n")
	b.WriteString("      creampi extensions   (what creampi comes with, and how to switch it)\n")
	return b.String()
}
