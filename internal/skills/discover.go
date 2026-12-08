package skills

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Origin says where a skill file was found.
type Origin struct {
	Kind    string // user, project, agents-user, agents-ancestor, package, settings-user, settings-project, pi (reported loaded by Pi, not found by creampi)
	Package string // package identity, for Kind package
	Base    string // folder that relative filter entries are measured from
}

// Label is a short origin for the list.
func (o Origin) Label() string {
	switch o.Kind {
	case "user":
		return "user skills"
	case "project":
		return "project skills"
	case "agents-user":
		return "~/.agents/skills"
	case "agents-ancestor":
		return ".agents/skills"
	case "package":
		return "package " + strings.TrimPrefix(o.Package, "npm:")
	case "settings-user":
		return "settings (user)"
	case "settings-project":
		return "settings (project)"
	case "pi":
		return "loaded by Pi"
	}
	return o.Kind
}

// Skill is one SKILL.md and what is known about it.
type Skill struct {
	Name        string
	Description string
	File        string // absolute path of SKILL.md
	Origin      Origin
	// ModelInvocable is false when the skill sets disable-model-invocation.
	ModelInvocable bool
	Tokens         int
	// Computed from the filters: whether Pi should load it, and which setting
	// decided that.
	Enabled bool
	Source  string // "default", "package filter (user)", "settings (project)", ...
	// Loaded comes from Pi. KnownLoaded is false when Pi's list is unavailable.
	Loaded      bool
	KnownLoaded bool
	// Disagree is true when the computed state differs from Pi's: Pi's wins and
	// Source becomes "?".
	Disagree  bool
	Collision string // the earlier skill with the same name that wins
}

// Options say where to look.
type Options struct {
	Home string // the user's home (for ~/.agents/skills)
	Cwd  string // the working folder
	Set  *settings.Set
}

// Inventory is every skill found.
type Inventory struct {
	Skills []Skill
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// walk finds SKILL.md files under root (a folder, or one skill file). It
// follows symbolic links to folders, as skill folders are often linked in.
func walk(root string) []string { return walkDepth(root, 0) }

// walkPi is what Pi loads from an agent folder's skills/ (and a project's .pi/skills): every SKILL.md at
// any depth, and the loose Markdown files directly in the folder. Measured with Pi 1.3.0;
// Pi's docs only say it "accepts some standalone Markdown skills".
func walkPi(root string) []string {
	out := walk(root)
	if ents, err := os.ReadDir(root); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".md") {
				out = append(out, filepath.Join(root, e.Name()))
			}
		}
	}
	sort.Strings(out)
	return out
}

// walkAgents is what Pi loads from ~/.agents/skills and a project's .agents/skills: a folder with a
// SKILL.md is one skill and nothing inside it counts; a folder without one has every Markdown file in
// it, and in the folders below it, loaded (a file needs front matter with a description to count, which
// Discover checks). Files directly in the root are not loaded. A renamed SKILL.md.disabled does not
// make a folder a skill, so its other Markdown files load: that is how a "disabled" skill's
// reference files appear as skills.
func walkAgents(root string) []string {
	var out []string
	var visit func(dir string, top bool, depth int)
	visit = func(dir string, top bool, depth int) {
		if depth > 8 {
			return
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range ents {
			if e.Name() == "SKILL.md" && !e.IsDir() {
				out = append(out, filepath.Join(dir, "SKILL.md"))
				return // a skill: its own files are not skills
			}
		}
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			isDir := e.IsDir()
			if e.Type()&fs.ModeSymlink != 0 {
				if t, err := os.Stat(p); err == nil {
					isDir = t.IsDir()
				}
			}
			switch {
			case isDir:
				if e.Name() == "node_modules" || e.Name() == ".git" {
					continue
				}
				visit(p, false, depth+1)
			case !top && strings.EqualFold(filepath.Ext(e.Name()), ".md"):
				out = append(out, p)
			}
		}
	}
	visit(root, true, 0)
	sort.Strings(out)
	return out
}

