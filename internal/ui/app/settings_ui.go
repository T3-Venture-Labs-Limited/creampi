package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// Tabs of the Settings screen, in order.
const (
	setSession = iota
	setModels
	setSkills
	setPackages
	setMCP
	setMemory
	setKeys
	setAppearance
	setTools
	setPi // the Pi settings that have no screen of their own, as collapsible sections
	setAgents
)

var settingsTabNames = []string{"Session", "Models", "Skills", "Packages", "MCP", "Memory", "Keys", "Appearance", "Tools", "Pi settings", "Agents"}

// setState is the Settings screen's state; the settings are read when it opens.
type setState struct {
	open        bool
	win         window // which large window is open
	depth       int    // its depth in the dialog stack
	tab         int    // the tab id the highlight is in
	focusTab    int    // -1, or the section to put the highlight in on the next redraw
	home        bool   // the key just handled opened a new list: the highlight goes to its top
	entries     []compEntry
	secs        []section
	scope       settings.Layer // where a change is saved: User or Project
	set         *settings.Set
	job         *saveJob // edits waiting for confirmation
	enumPick    func(string) tea.Cmd
	enumOpts    []string
	rows        []setRow        // selectable rows of the current tab
	keysFolded  map[string]bool // shortcut groups folded in the Shortcuts window
	skills      skills.Inventory
	skillsReady bool
	toolRows    []ToolInfo           // the Tools tab's rows, in order
	skillRows   []skills.Skill       // the Skills tab's rows, in order
	input       func(string) tea.Cmd // what the generic text dialog does with its text
	patIndex    int                  // the model pattern being edited, -1 for a new one
	pick        *setPick             // a row to put the highlight on once its tab has read its rows
	profs       []profState          // the other Pi profiles' settings and skills, read when the Skills tab loads
}

// tabBody is what one tab shows.
type tabBody struct {
	Items   []dialog.Item
	Preview []string
	Help    string
}

// window is one of the large windows. Its tabs are the tab bodies it shows:
// composite windows list them one after another as sections of a single list
// (Settings); the others show one at a time under a tab strip (extensions) or
// show a single one (memory, shortcuts).
type window struct {
	title     string
	tabs      []int
	composite bool
}

var (
	winSettings = window{title: "Settings", tabs: []int{setAppearance, setSession, setModels, setPi}, composite: true}
	winMemory   = window{title: "Memory", tabs: []int{setMemory}}
	winExt      = window{title: "Extensions", tabs: []int{setSkills, setPackages, setMCP, setTools}}
	winKeys     = window{title: "Keyboard shortcuts", tabs: []int{setKeys}}
	winAgents   = window{title: "Subagent agents", tabs: []int{setAgents}}
	allWindows  = []window{winSettings, winMemory, winExt, winKeys, winAgents}
)

// windowFor finds the window that shows a tab and the tab's position in it.
func windowFor(tab int) (window, int) {
	for _, w := range allWindows {
		for i, t := range w.tabs {
			if t == tab {
				return w, i
			}
		}
	}
	return winSettings, 0
}

func (w window) tabNames() []string {
	if w.composite || len(w.tabs) < 2 {
		return nil
	}
	out := make([]string, len(w.tabs))
	for i, t := range w.tabs {
		out[i] = settingsTabNames[t]
	}
	return out
}

// compEntry says which section and which of its rows a selectable row of the
// composed list is.
type compEntry struct{ sec, rel int }

