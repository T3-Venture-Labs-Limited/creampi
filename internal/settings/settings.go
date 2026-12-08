// Package settings reads Pi's settings the way Pi does and says where each
// value comes from (design S1). It only reads; writing is in write.go.
//
// Layers, lowest to highest: built-in default, user (<agentDir>/settings.json),
// project (<project>/.pi/settings.json, only when the project is trusted), and
// the session. A project scalar overrides the user's; nested objects merge key
// by key; resource arrays combine; a few keys are read from the agent
// directory only.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Layer says where a value comes from.
type Layer string

const (
	Default Layer = "default"
	User    Layer = "user"
	Project Layer = "project"
	Session Layer = "session"
)

// Source is a layer and the file it was read from ("" for default and session).
type Source struct {
	Layer Layer
	File  string
}

func (s Source) String() string { return string(s.Layer) }

// Value is the effective value of one key.
type Value struct {
	Found    bool
	Raw      gjson.Result
	Source   Source
	Shadowed []Source // lower layers that also set the key (overridden)
}

// String, Bool and Int read the value, falling back to the zero value.
func (v Value) String() string { return v.Raw.String() }
func (v Value) Bool() bool     { return v.Raw.Bool() }
func (v Value) Int() int       { return int(v.Raw.Int()) }

// file is one settings file as read.
type file struct {
	Path   string
	Exists bool
	Raw    []byte
	Err    error // a parse error: the file must not be written
}

func readFile(path string) file {
	f := file{Path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			f.Err = err
		}
		return f
	}
	f.Exists, f.Raw = true, b
	if len(b) > 0 {
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			f.Err = err
		} else if _, ok := v.(map[string]any); !ok {
			f.Err = fmt.Errorf("settings must be a JSON object")
		}
	}
	return f
}

// Set is the loaded settings.
type Set struct {
	AgentDir   string
	ProjectDir string
	Trust      pi.Trust
	user       file
	project    file
	mcpUser    file // mcp.json of the agent folder
	mcpProject file // .pi/mcp.json, read only for a trusted project
	session    map[string]any
}

// Load reads the user file and, when the project is trusted, the project file.
// A missing file is an empty layer. A file that does not parse is kept (so the
// screen can show the error) but contributes nothing.
func Load(agentDir, projectDir string) *Set {
	s := &Set{AgentDir: agentDir, ProjectDir: projectDir, session: map[string]any{}}
	s.user = readFile(filepath.Join(agentDir, "settings.json"))
	s.mcpUser = readFile(filepath.Join(agentDir, "mcp.json"))
	if projectDir != "" {
		s.Trust = pi.TrustFor(agentDir, projectDir)
		if s.Trust.Explicit && s.Trust.Trusted {
			s.project = readFile(filepath.Join(projectDir, ".pi", "settings.json"))
			s.mcpProject = readFile(filepath.Join(projectDir, ".pi", "mcp.json"))
		}
	}
	return s
}

// ProjectTrusted reports whether the project layer is in use.
func (s *Set) ProjectTrusted() bool { return s.Trust.Explicit && s.Trust.Trusted }

// UserFile and ProjectFile give the paths (the project path even when untrusted).
func (s *Set) UserFile() string { return s.user.Path }
func (s *Set) ProjectFile() string {
	if s.ProjectDir == "" {
		return ""
	}
	return filepath.Join(s.ProjectDir, ".pi", "settings.json")
}

// ParseError returns the parse error of a layer's file, if any.
func (s *Set) ParseError(l Layer) error {
	switch l {
	case User:
		return s.user.Err
	case Project:
		return s.project.Err
	}
	return nil
}

// SetSession records a session-only value (from the Session tab). Value nil
// removes it.
func (s *Set) SetSession(key string, v any) {
	if v == nil {
		delete(s.session, key)
		return
	}
	s.session[key] = v
}

func (s *Set) layerValue(l Layer, key string) (gjson.Result, bool) {
	var f file
	switch l {
	case User:
		f = s.user
	case Project:
		f = s.project
	default:
		return gjson.Result{}, false
	}
	if f.Err != nil || len(f.Raw) == 0 {
		return gjson.Result{}, false
	}
	r := gjson.GetBytes(f.Raw, escapePath(key))
	return r, r.Exists()
}

