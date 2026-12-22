package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/agents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// The Agents window: every subagent pi-subagents would discover, how
// each is set up and where each value comes from, and ways to change it. It is a window of the
// Settings machinery, so scope, search, the save preview and the changed-on-disk checks are
// the ones every other settings screen has.

type agentsState struct {
	res    agents.Result
	ready  bool
	open   string // the agent whose fields are shown, "" for the list
	rows   []agRow
	prompt *newAgentDraft
}

type agRow struct {
	kind  string // agent, field, global, scope, prompt, settings
	agent string // the agent's name
	key   string // a field's key, or a global setting's key
}

type agentsLoadedMsg struct{ res agents.Result }

// loadAgents reads the agent definitions off the UI goroutine.
func (m *Model) loadAgents() tea.Cmd {
	if m.set.set == nil {
		return nil
	}
	opts := agents.Options{Home: m.homeDir(), AgentDir: m.agentDir, Cwd: m.cwd, Set: m.set.set}
	return func() tea.Msg { return agentsLoadedMsg{res: agents.Discover(opts)} }
}

func (m *Model) agentsLoaded(msg agentsLoadedMsg) tea.Cmd {
	m.ag.res, m.ag.ready = msg.res, true
	if m.ag.open != "" && m.agentNamed(m.ag.open) == nil && m.ag.open != "@settings" {
		m.ag.open = "" // the agent is gone (deleted, or a file moved)
	}
	m.refreshSettings()
	return nil
}

// reloadAgentsNow re-reads the agents on the spot, after a change this window made.
func (m *Model) reloadAgentsNow() {
	if m.set.set == nil {
		return
	}
	dir := ""
	for _, e := range m.ownExts {
		if e.Name == "pi-subagents" {
			dir = e.Path
		}
	}
	m.ag.res = agents.Discover(agents.Options{Dir: dir, Home: m.homeDir(), AgentDir: m.agentDir, Cwd: m.cwd, Set: m.set.set})
	m.ag.ready = true
	if m.ag.open != "" && m.ag.open != "@settings" && m.agentNamed(m.ag.open) == nil {
		m.ag.open = ""
	}
	m.refreshSettings()
}

func (m *Model) agentNamed(name string) *agents.Agent {
	for i := range m.ag.res.Agents {
		if m.ag.res.Agents[i].Name == name {
			return &m.ag.res.Agents[i]
		}
	}
	return nil
}

var agentSources = []struct{ source, title string }{
	{"project", "Project agents"}, {"user", "User agents"}, {"package", "Package agents"}, {"builtin", "Builtin agents"},
}

// globalSpecs are pi-subagents' settings-level keys. They are not Pi settings, so they are
// not in the checked schema; the row editors of the Pi settings screen edit them all the same.
var globalSpecs = []settings.KeySpec{
	{Key: "subagents.defaultModel", Type: "string", Label: "Default model", Help: "The model an agent without one uses. Empty inherits the session's model."},
	{Key: "subagents.defaultProvider", Type: "string", Label: "Default provider", Help: "The provider tried first when a model name has no provider."},
	{Key: "subagents.defaultThinking", Type: "string", Label: "Default thinking level", Help: "Thinking level for agents that set none."},
	{Key: "subagents.disableThinking", Type: "bool", Label: "Disable thinking", Help: "Run every subagent without a thinking level."},
	{Key: "subagents.disableBuiltins", Type: "bool", Label: "Disable builtin agents", Help: "Hide every agent pi-subagents ships, at once."},
	{Key: "subagents.defaultExtensions", Type: "strings", Label: "Default extensions", Help: "Extensions every agent without its own list loads. Setting it stops children loading the parent's ambient extensions."},
	{Key: "subagents.defaultSubagentOnlyExtensions", Type: "strings", Label: "Default child-only extensions", Help: "Extensions loaded in children only, keeping ambient discovery."},
	{Key: "subagents.agentScanDirs", Type: "strings", Label: "Extra agent folders", Help: "More folders to scan for agent files (globs allowed)."},
	{Key: "subagents.agentExcludeDirs", Type: "strings", Label: "Excluded agent folders", Help: "Folders not scanned for agents."},
	{Key: "subagents.modelScope.enforce", Type: "bool", Label: "Model scope: enforce", Help: "Reject models outside the allow-lists instead of only warning."},
	{Key: "subagents.modelScope.strict", Type: "bool", Label: "Model scope: strict", Help: "With enforce, also reject inherited and default models that are out of scope."},
	{Key: "subagents.modelScope.allow", Type: "strings", Label: "Model scope: allowed models", Help: "Patterns for every agent (provider/id, * wildcards, or inherit)."},
}

