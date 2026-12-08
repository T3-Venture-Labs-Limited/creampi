package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

// ---- defaultTools ----

// isDelta reports whether a tool list is made only of +name and -name entries
// (and is not empty): such a list modifies the inherited selection.
func isDelta(list []string) bool {
	if len(list) == 0 {
		return false
	}
	for _, e := range list {
		if !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			return false
		}
	}
	return true
}

// ApplyTools applies one list to an inherited selection. Plain names form the
// selection (replacing the inherited one); +name and -name then apply in
// order. A list of only deltas starts from the inherited selection. An empty
// list is an explicit empty selection.
func ApplyTools(inherited, list []string) []string {
	var cur []string
	if list != nil && len(list) == 0 {
		return []string{}
	}
	plain := false
	for _, e := range list {
		if !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			plain = true
		}
	}
	if plain {
		for _, e := range list {
			if !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
				cur = append(cur, e)
			}
		}
	} else {
		cur = append(cur, inherited...)
	}
	for _, e := range list {
		switch {
		case strings.HasPrefix(e, "+"):
			cur = addUnique(cur, e[1:])
		case strings.HasPrefix(e, "-"):
			cur = remove(cur, e[1:])
		}
	}
	return cur
}

func addUnique(in []string, s string) []string {
	for _, x := range in {
		if x == s {
			return in
		}
	}
	return append(in, s)
}

