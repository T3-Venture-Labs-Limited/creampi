package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Agent is one definition pi-subagents would find.
type Agent struct {
	Name        string
	Source      string // builtin, package, user or project
	File        string
	Description string
	Doc         Doc
	Shadowed    []string // files of same-named definitions this one hides
	// Hidden is true for a definition another one replaced; it is listed under the winner.
}

// Options say where to look. Set carries both settings layers.
type Options struct {
	// Dir is the pi-subagents that is loaded, when it is not one of the packages in the settings.
	Dir      string
	Home     string
	AgentDir string
	Cwd      string
	Set      *settings.Set
	Environ  []string // for PI_SUBAGENT_EXTRA_AGENT_DIRS; empty reads os.Environ
}

// Result is what discovery found.
type Result struct {
	Agents    []Agent // winners, by name
	Version   string  // the installed pi-subagents version, "" when it is not installed
	Installed bool
	Dir       string // the pi-subagents package folder
}

const extraDirsEnv = "PI_SUBAGENT_EXTRA_AGENT_DIRS"

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}

func stringsAt(set *settings.Set, l settings.Layer, key string) []string {
	r, ok := set.LayerValue(l, key)
	if !ok || !r.IsArray() {
		return nil
	}
	var out []string
	r.ForEach(func(_, v gjson.Result) bool {
		if s := strings.TrimSpace(v.String()); s != "" {
			out = append(out, s)
		}
		return true
	})
	return out
}

