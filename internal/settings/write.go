package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/pretty"
	"github.com/tidwall/sjson"
)

// Edit is one change to one key in one layer's file.
type Edit struct {
	Layer  Layer
	File   string // "" is settings.json; "mcp.json" edits the MCP server file of that layer
	Key    string
	Value  any  // a JSON-encodable value
	Delete bool // remove the key (reset): never writes the default
}

// Change is what a save would do to one key, already redacted for display.
type Change struct {
	Layer Layer
	File  string
	Key   string
	Old   string // "(unset)" when absent
	New   string // "(removed)" for a delete
}

// Line renders the change as the preview shows it.
func (c Change) Line() string {
	return fmt.Sprintf("%s  %s\n  - %s\n  + %s", c.Layer, c.Key, c.Old, c.New)
}

// ParseError says a file does not parse and where.
type ParseError struct {
	File string
	Line int
	Err  error
}

func (e *ParseError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s: line %d: %v", e.File, e.Line, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.File, e.Err)
}

// ChangedOnDiskError means a file changed after it was read. Changes holds the
// preview computed from the current disk content; ask the user again, then save
// with Accept.
type ChangedOnDiskError struct {
	File    string
	Changes []Change
}

func (e *ChangedOnDiskError) Error() string { return e.File + " changed on disk since it was read" }

// SaveOptions tunes Save.
type SaveOptions struct {
	// Accept confirms edits whose preview was recomputed after a disk change.
	Accept bool
}

func lineOf(raw []byte, err error) int {
	var se *json.SyntaxError
	if errors.As(err, &se) {
		off := int(se.Offset)
		if off > len(raw) {
			off = len(raw)
		}
		return 1 + bytes.Count(raw[:off], []byte("\n"))
	}
	return 0
}

// layerFile returns the path of a writable layer, or why it is not.
func (s *Set) layerFile(l Layer, key, name string) (string, error) {
	if name == "" {
		name = "settings.json"
	}
	if name != "settings.json" && name != "mcp.json" {
		return "", fmt.Errorf("%s is not a file creampi edits", name)
	}
	switch l {
	case User:
		return filepath.Join(s.AgentDir, name), nil
	case Project:
		spec := SpecFor(key)
		if name == "settings.json" && (spec.AgentOnly || spec.GlobalOnly) {
			return "", fmt.Errorf("%s is read from the agent directory only: project scope is not available", key)
		}
		if s.ProjectDir == "" {
			return "", errors.New("no project folder")
		}
		if !s.ProjectTrusted() {
			return "", errors.New("the project is not trusted: project scope is not available")
		}
		return filepath.Join(s.ProjectDir, ".pi", name), nil
	}
	return "", fmt.Errorf("%s settings are not saved to a file", l)
}

// readDisk reads and validates a file as it is now.
func readDisk(path string) ([]byte, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return b, true, nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return b, true, &ParseError{File: path, Line: lineOf(b, err), Err: err}
	}
	if _, ok := v.(map[string]any); !ok {
		return b, true, &ParseError{File: path, Err: errors.New("settings must be a JSON object")}
	}
	return b, true, nil
}

// apply runs the edits on raw bytes with minimal changes.
func apply(raw []byte, edits []Edit) ([]byte, error) {
	out := raw
	if len(bytes.TrimSpace(out)) == 0 {
		out = []byte("{}")
	}
	for _, e := range edits {
		var err error
		if e.Delete {
			out, err = sjson.DeleteBytes(out, e.Key)
		} else {
			var enc []byte
			if enc, err = json.Marshal(e.Value); err == nil {
				out, err = sjson.SetRawBytes(out, e.Key, enc)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Key, err)
		}
	}
	if !json.Valid(out) {
		return nil, errors.New("the edit produced invalid JSON; nothing was written")
	}
	return out, nil
}

// changes builds the redacted key-level preview of edits against raw.
func changes(file string, raw []byte, edits []Edit) []Change {
	var out []Change
	for _, e := range edits {
		old := DisplayValue(e.Key, gjson.GetBytes(raw, e.Key))
		var nw string
		if e.Delete {
			nw = "(removed)"
		} else {
			b, _ := json.Marshal(e.Value)
			nw = DisplayValue(e.Key, gjson.ParseBytes(b))
		}
		out = append(out, Change{Layer: e.Layer, File: file, Key: e.Key, Old: old, New: nw})
	}
	return out
}

type target struct {
	path  string
	edits []Edit
}

func (s *Set) group(edits []Edit) ([]target, error) {
	var out []target
	idx := map[string]int{}
	for _, e := range edits {
		p, err := s.layerFile(e.Layer, e.Key, e.File)
		if err != nil {
			return nil, err
		}
		i, ok := idx[p]
		if !ok {
			i = len(out)
			idx[p] = i
			out = append(out, target{path: p})
		}
		out[i].edits = append(out[i].edits, e)
	}
	return out, nil
}