func remove(in []string, s string) []string {
	out := in[:0:0]
	for _, x := range in {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func stringList(r gjson.Result) []string {
	if !r.IsArray() {
		return nil
	}
	out := []string{}
	r.ForEach(func(_, v gjson.Result) bool {
		out = append(out, v.String())
		return true
	})
	return out
}

// Tools resolves defaultTools: the built-in default, then the user list, then
// the project list. It also says which layers contributed and whether a
// project list replaced rather than changed the user's selection.
type ToolSelection struct {
	Tools    []string
	Source   Source // the highest layer that set the key
	Replaced bool   // a project list with plain names replaced the user's selection
}

func (s *Set) Tools() ToolSelection {
	cur := append([]string(nil), DefaultTools...)
	out := ToolSelection{Source: Source{Layer: Default}}
	if r, ok := s.layerValue(User, "defaultTools"); ok && r.IsArray() {
		cur = ApplyTools(cur, stringList(r))
		out.Source = s.source(User)
	}
	if r, ok := s.layerValue(Project, "defaultTools"); ok && r.IsArray() {
		list := stringList(r)
		out.Replaced = !isDelta(list) && len(list) > 0
		cur = ApplyTools(cur, list)
		out.Source = s.source(Project)
	}
	out.Tools = cur
	return out
}

// ToolsRemovedSince lists tools in before that are not in after: removing a
// tool from defaultTools needs a Pi restart (settings.md), adding does not.
func ToolsRemovedSince(before, after []string) []string {
	have := map[string]bool{}
	for _, t := range after {
		have[t] = true
	}
	var gone []string
	for _, t := range before {
		if !have[t] {
			gone = append(gone, t)
		}
	}
	return gone
}

// ---- resource arrays ----

// Entry is one element of a combined resource array.
type Entry struct {
	Value  string
	Source Source
}

// Resources combines a resource array (extensions, skills, prompts, themes)
// across layers: user entries first, then project entries.
func (s *Set) Resources(key string) []Entry {
	var out []Entry
	for _, l := range []Layer{User, Project} {
		if r, ok := s.layerValue(l, key); ok && r.IsArray() {
			for _, v := range stringList(r) {
				out = append(out, Entry{Value: v, Source: s.source(l)})
			}
		}
	}
	return out
}

// ---- packages ----

// Package is one entry of a packages array.
type Package struct {
	Source   string // as written
	Identity string // npm name without version, git url, or resolved local path
	Layer    Layer
	Index    int  // position in that layer's array
	Autoload bool // false: a project entry acts as a delta over the user's
	Object   bool // written as an object (not a bare string)
	Filters  map[string][]string
	Raw      gjson.Result
}

// Filter returns one of the entry's filters (extensions, skills, prompts,
// themes). nil means "not set": everything the package declares.
func (p Package) Filter(kind string) ([]string, bool) {
	f, ok := p.Filters[kind]
	return f, ok
}

var npmVersion = regexp.MustCompile(`^(npm:(?:@[^/@]+/)?[^/@]+)(?:@.+)?$`)

// Identity names a package source without its version: npm by name, a local
// path resolved against base (the agent directory or the project's .pi), and
// anything else (git) as written.
func Identity(source, base string) string {
	switch {
	case strings.HasPrefix(source, "npm:"):
		if m := npmVersion.FindStringSubmatch(source); m != nil {
			return m[1]
		}
		return source
	case strings.HasPrefix(source, "git:"), strings.HasPrefix(source, "git+"), strings.HasPrefix(source, "http://"), strings.HasPrefix(source, "https://"), strings.HasPrefix(source, "ssh://"):
		return source
	}
	p := source
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

func (s *Set) base(l Layer) string {
	if l == Project {
		return filepath.Join(s.ProjectDir, ".pi")
	}
	return s.AgentDir
}

// Packages lists one layer's packages.
func (s *Set) Packages(l Layer) []Package {
	r, ok := s.layerValue(l, "packages")
	if !ok || !r.IsArray() {
		return nil
	}
	var out []Package
	i := 0
	r.ForEach(func(_, v gjson.Result) bool {
		p := Package{Layer: l, Index: i, Autoload: true, Raw: v}
		i++
		if v.Type == gjson.String {
			p.Source = v.String()
		} else if v.IsObject() {
			p.Object = true
			p.Source = v.Get("source").String()
			if a := v.Get("autoload"); a.Exists() && !a.Bool() {
				p.Autoload = false
			}
			p.Filters = map[string][]string{}
			for _, kind := range []string{"extensions", "skills", "prompts", "themes"} {
				if f := v.Get(kind); f.Exists() && f.IsArray() {
					p.Filters[kind] = stringList(f)
				}
			}
		}
		if p.Source == "" {
			return true
		}
		p.Identity = Identity(p.Source, s.base(l))
		out = append(out, p)
		return true
	})
	return out
}

// EffectivePackage is a package as Pi resolves it from both layers.
type EffectivePackage struct {
	Identity string
	User     *Package
	Project  *Package
	// ReplacesUser is true when a project entry without autoload:false replaces
	// the user's entry for this project.
	ReplacesUser bool
	// Delta is true when a project entry with autoload:false filters the user's.
	Delta bool
}

// EffectivePackages merges the layers by identity, user entries first.
func (s *Set) EffectivePackages() []EffectivePackage {
	var out []EffectivePackage
	idx := map[string]int{}
	for _, p := range s.Packages(User) {
		p := p
		idx[p.Identity] = len(out)
		out = append(out, EffectivePackage{Identity: p.Identity, User: &p})
	}
	for _, p := range s.Packages(Project) {
		p := p
		i, ok := idx[p.Identity]
		if !ok {
			idx[p.Identity] = len(out)
			out = append(out, EffectivePackage{Identity: p.Identity, Project: &p})
			continue
		}
		out[i].Project = &p
		if p.Autoload {
			out[i].ReplacesUser = true
		} else {
			out[i].Delta = true
		}
	}
	return out
}

// Filter resolves one filter kind for the project as Pi would: a replacing
// project entry's filter alone; a delta applied over the user's; otherwise the
// user's. The bool is false when no layer sets it (everything allowed).
func (e EffectivePackage) Filter(kind string) ([]string, bool) {
	switch {
	case e.Project != nil && e.ReplacesUser:
		return e.Project.Filter(kind)
	case e.Project != nil && e.Delta:
		base, hasBase := []string(nil), false
		if e.User != nil {
			base, hasBase = e.User.Filter(kind)
		}
		d, hasD := e.Project.Filter(kind)
		if !hasD {
			return base, hasBase
		}
		return ApplyFilter(base, hasBase, d), true
	case e.Project != nil:
		return e.Project.Filter(kind)
	case e.User != nil:
		return e.User.Filter(kind)
	}
	return nil, false
}

// ApplyFilter applies a delta filter to a base. A delta made only of !glob,
// +path and -path entries adjusts the base; a delta with plain entries or an
// empty list replaces it.
func ApplyFilter(base []string, hasBase bool, delta []string) []string {
	onlyAdjust := len(delta) > 0
	for _, e := range delta {
		if !strings.HasPrefix(e, "!") && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			onlyAdjust = false
		}
	}
	if !onlyAdjust || !hasBase {
		return append([]string{}, delta...)
	}
	return append(append([]string{}, base...), delta...)
}

// ToolWant is what a scope should say about one tool.
type ToolWant int

const (
	ToolOn      ToolWant = iota // enabled at this scope
	ToolOff                     // disabled at this scope
	ToolInherit                 // no opinion at this scope: whatever the layers below say
)

// PlanTool edits defaultTools at one scope so that name is on, off or inherited
// there. It changes only that tool: a plain-name list is edited in place, any
// other list gets or loses a +name / -name entry, and the key is removed when
// nothing is left to say. The plan is checked by reading the result back with
// Tools(): the tool must have the wanted state and no other tool may change.
func PlanTool(set *Set, layer Layer, name string, want ToolWant) ([]Edit, error) {
	if layer != User && layer != Project {
		return nil, fmt.Errorf("defaultTools is saved at user or project scope")
	}
	if layer == Project && !set.ProjectTrusted() {
		return nil, fmt.Errorf("the project is not trusted: project scope is not available")
	}
	if strings.TrimSpace(name) == "" || strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") {
		return nil, fmt.Errorf("not a tool name: %q", name)
	}
	var list []string
	var have bool
	if r, ok := set.layerValue(layer, "defaultTools"); ok && r.IsArray() {
		list, have = stringList(r), true
	}
	plain := false
	for _, e := range list {
		if !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			plain = true
		}
	}
	// the list without any mention of the tool
	rest := []string{}
	for _, e := range list {
		if e == name || e == "+"+name || e == "-"+name {
			continue
		}
		rest = append(rest, e)
	}
	has := func(l []string, n string) bool {
		for _, x := range l {
			if x == n {
				return true
			}
		}
		return false
	}
	// asEdit is the edit that leaves a layer with this list; an empty list is
	// removed unless it must stay as the explicit "no tools" selection
	asEdit := func(l []string) Edit {
		if len(l) == 0 && !(plain || (have && len(list) == 0)) {
			return Edit{Layer: layer, Key: "defaultTools", Delete: true}
		}
		return Edit{Layer: layer, Key: "defaultTools", Value: l}
	}
	edit := asEdit(rest)
	selfList := plain || (have && len(list) == 0)
	if want != ToolInherit {
		// does the tool already have the wanted state with no entry of its own?
		if sim, err := set.Simulate([]Edit{edit}); err == nil && has(sim.Tools().Tools, name) == (want == ToolOn) && !selfList {
			// yes: no +name / -name entry is needed
		} else if selfList {
			next := append([]string{}, rest...)
			if want == ToolOn {
				next = append(next, name)
			}
			edit = asEdit(next)
		} else if want == ToolOn {
			edit = asEdit(append(append([]string(nil), rest...), "+"+name))
		} else {
			edit = asEdit(append(append([]string(nil), rest...), "-"+name))
		}
	}
	// nothing changes: the same list, or no list and nothing to write
	if (edit.Delete && !have) || (!edit.Delete && have && sameList(list, edit.Value.([]string))) {
		return nil, nil
	}

	before := set.Tools().Tools
	sim, err := set.Simulate([]Edit{edit})
	if err != nil {
		return nil, err
	}
	after := sim.Tools().Tools
	if want != ToolInherit && has(after, name) != (want == ToolOn) {
		return nil, fmt.Errorf("could not make %s %s at %s scope: a layer above overrides it", name, map[ToolWant]string{ToolOn: "on", ToolOff: "off"}[want], layer)
	}
	for _, t := range append(append([]string(nil), before...), after...) {
		if t != name && has(before, t) != has(after, t) {
			return nil, fmt.Errorf("changing %s would also change %s: not written", name, t)
		}
	}
	return []Edit{edit}, nil
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