func walkDepth(root string, depth int) []string {
	st, err := os.Stat(root)
	if err != nil || depth > 8 {
		return nil
	}
	if !st.IsDir() {
		if strings.EqualFold(filepath.Ext(root), ".md") {
			return []string{root}
		}
		return nil
	}
	var out []string
	// WalkDir does not enter a root that is itself a symbolic link: walk the
	// real folder and report the paths as they were reached.
	real := root
	if r, err := filepath.EvalSymlinks(root); err == nil {
		real = r
	}
	_ = filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 && p != real {
			if t, err := os.Stat(p); err == nil && t.IsDir() {
				out = append(out, walkDepth(p, depth+1)...)
			} else if err == nil && d.Name() == "SKILL.md" {
				out = append(out, p)
			}
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "SKILL.md" {
			out = append(out, p)
		}
		return nil
	})
	if real != root {
		for i, f := range out {
			if strings.HasPrefix(f, real) {
				out[i] = root + strings.TrimPrefix(f, real)
			}
		}
	}
	sort.Strings(out)
	return out
}

// repoRoot is the git top level above dir, or "" when there is none.
func repoRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// packageDir finds an installed package's folder: a local path as resolved, an
// npm package under <agentDir>/npm/node_modules, a git package under
// <agentDir>/git.
func PackageDir(agentDir string, p settings.Package) string { return packageDir(agentDir, p) }

func packageDir(agentDir string, p settings.Package) string {
	switch {
	case strings.HasPrefix(p.Identity, "npm:"):
		return filepath.Join(agentDir, "npm", "node_modules", strings.TrimPrefix(p.Identity, "npm:"))
	case strings.HasPrefix(p.Identity, "/"):
		return p.Identity
	}
	id := p.Identity
	for _, pre := range []string{"git:", "git+", "https://", "http://", "ssh://"} {
		id = strings.TrimPrefix(id, pre)
	}
	if i := strings.LastIndex(id, "@"); i > 0 {
		id = id[:i]
	}
	return filepath.Join(agentDir, "git", strings.TrimSuffix(strings.TrimPrefix(id, "git@"), ".git"))
}

// packageSkillRoots are the folders a package declares as skills: pi.skills in
// its package.json, else ./skills.
func packageSkillRoots(dir string) []string {
	var roots []string
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pj struct {
			Pi struct {
				Skills []string `json:"skills"`
			} `json:"pi"`
		}
		if json.Unmarshal(b, &pj) == nil {
			for _, s := range pj.Pi.Skills {
				roots = append(roots, filepath.Join(dir, s))
			}
		}
	}
	if len(roots) == 0 {
		roots = []string{filepath.Join(dir, "skills")}
	}
	return roots
}

