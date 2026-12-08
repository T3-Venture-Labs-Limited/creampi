package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Extension is one entry of the static Extensions list (display only: Pi does
// the real loading).
type Extension struct {
	Name     string // package name or file name
	Source   string // as written in settings, or the file path
	Path     string // resolved location, if known
	Kind     string // "npm", "local", "git", "file"
	Disabled bool   // package `extensions` filter is []
	Row      *Row   // non-nil when creampi replaces its UI
}

// ListExtensions reads <agentDir>/settings.json packages and the loose
// extension files in <agentDir>/extensions, and marks the ones whose UI
// creampi replaces. Missing files are not errors.
func ListExtensions(agentDir string) []Extension {
	m := NewMatcher()
	var out []Extension

	b, _ := os.ReadFile(filepath.Join(agentDir, "settings.json"))
	var s struct {
		Packages []json.RawMessage `json:"packages"`
	}
	_ = json.Unmarshal(b, &s)
	for _, raw := range s.Packages {
		var src string
		var filt *[]json.RawMessage
		if json.Unmarshal(raw, &src) != nil {
			var o struct {
				Source     string             `json:"source"`
				Extensions *[]json.RawMessage `json:"extensions"`
			}
			if json.Unmarshal(raw, &o) != nil {
				continue
			}
			src, filt = o.Source, o.Extensions
		}
		e := Extension{Source: src, Disabled: filt != nil && len(*filt) == 0}
		switch {
		case strings.HasPrefix(src, "npm:"):
			e.Kind = "npm"
			e.Name = npmName(strings.TrimPrefix(src, "npm:"))
			e.Path = filepath.Join(agentDir, "npm", "node_modules", e.Name)
		case strings.HasPrefix(src, "git:"), strings.HasPrefix(src, "https://"), strings.HasPrefix(src, "git@"):
			e.Kind, e.Name = "git", src
		default:
			e.Kind = "local"
			p := src
			if !filepath.IsAbs(p) {
				p = filepath.Join(agentDir, p)
			}
			e.Path = filepath.Clean(p)
			e.Name = filepath.Base(e.Path)
		}
		if e.Path != "" {
			if n := m.packageName(filepath.Join(e.Path, "x")); n != "" {
				e.Name = n
			}
			e.Row = m.RowFor(filepath.Join(e.Path, "x"))
		}
		out = append(out, e)
	}

	ents, _ := os.ReadDir(filepath.Join(agentDir, "extensions"))
	var files []Extension
	for _, d := range ents {
		n := d.Name()
		if d.IsDir() || !(strings.HasSuffix(n, ".ts") || strings.HasSuffix(n, ".js")) {
			continue
		}
		p := filepath.Join(agentDir, "extensions", n)
		files = append(files, Extension{Name: n, Source: p, Path: p, Kind: "file", Row: m.RowFor(p)})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return append(out, files...)
}

// npmName strips a version suffix: "pi-subagents@0.73.1" -> "pi-subagents",
// "@scope/x@1.0" -> "@scope/x".
func npmName(spec string) string {
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i]
	}
	return spec
}