// openSettings opens the window that shows a tab, on that tab (or, in the
// composite Settings window, with the highlight on that section). It reads the
// settings files again, so the window shows what plain Pi would read now.
func (m *Model) openSettings(tab int) tea.Cmd {
	tab = min(max(tab, 0), len(settingsTabNames)-1)
	m.palette = false
	win, idx := windowFor(tab)
	m.set.open, m.set.win, m.set.tab = true, win, tab
	m.set.focusTab = -1
	if win.composite {
		m.set.focusTab = tab
	}
	if m.set.scope == "" {
		m.set.scope = settings.User
	}
	m.set.set = settings.Load(m.agentDir, m.cwd)
	var load tea.Cmd
	if len(m.models) == 0 {
		load = m.fetchModels() // for the pattern preview
	}
	if m.set.scope == settings.Project && !m.set.set.ProjectTrusted() {
		m.set.scope = settings.User
	}
	m.picker = "settings"
	m.OpenDialog(m.settingsFrame())
	m.set.depth = m.dialogs.Len() - 1
	top := m.dialogs.Top()
	top.SetTab(idx)
	m.refreshSettings()
	var agentsLoad tea.Cmd
	if win.title == winAgents.title {
		m.ag.open = ""
		agentsLoad = m.loadAgents()
	}
	var check tea.Cmd
	if win.title == winExt.title && !m.upd.running && time.Since(m.upd.at) > time.Minute {
		check = m.checkUpdates(false) // in the background: the window is already open
		m.refreshSettings()           // so it can say "checking…" at once
	}
	return tea.Batch(load, m.loadSkills(), m.loadMCP(), m.loadMemory(), check, agentsLoad)
}

// scopeChips shows where a change would be saved. Project is offered only when
// the project is trusted.
func (m *Model) scopeChips() string {
	user, proj := "User", "Project"
	set := m.set.set
	trusted := set != nil && set.ProjectTrusted()
	chip := func(name string, on, available bool) string {
		switch {
		case !available:
			return m.styles.Faint.Render(name)
		case on:
			return m.styles.Primary.Bold(true).Render("[" + name + "]")
		}
		return m.styles.Muted.Render(name)
	}
	s := m.styles.Faint.Render("save to ") +
		chip(user, m.set.scope == settings.User, true) + " " +
		chip(proj, m.set.scope == settings.Project, trusted)
	switch {
	case set != nil && set.ProjectDir == "":
		s += m.styles.Faint.Render("  (no project folder)")
	case !trusted:
		s += m.styles.Faint.Render("  (project not trusted)")
	}
	return s
}

func (m *Model) settingsFrame() dialog.Frame {
	return dialog.Frame{
		Title: m.set.win.title, Tabs: m.set.win.tabNames(), Large: true,
		Sub: m.settingsSub(), Foot: m.pendingFooter(),
		Help: m.settingsHelp(""),
		// the same search field as every list; the Memory window searches inside the files
		// with its own "/"
		ShowFilter: m.set.win.title != winMemory.title,
	}
}

// settingsSearch is the text the Settings search holds: the window's own search field.
func (m *Model) settingsSearch() string {
	if f := m.settingsFrameAtDepth(); f != nil {
		return f.Filter
	}
	return ""
}

// settingsSub is the line under the title: the search text while there is one,
// then where changes are saved.
// scopeApplies says whether a section saves into Pi's settings files, where the
// User/Project switch decides which one. Appearance goes to creampi's own config, and
// Memory and Shortcuts are only read.
func scopeApplies(tab int) bool {
	switch tab {
	case setSession, setModels, setSkills, setPackages, setMCP, setTools, setPi, setAgents:
		return true
	}
	return false
}

func (m *Model) settingsSub() string {
	s := ""
	switch {
	case scopeApplies(m.set.tab):
		s = m.scopeChips()
	case m.set.tab == setAppearance:
		s = m.styles.Faint.Render("saved in creampi's config · applies at once")
	}
	if m.set.win.title == winExt.title {
		if u := m.updatesSub(); u != "" {
			if s != "" {
				s += m.styles.Faint.Render("   ")
			}
			s += u
		}
	}
	return s
}

func (m *Model) settingsHelp(rowHelp string) string {
	if f := m.settingsFrameAtDepth(); f != nil && f.Searching {
		return "type to search · enter choose · esc keep the filter"
	}
	parts := []string{"/ search"}
	if scopeApplies(m.set.tab) {
		parts = append(parts, "s scope")
	}
	if scopeApplies(m.set.tab) || len(m.applying.pending) > 0 {
		parts = append(parts, "a apply")
	}
	h := strings.Join(append(parts, "esc close"), " · ")
	if len(m.set.win.tabs) > 1 && !m.set.win.composite {
		h = "←→ tab · " + h
	}
	if rowHelp != "" {
		h = rowHelp + " · " + h
	}
	return h
}