// Discover walks Pi's skill locations and computes each skill's state from the
// settings. Use MarkLoaded to add what Pi reports.
func Discover(o Options) Inventory {
	var inv Inventory
	seen := map[string]bool{}
	add := func(file string, origin Origin) {
		c := canon(file)
		if seen[c] {
			return
		}
		seen[c] = true
		b, err := os.ReadFile(file)
		if err != nil {
			return
		}
		meta, ok := ParseFrontMatter(string(b))
		if !ok || strings.TrimSpace(meta.Description) == "" {
			return // Pi does not load a skill without front matter or a description
		}
		name := meta.Name
		if name == "" {
			name = filepath.Base(filepath.Dir(file))
		}
		inv.Skills = append(inv.Skills, Skill{
			Name: name, Description: meta.Description, File: file, Origin: origin,
			ModelInvocable: !meta.DisableModelInvocation, Tokens: Tokens(name, meta.Description, file),
		})
	}
	set := o.Set
	agent := set.AgentDir
	scan := func(root string, origin Origin) {
		w := walkPi
		if origin.Kind == "agents-user" || origin.Kind == "agents-ancestor" {
			w = walkAgents
		}
		for _, f := range w(root) {
			add(f, origin)
		}
	}
	scan(filepath.Join(agent, "skills"), Origin{Kind: "user", Base: agent})
	if set.ProjectTrusted() {
		scan(filepath.Join(o.Cwd, ".pi", "skills"), Origin{Kind: "project", Base: filepath.Join(o.Cwd, ".pi")})
	}
	if o.Home != "" {
		scan(filepath.Join(o.Home, ".agents", "skills"), Origin{Kind: "agents-user", Base: filepath.Join(o.Home, ".agents")})
	}
	top := repoRoot(o.Cwd)
	for d := o.Cwd; d != "" && d != "/"; d = filepath.Dir(d) {
		scan(filepath.Join(d, ".agents", "skills"), Origin{Kind: "agents-ancestor", Base: filepath.Join(d, ".agents")})
		if d == top || filepath.Dir(d) == d {
			break
		}
	}
	for _, ep := range set.EffectivePackages() {
		src := ep.User
		if src == nil || (ep.ReplacesUser && ep.Project != nil) {
			src = ep.Project
		}
		if src == nil {
			continue
		}
		dir := packageDir(agent, *src)
		for _, root := range packageSkillRoots(dir) {
			for _, f := range walk(root) {
				add(f, Origin{Kind: "package", Package: ep.Identity, Base: dir})
			}
		}
	}
	for _, e := range set.Resources("skills") {
		if strings.HasPrefix(e.Value, "!") || strings.HasPrefix(e.Value, "+") || strings.HasPrefix(e.Value, "-") {
			continue
		}
		kind, base := "settings-user", agent
		if e.Source.Layer == settings.Project {
			kind, base = "settings-project", filepath.Join(o.Cwd, ".pi")
		}
		p := e.Value
		if strings.HasPrefix(p, "~") && o.Home != "" {
			p = filepath.Join(o.Home, strings.TrimPrefix(p, "~"))
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		for _, f := range walk(p) {
			add(f, Origin{Kind: kind, Base: base})
		}
	}
	for i := range inv.Skills {
		computeState(&inv.Skills[i], o)
	}
	markCollisions(&inv)
	return inv
}

// computeState applies the package filter (user, then project delta) and then
// the top-level skills entries (user, then project), remembering which layer
// last changed the outcome.
func computeState(s *Skill, o Options) {
	set := o.Set
	s.Enabled, s.Source = true, "default"
	if s.Origin.Kind == "package" {
		for _, ep := range set.EffectivePackages() {
			if ep.Identity == s.Origin.Package {
				s.Enabled, s.Source = PackageItemState(ep, "skills", s.File, s.Origin.Base)
			}
		}
	}
	for _, layer := range []settings.Layer{settings.User, settings.Project} {
		var entries []string
		for _, e := range set.Resources("skills") {
			if e.Source.Layer == layer {
				entries = append(entries, e.Value)
			}
		}
		base := set.AgentDir
		if layer == settings.Project {
			base = filepath.Join(o.Cwd, ".pi")
		}
		// An entry is read against the settings folder, and also against the folder the skill
		// was found under (~/.agents for ~/.agents/skills): `-skills/x/SKILL.md` only means
		// something relative to the latter.
		v := ApplySettingsFilter(entries, s.Enabled, s.File, base)
		if s.Origin.Base != "" && s.Origin.Base != base {
			if w := ApplySettingsFilter(entries, s.Enabled, s.File, s.Origin.Base); w.Matched && !w.Enabled {
				v = w
			}
		}
		if v.Matched {
			s.Enabled, s.Source = v.Enabled, "settings ("+string(layer)+")"
		}
	}
}

func markCollisions(inv *Inventory) {
	first := map[string]int{}
	for i := range inv.Skills {
		s := &inv.Skills[i]
		if !s.Enabled {
			continue
		}
		if j, ok := first[s.Name]; ok {
			s.Collision = inv.Skills[j].File
		} else {
			first[s.Name] = i
		}
	}
}

// MarkLoaded records which skills Pi reports as loaded (the `skill` entries of
// get_commands). Where the computed state disagrees, Pi's state wins and the
// source is shown as "?". With no command list nothing is marked loaded.
func (inv *Inventory) MarkLoaded(cmds []pi.Command, known bool) {
	loaded := map[string]bool{}
	if known {
		for _, c := range cmds {
			if c.Source == "skill" && c.SourceInfo.Path != "" {
				loaded[canon(c.SourceInfo.Path)] = true
			}
		}
	}
	have := map[string]bool{}
	for i := range inv.Skills {
		s := &inv.Skills[i]
		have[canon(s.File)] = true
		s.KnownLoaded = known
		if !known {
			continue
		}
		s.Loaded = loaded[canon(s.File)]
		if s.Loaded != (s.Enabled && s.Collision == "") {
			s.Disagree = true
			s.Source = "?"
		}
	}
	// A skill Pi has loaded that creampi's own scan did not find (Pi's rules for standalone Markdown
	// skills are its own, and a package or setting can name a place creampi does not know) is still a
	// skill the agent has: it is listed, so what the window shows is never less than what the agent has.
	if !known {
		return
	}
	for _, c := range cmds {
		if c.Source != "skill" || c.SourceInfo.Path == "" || have[canon(c.SourceInfo.Path)] {
			continue
		}
		have[canon(c.SourceInfo.Path)] = true
		name := strings.TrimPrefix(c.Name, "skill:")
		inv.Skills = append(inv.Skills, Skill{
			Name: name, Description: c.Description, File: c.SourceInfo.Path,
			Origin:         Origin{Kind: "pi", Base: filepath.Dir(c.SourceInfo.Path)},
			ModelInvocable: true, Tokens: Tokens(name, c.Description, c.SourceInfo.Path),
			Enabled: true, Source: "loaded by Pi", Loaded: true, KnownLoaded: true,
		})
	}
}

// Effective is the state to show: Pi's when known, else the computed one.
func (s Skill) Effective() bool {
	if s.KnownLoaded {
		return s.Loaded
	}
	return s.Enabled && s.Collision == ""
}

// onlyAdjustments reports whether a filter is made only of !glob, +path and
// -path entries (and is not empty): such a list adjusts a set instead of
// replacing it.
func onlyAdjustments(f []string) bool {
	if len(f) == 0 {
		return false
	}
	for _, e := range f {
		if !strings.HasPrefix(e, "!") && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			return false
		}
	}
	return true
}

