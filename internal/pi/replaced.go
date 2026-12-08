package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// BuiltChange is how many of the four creampi changes are implemented. Rows
// whose FromChange is higher stay inactive (their UI is shown as Pi sends it).
const BuiltChange = 1

// Row describes an extension whose user interface creampi replaces. The
// extension itself still loads (design D3): only its commands, statuses and
// widgets are hidden.
type Row struct {
	Name        string
	Packages    []string // package.json "name" values
	Files       []string // base-name globs for loose extension files
	StatusKeys  []string // setStatus keys / prefixes to hide
	WidgetKeys  []string // setWidget keys / prefixes to hide
	HideAllCmds bool     // hide every command from this extension
	FromChange  int      // first creampi change that replaces it
	// WidgetIsData marks widgets that creampi hides *and* reads as data.
	WidgetIsData bool
	Note         string
}

// Table is the single replaced-UI table for all changes (design D3).
func Table() []Row {
	return []Row{
		{Name: "pi-notify", Packages: []string{"pi-notify"}, FromChange: 1, Note: "creampi notifies itself"},
		{Name: "pi-powerline-footer", Packages: []string{"pi-powerline-footer"}, HideAllCmds: true,
			StatusKeys: []string{"stash"}, WidgetKeys: []string{"powerline-"}, FromChange: 1},
		{Name: "pi-tool-display", Packages: []string{"pi-tool-display"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-tool-renderer", Packages: []string{"@vanillagreen/pi-tool-renderer"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-image-view", Packages: []string{"pi-image-view"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-token-speed", Packages: []string{"@tian.zuo/pi-token-speed"}, HideAllCmds: true,
			StatusKeys: []string{"token-speed"}, FromChange: 1},
		{Name: "orca", Files: []string{"orca-*.ts"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-interactive-shell", Packages: []string{"pi-interactive-shell"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-btw", Packages: []string{"@fradser/pi-btw"}, HideAllCmds: true, FromChange: 1},
		{Name: "pi-openspec-status", Packages: []string{"pi-openspec-status-store-aware", "pi-openspec-status"},
			WidgetKeys: []string{"openspec"}, FromChange: 2},
		{Name: "pi-subagents", Packages: []string{"pi-subagents"}, WidgetKeys: []string{"subagent-async"},
			WidgetIsData: true, FromChange: 2},
	}
}

func (r Row) active() bool { return r.FromChange <= BuiltChange }

// Enable switches on one row ahead of its change, because its panel exists
// (for example the OpenSpec section). Rows are matched by name.
func (m *Matcher) Enable(name string) {
	for i := range m.rows {
		if m.rows[i].Name == name {
			m.rows[i].FromChange = 0
		}
	}
}

// Matcher resolves command sources to table rows.
type Matcher struct {
	rows  []Row
	names map[string]string // dir -> package name ("" if none)
	keep  map[string]bool   // rows whose own UI the user keeps (config extensions.keepUI), by name
}

// Keep sets the extensions whose own commands, statuses and widgets stay visible although creampi
// replaces their UI (config extensions.keepUI). Names are the table's, ignoring case.
func (m *Matcher) Keep(names []string) {
	m.keep = map[string]bool{}
	for _, n := range names {
		m.keep[strings.ToLower(strings.TrimSpace(n))] = true
	}
}

// Kept reports whether the user keeps this row's own UI.
func (m *Matcher) Kept(r *Row) bool { return r != nil && m.keep[strings.ToLower(r.Name)] }

// hides says whether a row's UI is hidden now: its change is built and the user did not keep it.
func (m *Matcher) hides(r *Row) bool { return r.active() && !m.Kept(r) }

// NewMatcher builds a matcher over Table().
func NewMatcher() *Matcher { return &Matcher{rows: Table(), names: map[string]string{}} }

// packageName finds the nearest package.json name above path.
func (m *Matcher) packageName(path string) string {
	dir := filepath.Dir(path)
	for i := 0; i < 8 && dir != "/" && dir != "."; i++ {
		if n, ok := m.names[dir]; ok {
			return n
		}
		b, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err == nil {
			var p struct{ Name string }
			_ = json.Unmarshal(b, &p)
			m.names[dir] = p.Name
			return p.Name
		}
		dir = filepath.Dir(dir)
	}
	return ""
}

// RowFor returns the table row for an extension source path (a command's
// sourceInfo.path, or an extension file), or nil.
func (m *Matcher) RowFor(srcPath string) *Row {
	if strings.HasPrefix(srcPath, "builtin:") || srcPath == "" {
		return nil
	}
	pkg := m.packageName(srcPath)
	base := filepath.Base(srcPath)
	for i := range m.rows {
		r := &m.rows[i]
		for _, p := range r.Packages {
			if pkg != "" && pkg == p {
				return r
			}
		}
		for _, g := range r.Files {
			if ok, _ := filepath.Match(g, base); ok {
				return r
			}
		}
	}
	return nil
}

// HideCommand reports whether a command registered from srcPath is hidden:
// commands of rows with HideAllCmds, and creampi's internal "creampi-*".
func (m *Matcher) HideCommand(name, srcPath string) bool {
	if strings.HasPrefix(name, "creampi-") {
		return true
	}
	r := m.RowFor(srcPath)
	return r != nil && m.hides(r) && r.HideAllCmds
}

func hasKey(keys []string, k string) bool {
	for _, p := range keys {
		if k == p || (strings.HasSuffix(p, "-") && strings.HasPrefix(k, p)) {
			return true
		}
	}
	return false
}

// HideStatus reports whether a setStatus key is hidden.
func (m *Matcher) HideStatus(key string) bool {
	for i := range m.rows {
		if r := &m.rows[i]; m.hides(r) && hasKey(r.StatusKeys, key) {
			return true
		}
	}
	return false
}

// HideWidget reports whether a setWidget key is hidden.
func (m *Matcher) HideWidget(key string) bool {
	for i := range m.rows {
		if r := &m.rows[i]; m.hides(r) && hasKey(r.WidgetKeys, key) {
			return true
		}
	}
	return false
}

// ChildEnv removes variables that must not reach Pi under creampi: ORCA_*
// (host hooks of another tool) so the orca extensions stay inert.
func ChildEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "ORCA_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Command is one entry of Pi's get_commands.
type Command struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Source       string `json:"source"`
	ArgumentHint string `json:"argumentHint"`
	SourceInfo   struct {
		Path string `json:"path"`
	} `json:"sourceInfo"`
}

// FilterCommands removes commands creampi hides (replaced UI, internal
// creampi-*), keeping Pi's order. Completion and the palette use this list.
func (m *Matcher) FilterCommands(in []Command) []Command {
	out := make([]Command, 0, len(in))
	for _, c := range in {
		if m.HideCommand(c.Name, c.SourceInfo.Path) {
			continue
		}
		out = append(out, c)
	}
	return out
}
