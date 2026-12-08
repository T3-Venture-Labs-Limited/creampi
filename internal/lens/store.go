// Package lens keeps pi-lens diagnostics for the sidebar. pi-lens publishes
// them on Pi's in-process event bus; the bridge forwards each payload (design
// W1, W6). A diagnostics event replaces everything known about each file it
// names, so a fixed file disappears; a "touched" event marks files pending
// until their next report.
package lens

import (
	"encoding/json"
	"sort"
)

// Diag is one diagnostic (pinned to pi-lens 4.4.4).
type Diag struct {
	Severity string `json:"severity"` // error, warning, info, hint
	Message  string `json:"message"`
	Tool     string `json:"tool"`
	RuleID   string `json:"ruleId"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Fixable  bool   `json:"fixable"`
}

// File is one file's current state.
type File struct {
	Path      string
	Diags     []Diag
	Pending   bool // touched after the last report: the shown diagnostics may be stale
	Truncated bool // pi-lens capped the list
}

// Errors and Warnings count a file's diagnostics by severity.
func (f File) Errors() int   { return f.count("error") }
func (f File) Warnings() int { return f.count("warning") }

func (f File) count(sev string) int {
	n := 0
	for _, d := range f.Diags {
		if d.Severity == sev {
			n++
		}
	}
	return n
}

// FirstLine is the line of the file's most serious diagnostic, for @path:line.
func (f File) FirstLine() int {
	best, line := 99, 0
	for _, d := range f.Diags {
		if r := rank(d.Severity); r < best && d.Line > 0 {
			best, line = r, d.Line
		}
	}
	return line
}

func rank(sev string) int {
	switch sev {
	case "error":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	}
	return 3
}

// Store is the per-session state.
type Store struct {
	files map[string]*File
	// Seen is true once any pi-lens event arrived: the extension is running.
	Seen bool
}

// New returns an empty store.
func New() *Store { return &Store{files: map[string]*File{}} }

// Reset forgets everything: a new session or another folder.
func (s *Store) Reset() { s.files, s.Seen = map[string]*File{}, false }

// Apply takes one forwarded event. name is the bus channel.
func (s *Store) Apply(name string, payload json.RawMessage) {
	switch name {
	case "pilens:diagnostics":
		var p struct {
			Files []struct {
				Path        string `json:"path"`
				Diagnostics []Diag `json:"diagnostics"`
				Truncated   bool   `json:"truncated"`
			} `json:"files"`
		}
		if json.Unmarshal(payload, &p) != nil {
			return
		}
		s.Seen = true
		for _, f := range p.Files {
			if f.Path == "" {
				continue
			}
			if len(f.Diagnostics) == 0 { // error -> clean
				delete(s.files, f.Path)
				continue
			}
			s.files[f.Path] = &File{Path: f.Path, Diags: f.Diagnostics, Truncated: f.Truncated}
		}
	case "pilens:files:touched":
		var p struct {
			Paths []string `json:"paths"`
		}
		if json.Unmarshal(payload, &p) != nil {
			return
		}
		s.Seen = true
		for _, path := range p.Paths {
			if f, ok := s.files[path]; ok {
				f.Pending = true
			}
		}
	}
}

// Files lists files with problems: errors first, then more warnings, then path.
func (s *Store) Files() []File {
	out := make([]File, 0, len(s.files))
	for _, f := range s.files {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Errors() != b.Errors() {
			return a.Errors() > b.Errors()
		}
		if a.Warnings() != b.Warnings() {
			return a.Warnings() > b.Warnings()
		}
		return a.Path < b.Path
	})
	return out
}

// Totals counts every diagnostic by severity.
func (s *Store) Totals() (errors, warnings int) {
	for _, f := range s.files {
		errors += f.Errors()
		warnings += f.Warnings()
	}
	return
}

// Any reports whether any file has a problem.
func (s *Store) Any() bool { return len(s.files) > 0 }