// Get returns the effective value of a key and its source. Dotted keys reach
// into nested objects ("compaction.enabled"); because nested objects merge, a
// project value for the leaf wins over the user's for the same leaf only.
func (s *Set) Get(key string) Value {
	var layers []Layer
	if v, ok := s.session[key]; ok {
		b, _ := json.Marshal(v)
		out := Value{Found: true, Raw: gjson.ParseBytes(b), Source: Source{Layer: Session}}
		layers = []Layer{Project, User}
		for _, l := range layers {
			if _, ok := s.layerValue(l, key); ok {
				out.Shadowed = append(out.Shadowed, s.source(l))
			}
		}
		return out
	}
	spec := SpecFor(key)
	order := []Layer{Project, User}
	if spec.AgentOnly || spec.GlobalOnly {
		order = []Layer{User} // Pi ignores the project value for these
	}
	var out Value
	for _, l := range order {
		r, ok := s.layerValue(l, key)
		if !ok {
			continue
		}
		if !out.Found {
			out = Value{Found: true, Raw: r, Source: s.source(l)}
		} else {
			out.Shadowed = append(out.Shadowed, s.source(l))
		}
	}
	if out.Found {
		return out
	}
	if d, ok := defaultFor(key); ok {
		b, _ := json.Marshal(d)
		return Value{Found: true, Raw: gjson.ParseBytes(b), Source: Source{Layer: Default}}
	}
	return Value{}
}

func (s *Set) source(l Layer) Source {
	switch l {
	case User:
		return Source{Layer: User, File: s.user.Path}
	case Project:
		return Source{Layer: Project, File: s.ProjectFile()}
	}
	return Source{Layer: l}
}

// ProjectIgnored reports that the project file sets a key Pi reads only from
// the agent directory, so the value has no effect.
func (s *Set) ProjectIgnored(key string) bool {
	spec := SpecFor(key)
	if !spec.AgentOnly && !spec.GlobalOnly {
		return false
	}
	_, ok := s.layerValue(Project, key)
	return ok
}

// Child is one entry of a merged object.
type Child struct {
	Key string
	Value
}

// Object merges an object-valued key across layers key by key and returns the
// children in a stable order (user keys first, then project-only keys).
func (s *Set) Object(key string) []Child {
	var out []Child
	idx := map[string]int{}
	for _, l := range []Layer{User, Project} {
		r, ok := s.layerValue(l, key)
		if !ok || !r.IsObject() {
			continue
		}
		r.ForEach(func(k, v gjson.Result) bool {
			c := Child{Key: k.String(), Value: Value{Found: true, Raw: v, Source: s.source(l)}}
			if i, seen := idx[c.Key]; seen {
				c.Shadowed = append(out[i].Shadowed, out[i].Source)
				out[i] = c
			} else {
				idx[c.Key] = len(out)
				out = append(out, c)
			}
			return true
		})
	}
	return out
}

// pathSpecial are the characters a key segment must escape to be taken literally
// by gjson and sjson. Escaping one that needed none is harmless.
const pathSpecial = `\.*?|#@!=<>%:,"'()[]{}`

// Path builds a settings key from its segments, escaping each one, so a segment
// that holds a dot (a model such as "openai-codex/gpt-5.6-luna", an agent such as
// "code-analysis.scout") stays one segment instead of becoming several levels.
// Plain keys like "compaction.enabled" are already paths and need no help.
func Path(segments ...string) string {
	parts := make([]string, len(segments))
	for i, s := range segments {
		var sb strings.Builder
		for _, r := range s {
			if strings.ContainsRune(pathSpecial, r) {
				sb.WriteByte('\\')
			}
			sb.WriteRune(r)
		}
		parts[i] = sb.String()
	}
	return strings.Join(parts, ".")
}

// Join extends a key that is already a path ("compaction.modelOverrides") with more
// segments, escaping only the new ones. Path would treat the whole base as one
// segment and escape its dots.
func Join(base string, segments ...string) string {
	return base + "." + Path(segments...)
}

// Segments splits a key built by Path (or written by hand) into its segments,
// honouring the backslash escapes.
func Segments(key string) []string {
	var out []string
	var cur strings.Builder
	esc := false
	for _, r := range key {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\':
			esc = true
		case r == '.':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(out, cur.String())
}

// escapePath is the key as gjson wants it: a key is already a path.
func escapePath(key string) string { return key }

// MCPFile gives the MCP server file of a layer: its path and bytes (nil when it
// does not exist) and any read or parse error. The project file is empty for an
// untrusted project.
func (s *Set) MCPFile(l Layer) (path string, raw []byte, err error) {
	f := s.mcpUser
	if l == Project {
		f = s.mcpProject
	}
	return f.Path, f.Raw, f.Err
}

// LayerValue is the value a single layer (User or Project) holds for a key, without the
// merge Get does. The project layer reads as absent for an untrusted project.
func (s *Set) LayerValue(l Layer, key string) (gjson.Result, bool) { return s.layerValue(l, key) }
