package pack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Choice is what the user changed about the set (config "extensions").
type Choice struct {
	On, Off []string // item IDs
	Extra   []string // more extensions, by path
}

// Active says whether an item is loaded. tracing is whether Langfuse keys exist: without them the plugin does nothing.
func (c Choice) Active(it Item, tracing bool) bool {
	on := it.Default
	for _, id := range c.On {
		on = on || strings.EqualFold(id, it.ID)
	}
	for _, id := range c.Off {
		if strings.EqualFold(id, it.ID) {
			return false
		}
	}
	return on && (it.ID != "tracing" || tracing)
}

// builtins are Pi's own extensions, which --no-extensions would switch off too.
var builtins = []string{"mcp", "codemode", "tool-search", "llama.cpp"}

// Launch is how Pi is started with the set.
type Launch struct {
	Args []string
	Env  []string
	// Missing are the user's own extension paths that do not exist.
	Missing []string
}

// Launch builds the arguments and the variables. agentDir is Pi's folder, cwd the project's, home the user's.
func (s Store) Launch(c Choice, tracing bool, agentDir, cwd, home string) Launch {
	var l Launch
	add := func(flag, p string) { l.Args = append(l.Args, flag, p) }
	l.Args = append(l.Args, "--no-extensions")
	off := offBuiltins(agentDir)
	for _, b := range builtins {
		if !off[b] {
			add("-e", "builtin:"+b)
		}
	}
	var child []string
	theirs, traced := childPolicy(agentDir)
	for _, it := range Items() {
		if !c.Active(it, tracing) {
			continue
		}
		root := s.Root(it)
		for _, e := range it.entries {
			p := filepath.Join(root, filepath.FromSlash(e))
			add("-e", p)
			switch {
			case it.ID == "tracing" && !traced: // a subagent's turns belong in the trace of the turn that started it
				child = append(child, "pi-langfuse="+p)
			case it.child && !theirs:
				child = append(child, it.ID+"="+p)
			}
		}
		for _, e := range it.skills {
			add("--skill", filepath.Join(root, filepath.FromSlash(e)))
		}
		for _, e := range it.prompts {
			add("--prompt-template", filepath.Join(root, filepath.FromSlash(e)))
		}
	}
	for _, p := range c.Extra {
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			p = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(p) || !exists(p) {
			l.Missing = append(l.Missing, p)
			continue
		}
		add("-e", p)
	}
	if c.Active(mustFind("subagents"), tracing) {
		l.Env = append(l.Env, "CREAMPI_SUBAGENTS_DIR="+s.Root(mustFind("subagents")))
		// Subagents load the extensions of Pi's settings. For someone whose settings name none, they would have no web or
		// file search: the companion registers these with pi-subagents. A policy of the user's own is left alone.
		if len(child) > 0 {
			b, _ := json.Marshal(child)
			l.Env = append(l.Env, "CREAMPI_CHILD_EXTENSIONS="+string(b))
		}
	}
	l.Env = append(l.Env, "PILENS_DATA_DIR="+s.lensData(cwd))
	return l
}

func mustFind(id string) Item { it, _ := Find(id); return it }

// lensData is where pi-lens keeps what it knows about the project in cwd: a folder for each project. pi-lens keeps all
// projects in one folder by default, and at every start it looks on the disk for every project in it, with Pi standing
// still meanwhile. One project on a slow drive (a network folder, say) then slows down every start of every other one.
func (s Store) lensData(cwd string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_':
			return r
		}
		return '-'
	}, cwd)
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	return filepath.Join(s.Dir, "lens", strings.Trim(name, "-")+"-"+hash8(cwd))
}

type piSettings struct {
	Extensions []string          `json:"extensions"`
	Packages   []json.RawMessage `json:"packages"`
	Subagents  struct {
		Default     json.RawMessage `json:"defaultExtensions"`
		DefaultOnly json.RawMessage `json:"defaultSubagentOnlyExtensions"`
	} `json:"subagents"`
}

func readSettings(agentDir string) piSettings {
	var s piSettings
	if b, err := os.ReadFile(filepath.Join(agentDir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func offBuiltins(agentDir string) map[string]bool {
	out := map[string]bool{}
	for _, e := range readSettings(agentDir).Extensions {
		for _, sign := range []string{"-", "!"} {
			if b, ok := strings.CutPrefix(e, sign+"builtin:"); ok {
				out[b] = true
			}
		}
	}
	return out
}

// childPolicy says whether Pi's settings give subagents extensions already (a list for them, or packages they would load),
// and whether those include a tracing plugin. Adding ours to them could load one extension twice, which fails the subagent.
func childPolicy(agentDir string) (theirs, traced bool) {
	s := readSettings(agentDir)
	list := append(append([]byte{}, s.Subagents.Default...), s.Subagents.DefaultOnly...)
	theirs = len(list) > 0 || len(s.Packages) > 0
	if len(s.Subagents.Default) == 0 { // without a list a subagent loads the packages
		for _, p := range s.Packages {
			list = append(list, p...)
		}
	}
	return theirs, strings.Contains(string(list), "observability")
}