func init() {
	for i := range globalSpecs {
		globalSpecs[i].Section = "Subagent settings"
		globalSpecs[i].Apply = settings.ApplyNext
	}
}

func globalSpec(key string) (settings.KeySpec, bool) {
	for _, s := range globalSpecs {
		if s.Key == key {
			return s, true
		}
	}
	return settings.KeySpec{}, false
}

// ---- the body ----

func (m *Model) agentsBody() tabBody {
	m.set.rows = nil
	m.ag.rows = nil
	if !m.ag.ready {
		return m.agentsInfo("Subagent agents", "reading agents…", "")
	}
	if !m.ag.res.Installed {
		return m.agentsInfo("subagents are off", "creampi extensions on subagents switches them on", "")
	}
	switch m.ag.open {
	case "":
		return m.agentsListBody()
	case "@settings":
		return m.agentsSettingsBody()
	}
	return m.agentFieldsBody()
}

// agentsInfo is a window that only says something: a header and one inert row, because the
// list builder drops a header with nothing selectable under it.
func (m *Model) agentsInfo(title, line, hint string) tabBody {
	items := []dialog.Item{{Label: title, Header: true}}
	items = m.addAgRow(items, line, hint, "", agRow{kind: "info"})
	return tabBody{Items: items, Help: "esc close"}
}

func (m *Model) addAgRow(items []dialog.Item, label, hint, find string, r agRow) []dialog.Item {
	items = append(items, dialog.Item{Label: label, Hint: hint, Find: find})
	m.ag.rows = append(m.ag.rows, r)
	m.set.rows = append(m.set.rows, setRow{kind: "ag" + r.kind, text: r.key, sub: r.agent})
	return items
}

func (m *Model) agentSummary(a agents.Agent) string {
	fs := agents.Effective(a, agents.LoadOverrides(m.set.set, a.Name), m.ag.res.Version)
	get := func(k string) agents.Field {
		for _, f := range fs {
			if f.Key == k {
				return f
			}
		}
		return agents.Field{}
	}
	model := get("model").Value
	if model == "" || model == "not set" {
		model = "inherits"
	}
	parts := []string{model}
	if th := get("thinking").Value; th != "" && th != "not set" && th != "inherits" {
		parts = append(parts, th)
	}
	if get("disabled").Value == "true" {
		parts = append(parts, "disabled")
	}
	if n := len(a.Shadowed); n > 0 {
		parts = append(parts, fmt.Sprintf("hides %d", n))
	}
	return strings.Join(parts, " · ")
}

func (m *Model) agentsListBody() tabBody {
	var items []dialog.Item
	items = append(items, dialog.Item{Label: fmt.Sprintf("pi-subagents %s · %d agents", orQ(m.ag.res.Version), len(m.ag.res.Agents)), Header: true})
	items = m.addAgRow(items, "Subagent settings", "defaults, model scope, folders", "settings defaults scope", agRow{kind: "settings"})
	for _, g := range agentSources {
		var rows []agents.Agent
		for _, a := range m.ag.res.Agents {
			if a.Source == g.source {
				rows = append(rows, a)
			}
		}
		if len(rows) == 0 {
			continue
		}
		items = append(items, dialog.Item{Label: g.title, Header: true})
		for _, a := range rows {
			items = m.addAgRow(items, a.Name, m.agentSummary(a), a.Description+" "+a.File, agRow{kind: "agent", agent: a.Name})
		}
	}
	return tabBody{Items: items, Preview: m.agentPreview(), Help: "enter open · E eject · n new · D delete · p prompt"}
}

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func (m *Model) currentAgRow() (agRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.ag.rows) {
		return agRow{}, false
	}
	return m.ag.rows[top.Cursor], true
}

