// Package packages lists the Pi packages in the settings with their version,
// extensions and skills and what each filter currently allows, and runs Pi's
// own install, update and remove commands in the background.
package packages

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

// Entry is one extension file or skill of a package.
type Entry struct {
	Name    string // file name or skill folder
	File    string
	Enabled bool
	Source  string // which layer's filter decided
}

// Pkg is one configured package.
type Pkg struct {
	Identity     string
	Source       string
	Version      string
	Name         string // the package.json name, which a folder package carries whatever its path
	Dir          string
	Installed    bool
	InUser       bool
	InProject    bool
	ReplacesUser bool // a project entry without autoload:false stands in for the user's
	Delta        bool
	Extensions   []Entry
	Skills       []Entry
}

// Items turns entries back into planner items.
func (p Pkg) Items(kind string) []skills.Item {
	list := p.Extensions
	if kind == "skills" {
		list = p.Skills
	}
	out := make([]skills.Item, 0, len(list))
	for _, e := range list {
		out = append(out, skills.Item{File: e.File, Base: p.Dir})
	}
	return out
}

// Count is how many of a kind are on and how many there are.
func (p Pkg) Count(kind string) (on, all int) {
	list := p.Extensions
	if kind == "skills" {
		list = p.Skills
	}
	for _, e := range list {
		if e.Enabled {
			on++
		}
	}
	return on, len(list)
}

// List reads the effective packages. The folder of an npm or git package is
// where Pi installs it; a package that is not installed has no entries.
func List(set *settings.Set) []Pkg {
	var out []Pkg
	for _, ep := range set.EffectivePackages() {
		first := ep.User
		if first == nil {
			first = ep.Project
		}
		dir := skills.PackageDir(set.AgentDir, *first)
		p := Pkg{
			Identity: ep.Identity, Source: first.Source, Dir: dir,
			InUser: ep.User != nil, InProject: ep.Project != nil, ReplacesUser: ep.ReplacesUser, Delta: ep.Delta,
		}
		if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			p.Installed = true
			var pj struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			}
			_ = json.Unmarshal(b, &pj)
			p.Version, p.Name = pj.Version, pj.Name
		} else if st, err := os.Stat(dir); err == nil && st.IsDir() {
			p.Installed = true // a plain folder with conventional directories
		}
		if p.Installed {
			for _, f := range ExtensionFiles(dir) {
				on, src := skills.PackageItemState(ep, "extensions", f, dir)
				p.Extensions = append(p.Extensions, Entry{Name: relName(dir, f), File: f, Enabled: on, Source: src})
			}
			for _, f := range skills.PackageSkillFiles(dir) {
				on, src := skills.PackageItemState(ep, "skills", f, dir)
				p.Skills = append(p.Skills, Entry{Name: filepath.Base(filepath.Dir(f)), File: f, Enabled: on, Source: src})
			}
		}
		out = append(out, p)
	}
	return out
}

func relName(dir, f string) string {
	r, err := filepath.Rel(dir, f)
	if err != nil {
		return filepath.Base(f)
	}
	return filepath.ToSlash(r)
}

// ExtensionFiles are the extension entry files a package declares: those under
// pi.extensions in its package.json, else the files in ./extensions. A folder
// contributes its .ts and .js files and each subfolder's index file.
func ExtensionFiles(dir string) []string {
	var roots []string
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pj struct {
			Pi struct {
				Extensions []string `json:"extensions"`
			} `json:"pi"`
		}
		if json.Unmarshal(b, &pj) == nil {
			roots = pj.Pi.Extensions
		}
	}
	if len(roots) == 0 {
		roots = []string{"extensions"}
	}
	seen := map[string]bool{}
	var out []string
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, r := range roots {
		if strings.HasPrefix(r, "!") {
			continue
		}
		p := filepath.Join(dir, r)
		if strings.ContainsAny(r, "*?") {
			m, _ := filepath.Glob(p)
			for _, f := range m {
				if isExtFile(f) {
					add(f)
				}
			}
			continue
		}
		st, err := os.Stat(p)
		switch {
		case err != nil:
		case !st.IsDir():
			add(p)
		default:
			ents, _ := os.ReadDir(p)
			for _, e := range ents {
				full := filepath.Join(p, e.Name())
				if e.IsDir() {
					for _, idx := range []string{"index.ts", "index.js"} {
						if _, err := os.Stat(filepath.Join(full, idx)); err == nil {
							add(filepath.Join(full, idx))
							break
						}
					}
				} else if isExtFile(full) {
					add(full)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func isExtFile(f string) bool {
	return strings.HasSuffix(f, ".ts") || strings.HasSuffix(f, ".js")
}