// Preview returns the key-level changes a save of edits would make, computed
// from the files as they are on disk now. It writes nothing. A file that does
// not parse is an error.
func (s *Set) Preview(edits []Edit) ([]Change, error) {
	targets, err := s.group(edits)
	if err != nil {
		return nil, err
	}
	var out []Change
	for _, t := range targets {
		raw, _, err := readDisk(t.path)
		if err != nil {
			return nil, err
		}
		out = append(out, changes(t.path, raw, t.edits)...)
	}
	return out, nil
}

// Save writes the edits. For each file it re-reads the disk, refuses a file
// that does not parse, asks again (ChangedOnDiskError) when the file changed
// since this Set read it, changes only the named keys in place, and writes
// through a temporary file and rename, following a symlink to its target and
// keeping the file's mode. All files are checked before any is written.
func (s *Set) Save(edits []Edit, opt SaveOptions) error {
	targets, err := s.group(edits)
	if err != nil {
		return err
	}
	type plan struct {
		path string
		out  []byte
	}
	var plans []plan
	for _, t := range targets {
		raw, _, err := readDisk(t.path)
		if err != nil {
			return err
		}
		if !opt.Accept && !bytes.Equal(raw, s.knownBytes(t.path)) {
			return &ChangedOnDiskError{File: t.path, Changes: changes(t.path, raw, t.edits)}
		}
		out, err := apply(raw, t.edits)
		if err != nil {
			return err
		}
		if len(raw) == 0 { // a new file: give it the usual two-space layout
			out = pretty.PrettyOptions(out, &pretty.Options{Indent: "  ", SortKeys: false})
		}
		plans = append(plans, plan{t.path, out})
	}
	for _, p := range plans {
		if err := writeAtomic(p.path, p.out); err != nil {
			return err
		}
	}
	s.reloadFiles()
	return nil
}

// knownBytes is what this Set read for a path (nil if it did not exist).
func (s *Set) knownBytes(path string) []byte {
	switch path {
	case s.user.Path:
		return s.user.Raw
	case s.ProjectFile():
		return s.project.Raw
	case s.mcpUser.Path:
		return s.mcpUser.Raw
	case s.mcpProject.Path:
		return s.mcpProject.Raw
	}
	return nil
}

// reloadFiles re-reads the layers after a save, so Get shows what was written.
func (s *Set) reloadFiles() {
	s.user = readFile(filepath.Join(s.AgentDir, "settings.json"))
	s.mcpUser = readFile(filepath.Join(s.AgentDir, "mcp.json"))
	if s.ProjectTrusted() {
		s.project = readFile(s.ProjectFile())
		s.mcpProject = readFile(filepath.Join(s.ProjectDir, ".pi", "mcp.json"))
	}
}

// writeAtomic writes data to path: through a symlink to its target, in a
// temporary file in the same folder, synced, then renamed over the target, with
// the target's mode (0600 for a new file).
func writeAtomic(path string, data []byte) error {
	real := path
	if r, err := filepath.EvalSymlinks(path); err == nil {
		real = r
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(real); err == nil {
		mode = st.Mode().Perm()
	}
	dir := filepath.Dir(real)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".creampi-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, real); err != nil {
		cleanup()
		return err
	}
	return nil
}

// Describe renders a preview for a dialog.
func Describe(cs []Change) string {
	var b strings.Builder
	for i, c := range cs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(c.Line())
	}
	return b.String()
}

// Simulate returns a copy of the settings with edits applied in memory only,
// so a plan can be judged by reading the result back with the same code. Nothing
// is written. The copy cannot be saved.
func (s *Set) Simulate(edits []Edit) (*Set, error) {
	targets, err := s.group(edits)
	if err != nil {
		return nil, err
	}
	c := *s
	c.session = map[string]any{}
	for k, v := range s.session {
		c.session[k] = v
	}
	for _, t := range targets {
		raw := s.knownBytes(t.path)
		out, err := apply(raw, t.edits)
		if err != nil {
			return nil, err
		}
		f := file{Path: t.path, Exists: true, Raw: out}
		if !json.Valid(out) {
			return nil, errors.New("the edit produced invalid JSON")
		}
		switch t.path {
		case s.user.Path:
			c.user = f
		case s.ProjectFile():
			c.project = f
		case s.mcpUser.Path:
			c.mcpUser = f
		case s.mcpProject.Path:
			c.mcpProject = f
		}
	}
	return &c, nil
}

// WriteFileAtomic writes any file the way settings are written: through a symbolic link to
// its target, in a temporary file beside it, synced, then renamed, keeping the target's mode
// (0600 for a new file). Other packages that edit user files use it for the same safety.
func WriteFileAtomic(path string, data []byte) error { return writeAtomic(path, data) }