// Discover finds the agents in pi-subagents' order, lowest priority first: builtin, package,
// user, project. A later definition replaces an earlier one of the same name and records it
// as shadowed.
func Discover(o Options) Result {
	var res Result
	set := o.Set
	if set == nil {
		return res
	}
	pkgs := packages.List(set)
	if o.Dir != "" {
		res.Installed, res.Dir, res.Version = true, o.Dir, packageVersion(o.Dir)
	}
	var pkgAgentDirs []string
	for _, p := range pkgs {
		name, _, isNPM := packages.NPMName(p.Source)
		// pi-subagents may also be a folder package (a checkout, or a path in settings): its name is in package.json
		if p.Installed && (isNPM && name == "pi-subagents" || p.Name == "pi-subagents") {
			if o.Dir == "" {
				res.Installed, res.Version, res.Dir = true, p.Version, p.Dir
			}
			continue
		}
		if p.Installed {
			pkgAgentDirs = append(pkgAgentDirs, packageAgentDirs(p.Dir)...)
		}
	}
	if !res.Installed {
		return res
	}

	var layers [][]string // each: dirs of one source, with the source name first
	var sources []string
	push := func(source string, dirs []string) {
		if len(dirs) > 0 {
			layers, sources = append(layers, dirs), append(sources, source)
		}
	}
	push("builtin", []string{filepath.Join(res.Dir, "agents")})
	push("package", pkgAgentDirs)

	env := o.Environ
	if len(env) == 0 {
		env = os.Environ()
	}
	var user []string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, extraDirsEnv+"="); ok {
			for _, d := range filepath.SplitList(v) {
				if d != "" {
					user = append(user, d)
				}
			}
		}
	}
	for _, d := range stringsAt(set, settings.User, "subagents.agentScanDirs") {
		user = append(user, globDirs(expand(d, o.Home))...)
	}
	user = append(user, filepath.Join(o.AgentDir, "agents"), filepath.Join(o.Home, ".agents"))
	push("user", user)

	var project []string
	if set.ProjectTrusted() {
		for _, d := range stringsAt(set, settings.Project, "subagents.agentScanDirs") {
			project = append(project, globDirs(expand(d, o.Cwd))...)
		}
		project = append(project, nearestProjectDirs(o.Cwd, o.Home)...)
	}
	push("project", project)

	excluded := append(stringsAt(set, settings.User, "subagents.agentExcludeDirs"), stringsAt(set, settings.Project, "subagents.agentExcludeDirs")...)
	for i := range excluded {
		excluded[i] = filepath.Clean(expand(excluded[i], o.Home))
	}
	isExcluded := func(dir string) bool {
		for _, e := range excluded {
			if dir == e || strings.HasPrefix(dir, e+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}

	byName := map[string]*Agent{}
	var order []string
	for i, dirs := range layers {
		for _, dir := range dirs {
			if isExcluded(dir) {
				continue
			}
			for _, a := range loadDir(dir, sources[i], isExcluded) {
				if prev, ok := byName[a.Name]; ok {
					a.Shadowed = append(append([]string(nil), prev.Shadowed...), prev.File)
					*prev = a
					continue
				}
				c := a
				byName[a.Name] = &c
				order = append(order, a.Name)
			}
		}
	}
	sort.Strings(order)
	for _, n := range order {
		res.Agents = append(res.Agents, *byName[n])
	}
	return res
}

// globDirs expands a scan-dir entry with simple wildcards into the folders it names.
func globDirs(p string) []string {
	if !strings.ContainsAny(p, "*?[") {
		return []string{p}
	}
	m, _ := filepath.Glob(p)
	var out []string
	for _, d := range m {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// nearestProjectDirs are the agent folders of the closest ancestor (or the folder itself) that
// is a project: one with a .pi or a legacy .agents folder. The walk stops at the user's home
// folder, as pi-subagents does: ~/.pi and ~/.agents are user configuration, never a project.
func nearestProjectDirs(cwd, home string) []string {
	homes := map[string]bool{}
	for _, h := range []string{home, os.Getenv("HOME")} {
		if h != "" {
			homes[realPath(h)] = true
		}
	}
	for dir := filepath.Clean(cwd); ; {
		if homes[realPath(dir)] {
			return nil
		}
		var found []string
		legacy, preferred := filepath.Join(dir, ".agents"), filepath.Join(dir, ".pi", "agents")
		isProject := isDir(legacy) || isDir(filepath.Join(dir, ".pi"))
		for _, d := range []string{legacy, preferred} {
			if isDir(d) {
				found = append(found, d)
			}
		}
		if isProject {
			return found
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// isLegacySkillPath reports whether a file sits under a ".agents/skills" folder: those are
// skills, not agents, though they have the same frontmatter.
func isLegacySkillPath(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return false
	}
	parts := strings.Split(strings.ToLower(rel), string(filepath.Separator))
	if strings.EqualFold(filepath.Base(root), ".agents") {
		parts = append([]string{".agents"}, parts...)
	}
	for i, p := range parts {
		if p == ".agents" && i+1 < len(parts) && parts[i+1] == "skills" {
			return true
		}
	}
	return false
}

// packageAgentDirs are the agent folders another package declares in its package.json, under
// pi-subagents.agents or pi.subagents.agents.
func packageAgentDirs(dir string) []string {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var pj struct {
		PiSubagents struct {
			Agents []string `json:"agents"`
		} `json:"pi-subagents"`
		Pi struct {
			Subagents struct {
				Agents []string `json:"agents"`
			} `json:"subagents"`
		} `json:"pi"`
	}
	if json.Unmarshal(b, &pj) != nil {
		return nil
	}
	var out []string
	for _, rel := range append(pj.PiSubagents.Agents, pj.Pi.Subagents.Agents...) {
		out = append(out, filepath.Join(dir, rel))
	}
	return out
}

// loadDir reads every agent file under dir (recursively, not chains).
func loadDir(dir, source string, isExcluded func(string) bool) []Agent {
	var out []Agent
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || isExcluded(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".md") || strings.HasSuffix(path, ".chain.md") || isLegacySkillPath(dir, path) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil || len(b) > 512<<10 {
			return nil
		}
		doc := ParseDoc(string(b))
		name, ok := doc.Scalar("name")
		if !ok || strings.TrimSpace(name) == "" {
			return nil
		}
		if pkg, ok := doc.Scalar("package"); ok && strings.TrimSpace(pkg) != "" {
			name = strings.TrimSpace(pkg) + "." + strings.TrimSpace(name)
		}
		desc, _ := doc.Scalar("description")
		out = append(out, Agent{Name: strings.TrimSpace(name), Source: source, File: path, Description: desc, Doc: doc})
		return nil
	})
	return out
}

func packageVersion(dir string) string {
	var p struct {
		Version string `json:"version"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	_ = json.Unmarshal(b, &p)
	return p.Version
}