// settingsBody builds one tab. Each tab replaces its case when it is built.
func (m *Model) settingsBody(tab int) tabBody {
	switch tab {
	case setModels:
		return m.modelsBody()
	case setSession:
		return m.sessionBody()
	case setKeys:
		return m.keysBody()
	case setAppearance:
		return m.appearanceBody()
	case setSkills:
		return m.skillsBody()
	case setPackages:
		return m.packagesBody()
	case setMCP:
		return m.mcpBody()
	case setMemory:
		return m.memoryBody()
	case setTools:
		return m.toolsBody()
	case setPi:
		return m.piBody()
	case setAgents:
		return m.agentsBody()
	}
	m.set.rows = nil
	return tabBody{Items: []dialog.Item{{Label: settingsTabNames[tab] + " — not built yet", Header: true}}}
}

// settingsFrameAtDepth is the window's own frame (not a prompt opened above it).
func (m *Model) settingsFrameAtDepth() *dialog.Frame {
	f := m.dialogs.At(m.set.depth)
	if f == nil || !f.Large || m.picker != "settings" {
		return nil
	}
	return f
}

// section is one tab body as built for the composed list.
type section struct {
	tab   int
	body  tabBody
	rows  []setRow
	keep  []int // for each selectable row of the body: its index, or -1 when the search hides it
	title string
}

func matches(it dialog.Item, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(it.Label+" "+it.Hint+" "+it.Find), q)
}

// refreshSettings redraws the open window from the current state.
func (m *Model) refreshSettings() {
	top := m.settingsFrameAtDepth()
	if top == nil {
		return
	}
	win := m.set.win
	tabs := win.tabs
	if !win.composite {
		tabs = []int{win.tabs[min(top.Tab, len(win.tabs)-1)]}
	}
	abs := top.Cursor
	q := strings.ToLower(strings.TrimSpace(m.settingsSearch()))

	var secs []section
	for _, tab := range tabs {
		top.Cursor, m.set.tab = 0, tab
		body := m.settingsBody(tab)
		secs = append(secs, section{tab: tab, body: body, rows: append([]setRow(nil), m.set.rows...), title: settingsTabNames[tab]})
	}

	// compose: one list, with a header per section when the window is composite, rows
	// the search hides left out together with headers that end up with nothing under them
	var items []dialog.Item
	var entries []compEntry
	for si := range secs {
		sec := &secs[si]
		var part []dialog.Item
		var partEntries []compEntry
		pendingHeader := -1
		rel := 0
		for _, it := range sec.body.Items {
			if it.Header {
				pendingHeader = len(part)
				part = append(part, it)
				continue
			}
			if matches(it, q) {
				part = append(part, it)
				partEntries = append(partEntries, compEntry{si, rel})
			} else if pendingHeader >= 0 && pendingHeader == len(part)-1 {
				// nothing under this header yet
			}
			rel++
		}
		part = dropEmptyHeaders(part)
		if len(partEntries) == 0 && q != "" {
			continue
		}
		if win.composite && sec.tab != setPi { // the Pi settings carry their own section lines
			items = append(items, dialog.Item{Label: sec.title, Header: true, Title: true})
		}
		items = append(items, part...)
		entries = append(entries, partEntries...)
	}

	top.Items = items
	m.set.entries, m.set.secs = entries, secs
	if m.set.focusTab >= 0 { // opened for a section: put the highlight at its start
		for i, e := range entries {
			if secs[e.sec].tab == m.set.focusTab {
				abs = i
				break
			}
		}
		m.set.focusTab = -1
	}
	if m.set.pick != nil && !win.composite && len(tabs) == 1 { // opened from the context window for one skill or tool
		var names []string
		ready := false
		switch tabs[0] {
		case setSkills:
			for _, s := range m.set.skillRows {
				names = append(names, s.Name)
			}
			ready = m.set.skillsReady
		case setTools:
			for _, t := range m.set.toolRows {
				names = append(names, t.Name)
			}
			ready = m.mcp.haveInv
		}
		if i, ok := m.applyPick(tabs[0], names, ready); ok {
			abs = i
		}
	}
	if abs >= len(entries) {
		abs = max(len(entries)-1, 0)
	}
	top.Cursor = abs

	// the detail and hint come from the section the highlight is in, built with its own row highlighted
	top.Preview, top.Help = nil, m.settingsHelp("")
	if len(entries) > 0 {
		e := entries[abs]
		sec := secs[e.sec]
		top.Cursor, m.set.tab = e.rel, sec.tab
		body := m.settingsBody(sec.tab)
		m.set.rows = append([]setRow(nil), sec.rows...)
		top.Cursor = abs
		top.Preview = body.Preview
		top.Help = m.settingsHelp(body.Help)
	}
	top.Sub, top.Foot = m.settingsSub(), m.pendingFooter()
}