// PackageItemState is whether a package's extension or skill (kind "extensions"
// or "skills") is on, and which layer decided: the user's filter first, then
// the project's as a delta or as a replacement.
func PackageItemState(ep settings.EffectivePackage, kind, file, base string) (bool, string) {
	enabled, source := true, "default"
	if ep.User != nil && !(ep.ReplacesUser && ep.Project != nil) {
		f, ok := ep.User.Filter(kind)
		if v := ApplyPackageFilter(f, ok, file, base); v.Matched {
			enabled, source = v.Enabled, "package filter (user)"
		}
	}
	if ep.Project != nil {
		f, ok := ep.Project.Filter(kind)
		if !ok {
			return enabled, source
		}
		var v Verdict
		if ep.Delta {
			v = ApplyDeltaFilter(f, enabled, file, base) // changes what the user's entry left
		} else {
			v = ApplyPackageFilter(f, ok, file, base) // a replacing entry stands alone
		}
		if v.Matched {
			enabled, source = v.Enabled, "package filter (project)"
		}
	}
	return enabled, source
}

// PackageSkillFiles are the SKILL.md files a package declares.
func PackageSkillFiles(dir string) []string {
	var out []string
	for _, root := range packageSkillRoots(dir) {
		out = append(out, walk(root)...)
	}
	return out
}