// agentPreview is the details pane of the highlighted agent: where it is and how it is set up.
func (m *Model) agentPreview() []string {
	r, ok := m.currentAgRow()
	if !ok {
		return nil
	}
	if r.kind == "settings" {
		return []string{"pi-subagents' own settings: the model, thinking level and extensions agents get when they say nothing, the model allow-list, and the folders scanned for agents.", "", "enter opens them"}
	}
	a := m.agentNamed(r.agent)
	if a == nil {
		return nil
	}
	out := []string{a.Description, "", a.File}
	for _, s := range a.Shadowed {
		out = append(out, "hides  "+s)
	}
	out = append(out, "")
	for _, f := range agents.Effective(*a, agents.LoadOverrides(m.set.set, a.Name), m.ag.res.Version) {
		if !f.Set {
			continue
		}
		out = append(out, fmt.Sprintf("%-24s %s  · %s", f.Label, shorten(f.Value, 40), f.Source))
	}
	out = append(out, "", "model scope: "+agents.ScopeFor(m.set.set, a.Name).Text())
	return out
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (m *Model) agentFieldsBody() tabBody {
	a := m.agentNamed(m.ag.open)
	if a == nil {
		return m.agentsInfo("that agent is gone", "Press esc to go back to the list", "")
	}
	var items []dialog.Item
	items = append(items, dialog.Item{Label: a.Name + " · " + a.Source + " · " + shortenPath(a.File, m.homeDir()), Header: true})
	for _, f := range agents.Effective(*a, agents.LoadOverrides(m.set.set, a.Name), m.ag.res.Version) {
		// the row is one line in a narrow column: the whole value is in the details pane
		hint := shorten(f.Value, 34) + " · " + f.Source
		if extra := " (file: " + shorten(f.FileValue, 16) + ")"; f.Overridden && len([]rune(hint+extra)) <= 50 {
			hint += extra // what the override replaced, when it fits; the details pane always has it
		}
		items = m.addAgRow(items, f.Label, hint, f.Key, agRow{kind: "field", agent: a.Name, key: f.Key})
	}
	scope := agents.ScopeFor(m.set.set, a.Name)
	items = m.addAgRow(items, "Allowed models", scope.Text(), "modelScope allow models", agRow{kind: "scope", agent: a.Name, key: "allow"})
	items = m.addAgRow(items, "System prompt", fmt.Sprintf("%d lines · opens in your editor", strings.Count(a.Doc.Body, "\n")+1), "prompt", agRow{kind: "prompt", agent: a.Name})
	return tabBody{Items: items, Preview: m.agentFieldPreview(), Help: "enter change · r reset field · R reset all · p prompt · esc back"}
}

func shortenPath(p, home string) string {
	if home != "" && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

func (m *Model) agentFieldPreview() []string {
	r, ok := m.currentAgRow()
	if !ok {
		return nil
	}
	a := m.agentNamed(r.agent)
	if a == nil {
		return nil
	}
	switch r.kind {
	case "prompt":
		if a.Source == "builtin" || a.Source == "package" {
			return []string{"The prompt is in the agent's file. Eject the agent (E) to your own folder to edit it."}
		}
		return []string{"The text below the frontmatter in " + a.File + ".", "", shorten(strings.SplitN(a.Doc.Body, "\n", 2)[0], 80)}
	case "scope":
		return []string{"Models this agent may use: the global list and this agent's list must both allow a model.", "", "global: " + agents.ScopeFor(m.set.set, a.Name).Text(), "", "enter edits this agent's list in subagents.modelScope.agents." + a.Name + ".allow"}
	}
	for _, f := range agents.Effective(*a, agents.LoadOverrides(m.set.set, a.Name), m.ag.res.Version) {
		if f.Key != r.key {
			continue
		}
		out := []string{f.Help, "", "value  " + f.Value, "from   " + f.Source}
		if f.Overridden {
			out = append(out, "file says  "+f.FileValue)
		}
		switch {
		case f.CanOverride:
			out = append(out, "", "changes are saved as an override at the scope above (subagents.agentOverrides."+a.Name+"."+f.Key+"): r removes it")
		case a.Source == "user" || a.Source == "project":
			out = append(out, "", "this field lives in the agent's own file: the change edits "+shortenPath(a.File, m.homeDir()))
		default:
			out = append(out, "", "this field lives in the agent's file: eject the agent (E) to change it")
		}
		out = append(out, "", "applies to the next subagent run")
		return out
	}
	return nil
}

func (m *Model) agentsSettingsBody() tabBody {
	var items []dialog.Item
	items = append(items, dialog.Item{Label: "pi-subagents settings", Header: true})
	for _, sp := range globalSpecs {
		items = m.addAgRow(items, sp.Label, m.piValue(sp), sp.Key, agRow{kind: "global", key: sp.Key})
	}
	return tabBody{Items: items, Preview: m.agentGlobalPreview(), Help: "enter change · r reset · esc back"}
}

func (m *Model) agentGlobalPreview() []string {
	r, ok := m.currentAgRow()
	if !ok {
		return nil
	}
	sp, ok := globalSpec(r.key)
	if !ok {
		return nil
	}
	out := []string{sp.Help, "", "key  " + sp.Key}
	if v := m.set.set.Get(sp.Key); v.Found && len(v.Shadowed) > 0 {
		out = append(out, "overrides the "+sourceTag(v.Shadowed[0])+" value")
	}
	return append(out, "", "applies to the next subagent run")
}

// ---- keys ----

func (m *Model) agentsKey(k string) (tea.Cmd, bool) {
	r, ok := m.currentAgRow()
	switch k {
	case "n":
		return m.newAgentStart(), true
	case "R":
		if ok && r.agent != "" && m.ag.open != "" {
			return m.resetAgent(r.agent), true
		}
	}
	if !ok {
		return nil, k == "enter"
	}
	switch r.kind {
	case "settings":
		if k == "enter" {
			m.ag.open = "@settings"
			m.dialogs.Top().Cursor, m.set.home = 0, true
			m.refreshSettings()
			return nil, true
		}
	case "agent":
		a := m.agentNamed(r.agent)
		switch k {
		case "enter":
			m.ag.open = r.agent
			m.dialogs.Top().Cursor, m.set.home = 0, true
			m.refreshSettings()
			return nil, true
		case "E":
			return m.askEject(a), true
		case "D":
			return m.askDeleteAgent(a), true
		case "p":
			return m.editAgentPrompt(a), true
		}
	case "global":
		sp, _ := globalSpec(r.key)
		switch k {
		case "enter", "space":
			return m.piEdit(sp), true
		case "r", "d":
			return m.piSave(sp, sp.Key, nil, true), true
		}
	case "field":
		a := m.agentNamed(r.agent)
		switch k {
		case "enter", "space":
			return m.editAgentField(a, r.key), true
		case "r":
			return m.resetAgentField(a, r.key), true
		case "p":
			return m.editAgentPrompt(a), true
		case "E":
			return m.askEject(a), true
		}
	case "scope":
		if k == "enter" || k == "space" {
			return m.editAgentScope(m.agentNamed(r.agent)), true
		}
	case "prompt":
		if k == "enter" || k == "space" || k == "p" {
			return m.editAgentPrompt(m.agentNamed(r.agent)), true
		}
	}
	return nil, false
}

// agentsBack steps out of an agent's fields (or the settings list) to the list.
func (m *Model) agentsBack() bool {
	if m.ag.open == "" {
		return false
	}
	m.ag.open = ""
	m.dialogs.Top().Cursor, m.set.home = 0, true
	m.refreshSettings()
	return true
}

// ---- changing a field ----

// agentSaved is what runs after a change was written: re-read the agents and say when it applies.
func (m *Model) agentSaved() tea.Cmd {
	m.reloadAgentsNow()
	return m.showToast("saved · applies to the next subagent run")
}

// currentFieldText is the value shown for an agent field, as text to edit.
func (m *Model) currentField(a *agents.Agent, key string) (agents.Field, bool) {
	for _, f := range agents.Effective(*a, agents.LoadOverrides(m.set.set, a.Name), m.ag.res.Version) {
		if f.Key == key {
			return f, true
		}
	}
	return agents.Field{}, false
}

func (m *Model) editAgentField(a *agents.Agent, key string) tea.Cmd {
	if a == nil {
		return nil
	}
	f, ok := m.currentField(a, key)
	if !ok {
		return nil
	}
	if !f.CanOverride && (a.Source == "builtin" || a.Source == "package") {
		return m.showToast(f.Label + " lives in the agent's file: eject " + a.Name + " first (E)")
	}
	if f.Kind == agents.KindBlock {
		return m.editAgentPrompt(a)
	}
	switch f.Kind {
	case agents.KindBool:
		return m.setAgentField(a, f, f.Value != "true", "")
	case agents.KindEnum:
		m.chooseEnum(f.Label, f.Value, f.Enum, func(v string) tea.Cmd { return m.setAgentField(a, f, v, v) })
		return nil
	case agents.KindList:
		cur := f.Value
		if cur == "not set" || cur == "none" || cur == "cleared" {
			cur = ""
		}
		return m.piAskText(f.Label+" (comma-separated; empty = none)", cur, func(text string) tea.Cmd {
			var items []string
			for _, p := range strings.Split(text, ",") {
				if p = strings.TrimSpace(p); p != "" {
					items = append(items, p)
				}
			}
			if items == nil {
				items = []string{}
			}
			return m.setAgentField(a, f, items, strings.Join(items, ", "))
		})
	default:
		cur := f.Value
		if cur == "not set" || cur == "inherits" || cur == "cleared" {
			cur = ""
		}
		return m.piAskText(f.Label+" (empty clears it)", cur, func(text string) tea.Cmd {
			text = strings.TrimSpace(text)
			if text == "" {
				return m.resetAgentField(a, f.Key)
			}
			if f.Kind == agents.KindNumber {
				if n, err := strconv.Atoi(text); err != nil || n < 1 {
					return m.showToast(f.Label + ": enter a whole number of 1 or more · nothing saved")
				}
			}
			return m.setAgentField(a, f, text, text)
		})
	}
}

// setAgentField saves one value by the route the field allows: an override at the chosen
// scope, else an edit of the agent's own file. text is the file form of the value.
func (m *Model) setAgentField(a *agents.Agent, f agents.Field, value any, text string) tea.Cmd {
	if f.CanOverride {
		edit, err := agents.OverrideEdit(m.ag.res.Version, m.scopeLayer(), a.Name, f.Key, value)
		if err != nil {
			return m.showToast(err.Error() + " · nothing saved")
		}
		return m.confirmEdits(saveJob{edits: []settings.Edit{edit}, label: "agent " + a.Name + " " + f.Label, how: settings.ApplyNext, after: m.agentSaved})
	}
	if a.Source != "user" && a.Source != "project" {
		return m.showToast("eject " + a.Name + " first (E): " + f.Label + " lives in its file")
	}
	fe := agents.FMEdit{Key: f.Key}
	switch v := value.(type) {
	case bool:
		fe.Text = strconv.FormatBool(v)
	case []string:
		fe.List = v
	default:
		fe.Text = text
	}
	return m.confirmAgentFile(a, []agents.FMEdit{fe}, "agent "+a.Name+" "+f.Label)
}

func (m *Model) resetAgentField(a *agents.Agent, key string) tea.Cmd {
	if a == nil {
		return nil
	}
	f, ok := m.currentField(a, key)
	if !ok {
		return nil
	}
	if f.CanOverride {
		layer := m.scopeLayer()
		ov := agents.LoadOverrides(m.set.set, a.Name)
		src := ov.User
		if layer == settings.Project {
			src = ov.Project
		}
		if _, has := src[key]; !has {
			return m.showToast("no override of " + f.Label + " at " + string(layer) + " scope")
		}
		return m.confirmEdits(saveJob{edits: []settings.Edit{agents.ClearOverrideEdit(layer, a.Name, key)}, label: "agent " + a.Name + " " + f.Label + " reset", how: settings.ApplyNext, after: m.agentSaved})
	}
	if a.Source != "user" && a.Source != "project" {
		return m.showToast(f.Label + " is set in the agent's file: nothing to reset")
	}
	return m.confirmAgentFile(a, []agents.FMEdit{{Key: key, Delete: true}}, "agent "+a.Name+" "+f.Label+" removed from its file")
}

func (m *Model) resetAgent(name string) tea.Cmd {
	layer := m.scopeLayer()
	ov := agents.LoadOverrides(m.set.set, name)
	src := ov.User
	if layer == settings.Project {
		src = ov.Project
	}
	if len(src) == 0 {
		return m.showToast(name + " has no overrides at " + string(layer) + " scope")
	}
	return m.confirmEdits(saveJob{edits: []settings.Edit{agents.ResetEdit(layer, name)}, label: "agent " + name + " overrides reset", how: settings.ApplyNext, after: m.agentSaved})
}

// editAgentScope edits this agent's own model allow-list.
func (m *Model) editAgentScope(a *agents.Agent) tea.Cmd {
	if a == nil {
		return nil
	}
	cur := strings.Join(agents.ScopeFor(m.set.set, a.Name).Agent, ", ")
	return m.piAskText("Allowed models for "+a.Name+" (comma-separated patterns; empty removes the list)", cur, func(text string) tea.Cmd {
		var items []string
		for _, p := range strings.Split(text, ",") {
			if p = strings.TrimSpace(p); p != "" {
				items = append(items, p)
			}
		}
		key := settings.Join("subagents.modelScope.agents", a.Name, "allow")
		edit := settings.Edit{Layer: m.scopeLayer(), Key: key, Value: items}
		if len(items) == 0 {
			edit = settings.Edit{Layer: m.scopeLayer(), Key: key, Delete: true}
		}
		return m.confirmEdits(saveJob{edits: []settings.Edit{edit}, label: "agent " + a.Name + " allowed models", how: settings.ApplyNext, after: m.agentSaved})
	})
}

// ---- editing the agent's own file ----

// confirmAgentFile shows what an edit of the agent's file would change and asks before writing.
func (m *Model) confirmAgentFile(a *agents.Agent, edits []agents.FMEdit, label string) tea.Cmd {
	b, err := os.ReadFile(a.File)
	if err != nil {
		return m.showToast("agent file: " + err.Error())
	}
	prev := string(b)
	next, err := agents.EditFrontmatter(prev, edits)
	if err != nil {
		return m.showToast(err.Error())
	}
	if next == prev {
		return m.showToast("nothing to change in " + shortenPath(a.File, m.homeDir()))
	}
	var cs []settings.Change
	for _, e := range edits {
		old, nw := frontLines(prev, e.Key), frontLines(next, e.Key)
		cs = append(cs, settings.Change{Layer: "file", File: a.File, Key: e.Key, Old: old, New: nw})
	}
	m.set.job = &saveJob{label: label, how: settings.ApplyNext, file: &fileSave{path: a.File, prev: prev, next: next}, after: m.agentSaved}
	m.openSavePrompt("Save changes to the agent file?", cs, "")
	return nil
}

func frontLines(text, key string) string {
	d := agents.ParseDoc(text)
	e, ok := d.Find(key)
	if !ok {
		return "(unset)"
	}
	return strings.Join(d.Lines[e.First:e.End], " ⏎ ")
}

type fileSave struct{ path, prev, next string }

// editAgentPrompt opens the agent's file in the editor: its prompt is the text below the
// frontmatter. Only the user's own files are opened; a builtin must be ejected first.
func (m *Model) editAgentPrompt(a *agents.Agent) tea.Cmd {
	if a == nil {
		return nil
	}
	if a.Source != "user" && a.Source != "project" {
		return m.showToast("the prompt is in " + shortenPath(a.File, m.homeDir()) + ": eject " + a.Name + " (E) to edit it")
	}
	if m.working {
		return m.showToast("wait until Pi is idle to edit the prompt")
	}
	if m.execEditor != nil {
		return m.execEditor(a.File)
	}
	return realEditor(a.File)
}

// ---- eject, delete, new ----

func (m *Model) askEject(a *agents.Agent) tea.Cmd {
	if a == nil {
		return nil
	}
	if a.Source != "builtin" && a.Source != "package" {
		return m.showToast(a.Name + " is already your own file")
	}
	layer := m.scopeLayer()
	d := agents.DirsFor(m.set.set)
	m.chooseEnum("Eject "+a.Name+" to "+string(layer)+" agents?", "Cancel", []string{"Cancel", "Eject"}, func(c string) tea.Cmd {
		if c != "Eject" {
			return nil
		}
		dest, err := agents.Eject(*a, layer, d)
		if err != nil {
			return m.showToast("eject: " + err.Error())
		}
		m.reloadAgentsNow()
		return m.showToast("copied to " + shortenPath(dest, m.homeDir()) + " · edit it freely")
	})
	return nil
}

func (m *Model) askDeleteAgent(a *agents.Agent) tea.Cmd {
	if a == nil {
		return nil
	}
	if a.Source != "user" && a.Source != "project" {
		return m.showToast("only your own agent files can be deleted")
	}
	d := agents.DirsFor(m.set.set)
	m.chooseEnum("Delete "+a.Name+" ("+shortenPath(a.File, m.homeDir())+")?", "Cancel", []string{"Cancel", "Delete"}, func(c string) tea.Cmd {
		if c != "Delete" {
			return nil
		}
		if err := agents.Delete(*a, d); err != nil {
			return m.showToast("delete: " + err.Error())
		}
		m.reloadAgentsNow()
		return m.showToast("deleted " + a.Name)
	})
	return nil
}

type newAgentDraft struct {
	name, desc, model, tools string
}

// newAgentStart asks for the new agent's name, description, model, tools and prompt one after
// another, then writes the file.
func (m *Model) newAgentStart() tea.Cmd {
	m.ag.prompt = &newAgentDraft{}
	scope := string(m.scopeLayer())
	return m.piAskText("New agent in "+scope+" · name (lowercase, hyphens)", "", func(name string) tea.Cmd {
		m.ag.prompt.name = strings.TrimSpace(name)
		if err := agents.ValidName(m.ag.prompt.name); err != nil {
			m.ag.prompt = nil
			return m.showToast("new agent: " + err.Error())
		}
		if m.agentNamed(m.ag.prompt.name) != nil {
			n := m.ag.prompt.name
			m.ag.prompt = nil
			return m.showToast("new agent: " + n + " already exists: pick another name")
		}
		return m.piAskText("Description (what it is for)", "", func(desc string) tea.Cmd {
			m.ag.prompt.desc = strings.TrimSpace(desc)
			return m.piAskText("Model (provider/id, empty to inherit)", "", func(model string) tea.Cmd {
				m.ag.prompt.model = strings.TrimSpace(model)
				return m.piAskText("Tools (comma-separated, empty for Pi's built-ins)", "", func(tools string) tea.Cmd {
					m.ag.prompt.tools = tools
					return m.piAskText("System prompt (one line; edit the file for more)", "", func(prompt string) tea.Cmd {
						return m.newAgentFinish(prompt)
					})
				})
			})
		})
	})
}

func (m *Model) newAgentFinish(prompt string) tea.Cmd {
	d := m.ag.prompt
	m.ag.prompt = nil
	if d == nil {
		return nil
	}
	var tools []string
	for _, t := range strings.Split(d.tools, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tools = append(tools, t)
		}
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = "You are " + d.name + ". " + d.desc
	}
	path, err := agents.Create(agents.NewAgent{Name: d.name, Description: d.desc, Model: d.model, Tools: tools, Prompt: prompt}, m.scopeLayer(), agents.DirsFor(m.set.set))
	if err != nil {
		return m.showToast("new agent: " + err.Error())
	}
	m.reloadAgentsNow()
	return m.showToast("created " + shortenPath(path, m.homeDir()))
}