func dropEmptyHeaders(items []dialog.Item) []dialog.Item {
	var out []dialog.Item
	for i, it := range items {
		if it.Header && (i+1 >= len(items) || items[i+1].Header) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// settingsKey handles the window's own keys. Sections add theirs.
func (m *Model) settingsKey(k string) (tea.Cmd, bool) {
	top := m.settingsFrameAtDepth()
	switch k {
	case "]", "[":
		if top != nil {
			top.DetailScroll += map[string]int{"]": 5, "[": -5}[k]
		}
		return nil, true
	case "s":
		if !scopeApplies(m.set.tab) {
			return m.showToast("the scope applies to Session, Models, Skills, Packages, MCP and Tools"), true
		}
		if m.set.scope == settings.User {
			if m.set.set == nil || !m.set.set.ProjectTrusted() {
				return m.showToast("project scope needs a trusted project: open plain `pi` there and trust it"), true
			}
			m.set.scope = settings.Project
		} else {
			m.set.scope = settings.User
		}
		m.refreshSettings()
		return nil, true
	case "a":
		return m.applyStart(), true
	}
	if top != nil && len(m.set.entries) == 0 && !m.set.win.composite {
		// an empty list still has its own keys (install a package, check MCP servers)
		tab := m.set.win.tabs[min(top.Tab, len(m.set.win.tabs)-1)]
		m.set.tab = tab
		return m.tabKey(tab, k)
	}
	if top == nil || len(m.set.entries) == 0 || top.Cursor >= len(m.set.entries) {
		return nil, false
	}
	// pass the key to the section the highlight is in, with the highlight made
	// relative to that section for the call
	abs := top.Cursor
	e := m.set.entries[abs]
	sec := m.set.secs[e.sec]
	m.set.tab = sec.tab
	m.set.rows = append([]setRow(nil), sec.rows...)
	depth := m.set.depth
	top.Cursor = e.rel
	cmd, ok := m.tabKey(sec.tab, k)
	if f := m.dialogs.At(depth); f != nil {
		if m.set.home {
			f.Cursor = 0
		} else {
			f.Cursor = abs
		}
	}
	m.set.home = false
	return cmd, ok
}

// tabKey routes a key to one tab body's handler.
func (m *Model) tabKey(tab int, k string) (tea.Cmd, bool) {
	switch tab {
	case setModels:
		return m.modelsKey(k)
	case setSession:
		return m.sessionKey(k)
	case setSkills:
		return m.skillsKey(k)
	case setPackages:
		return m.packagesKey(k)
	case setMCP:
		return m.mcpKey(k)
	case setMemory:
		return m.memoryKey(k)
	case setAppearance:
		return m.appearanceKey(k)
	case setKeys:
		return m.keysKey(k)
	case setTools:
		return m.toolsKey(k)
	case setPi:
		return m.piKey(k)
	case setAgents:
		return m.agentsKey(k)
	}
	return nil, false
}

// settingsBackFromApply returns to the Settings screen after the Apply prompt.
func (m *Model) settingsPicker() string {
	if m.set.open {
		return "settings"
	}
	return ""
}

func (m *Model) closeSettings() { m.set.open = false }

func sourceTag(src settings.Source) string {
	if src.Layer == settings.Default {
		return "default"
	}
	return strings.ToLower(string(src.Layer))
}

const settingsApplyRestart = settings.ApplyRestart
