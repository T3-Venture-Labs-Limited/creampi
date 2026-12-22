package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// pkgLineMsg carries one line of a running package command; pkgDoneMsg ends it.
type pkgLineMsg struct {
	run  *packages.Run
	line string
}
type pkgDoneMsg struct {
	run *packages.Run
	err error
}

// pkgState is what the Packages tab remembers.
type pkgState struct {
	list    []packages.Pkg
	open    string        // identity of the package whose entries are shown, or ""
	rows    []pkgRow      // the rows of the current view, in order
	run     *packages.Run // the command whose log is shown or that is running
	log     []string      // its output so far
	logOpen bool
	status  string // "running" / "done" / "failed: …"
}

type pkgRow struct {
	kind  string // pkg, all, ext, skill
	pkg   int    // index into list
	entry int
	what  string // "extensions" or "skills" for all / ext / skill
}

func (m *Model) reloadPackages() {
	if m.set.set != nil {
		m.pkg.list = packages.List(m.set.set)
	}
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "npm:")
	if strings.HasPrefix(id, "/") {
		return filepath.Base(id) + " (local)"
	}
	return id
}

func layerWord(p packages.Pkg) string {
	switch {
	case p.InUser && p.InProject && p.ReplacesUser:
		return "user, project replaces"
	case p.InUser && p.InProject:
		return "user, project delta"
	case p.InProject:
		return "project"
	}
	return "user"
}

func (m *Model) packagesBody() tabBody {
	m.set.rows = nil
	m.pkg.rows = nil
	m.reloadPackages()
	if m.pkg.open != "" {
		if b, ok := m.packageDetail(); ok {
			return b
		}
		m.pkg.open = ""
	}
	var items []dialog.Item
	if m.ownExts != nil {
		var names []string
		for _, e := range m.ownExts {
			names = append(names, shortExt(e.Name))
		}
		items = append(items, dialog.Item{Label: "creampi's own: " + strings.Join(names, ", "), Header: true},
			dialog.Item{Label: "`creampi extensions` switches them · the packages below are plain pi's: here only their skills load", Header: true})
	}
	group, first := "", true
	for i, p := range m.pkg.list {
		g := "User packages"
		if !p.InUser {
			g = "Project packages"
		}
		if g != group {
			group = g
			label := g
			if first { // the update status rides on the first group's header
				if line := m.updatesLine(); line != "" {
					label += " · " + line
				}
				first = false
			}
			items = append(items, dialog.Item{Label: label, Header: true})
		}
		hint := layerWord(p)
		if !p.Installed {
			hint = "not installed · " + hint
		} else {
			eo, ea := p.Count("extensions")
			so, sa := p.Count("skills")
			v := p.Version
			if v == "" {
				v = "?"
			}
			hint = fmt.Sprintf("%s · ext %d/%d · skills %d/%d · %s", m.updateWord(p, v), eo, ea, so, sa, hint)
			if note := m.updateNote(p); note != "" {
				hint += " · " + note
			}
		}
		mark := "  "
		if p.ReplacesUser {
			mark = "! "
		}
		items = append(items, dialog.Item{Label: mark + shortID(p.Identity), Hint: hint})
		m.pkg.rows = append(m.pkg.rows, pkgRow{kind: "pkg", pkg: i})
		m.set.rows = append(m.set.rows, setRow{kind: "pkg"})
	}
	if len(m.pkg.rows) == 0 && m.ownExts == nil {
		items = []dialog.Item{{Label: "no packages — press i to install one", Header: true}}
	}
	return tabBody{Items: items, Preview: m.packagePreview(), Help: "enter open · i install · u update · U update all · R check updates · x remove"}
}

// shortExt is an extension's name without its scope and the "pi-" most of them start with.
func shortExt(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.TrimPrefix(name, "pi-")
}

func (m *Model) currentPkgRow() (pkgRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.pkg.rows) {
		return pkgRow{}, false
	}
	return m.pkg.rows[top.Cursor], true
}

func (m *Model) packagePreview() []string {
	r, ok := m.currentPkgRow()
	if !ok || r.pkg >= len(m.pkg.list) {
		return nil
	}
	p := m.pkg.list[r.pkg]
	out := []string{p.Source}
	if p.Installed {
		out = append(out, p.Dir)
	} else {
		out = append(out, "not found on disk: run an update, or remove the entry")
	}
	if p.ReplacesUser {
		out = append(out, "! the project entry replaces your user entry for this project (no autoload:false)")
	}
	return out
}

// packageDetail lists one package's extensions and skills.
func (m *Model) packageDetail() (tabBody, bool) {
	idx := -1
	for i, p := range m.pkg.list {
		if p.Identity == m.pkg.open {
			idx = i
		}
	}
	if idx < 0 {
		return tabBody{}, false
	}
	p := m.pkg.list[idx]
	var items []dialog.Item
	add := func(it dialog.Item, r pkgRow) {
		items = append(items, it)
		m.pkg.rows = append(m.pkg.rows, r)
		m.set.rows = append(m.set.rows, setRow{kind: "pkgentry"})
	}
	for _, kind := range []string{"extensions", "skills"} {
		list := p.Extensions
		if kind == "skills" {
			list = p.Skills
		}
		on, all := p.Count(kind)
		add(dialog.Item{Label: fmt.Sprintf("all %s", kind), Hint: fmt.Sprintf("%d/%d on", on, all)}, pkgRow{kind: "all", pkg: idx, what: kind})
		for j, e := range list {
			mark := "×"
			if e.Enabled {
				mark = "✓"
			}
			hint := e.Source
			if kind == "extensions" && m.matcher != nil {
				if r := m.matcher.RowFor(e.File); r != nil {
					if m.matcher.Kept(r) {
						hint += " · its own UI kept (extensions.keepUI)"
					} else {
						hint += " · UI replaced by creampi (keep it: extensions.keepUI)"
					}
				}
			}
			add(dialog.Item{Label: "  " + mark + " " + e.Name, Hint: hint}, pkgRow{kind: map[string]string{"extensions": "ext", "skills": "skill"}[kind], pkg: idx, entry: j, what: kind})
		}
	}
	pv := []string{shortID(p.Identity) + " · " + layerWord(p)}
	if p.ReplacesUser {
		pv = append(pv, "! the project entry replaces your user entry here")
	}
	return tabBody{Items: items, Preview: pv, Help: "enter toggle · u user · p project · r reset · esc packages"}, true
}

// packagesKey handles the Packages tab's keys.
func (m *Model) packagesKey(k string) (tea.Cmd, bool) {
	if m.pkg.run != nil && m.pkg.logOpen {
		return nil, false
	}
	r, ok := m.currentPkgRow()
	if m.pkg.open != "" {
		if !ok {
			return nil, false
		}
		switch k {
		case "enter", "space":
			return m.togglePkgEntry(r, m.scopeLayer(), -1), true
		case "u":
			return m.togglePkgEntry(r, settings.User, -1), true
		case "p":
			return m.togglePkgEntry(r, settings.Project, -1), true
		case "r":
			return m.togglePkgEntry(r, m.scopeLayer(), int(skillsInheritMark)), true
		}
		return nil, false
	}
	switch k {
	case "enter":
		if ok && r.kind == "pkg" {
			m.pkg.open = m.pkg.list[r.pkg].Identity
			m.dialogs.Top().Cursor, m.set.home = 0, true
			m.refreshSettings()
		}
		return nil, true
	case "i":
		return m.askInstall(), true
	case "R":
		return m.checkUpdates(true), true
	case "U":
		return m.runPkg(packages.Op{Verb: "update", All: true}), true
	case "u":
		if ok && r.kind == "pkg" {
			return m.runPkg(packages.Op{Verb: "update", Source: m.pkg.list[r.pkg].Source}), true
		}
	case "x":
		if ok && r.kind == "pkg" {
			return m.askRemove(m.pkg.list[r.pkg]), true
		}
	case "l":
		if m.pkg.run != nil {
			m.pkg.logOpen = true
			m.openPkgLog()
		}
		return nil, true
	}
	return nil, false
}

const skillsInheritMark = 1

// togglePkgEntry flips one entry (or a whole kind) at one scope; reset=1 puts
// the entry back to "inherit".
func (m *Model) togglePkgEntry(r pkgRow, layer settings.Layer, reset int) tea.Cmd {
	if r.pkg >= len(m.pkg.list) {
		return nil
	}
	p := m.pkg.list[r.pkg]
	list := p.Extensions
	if r.what == "skills" {
		list = p.Skills
	}
	var edits []settings.Edit
	var err error
	var label string
	switch r.kind {
	case "all":
		on, _ := p.Count(r.what)
		want := on == 0 // all off: turn on; anything on: turn off
		edits, err = skills.PlanPackageAll(m.set.set, p.Identity, r.what, p.Items(r.what), layer, want)
		label = fmt.Sprintf("%s %s %s (%s)", shortID(p.Identity), r.what, map[bool]string{true: "on", false: "off"}[want], layer)
	default:
		if r.entry >= len(list) {
			return nil
		}
		e := list[r.entry]
		want := skills.Off
		if !e.Enabled {
			want = skills.On
		}
		if reset == int(skillsInheritMark) {
			want = skills.Inherit
		}
		edits, err = skills.PlanPackageItem(m.set.set, p.Identity, r.what, skills.Item{File: e.File, Base: p.Dir}, p.Items(r.what), layer, want)
		label = fmt.Sprintf("%s %s %s (%s)", shortID(p.Identity), e.Name, map[skills.Want]string{skills.On: "on", skills.Off: "off", skills.Inherit: "reset"}[want], layer)
	}
	if err != nil {
		return m.showToast("package: " + err.Error())
	}
	if len(edits) == 0 {
		return m.showToast("nothing to change at " + string(layer) + " scope")
	}
	return m.confirmEdits(saveJob{edits: edits, label: label, how: settings.ApplyReload})
}

func (m *Model) askInstall() tea.Cmd {
	if m.pkg.run != nil && !m.pkgFinished() {
		return m.showToast("a package command is still running: press l to watch it")
	}
	m.followUp = "setinput"
	m.set.input = func(text string) tea.Cmd {
		return m.runPkg(packages.Op{Verb: "install", Source: strings.TrimSpace(text), Local: m.scopeLayer() == settings.Project})
	}
	m.OpenDialog(dialog.Frame{
		Title: "Install a package (" + string(m.scopeLayer()) + ")", Input: true, Placeholder: "npm:@scope/name · git:github.com/u/r · /path/to/folder",
		Help: "enter install · esc cancel",
	})
	return nil
}

func (m *Model) askRemove(p packages.Pkg) tea.Cmd {
	layer := m.scopeLayer()
	if (layer == settings.User && !p.InUser) || (layer == settings.Project && !p.InProject) {
		return m.showToast(shortID(p.Identity) + " is not in the " + string(layer) + " settings: press s to switch scope")
	}
	m.chooseEnum("Remove "+shortID(p.Identity)+" from "+string(layer)+" settings?", "Cancel", []string{"Cancel", "Remove"}, func(c string) tea.Cmd {
		if c != "Remove" {
			return nil
		}
		return m.runPkg(packages.Op{Verb: "remove", Source: p.Source, Local: layer == settings.Project})
	})
	return nil
}

func (m *Model) pkgFinished() bool {
	if m.pkg.run == nil {
		return true
	}
	done, _ := m.pkg.run.Result()
	return done && m.pkg.status != "running"
}

func (m *Model) startPkgProcess(op packages.Op) (*packages.Run, error) {
	if m.pkgStart != nil {
		return m.pkgStart(op)
	}
	if op.Verb == "git" { // a skill's git checkout: git, with nothing that can ask for a password
		bin, err := gitBin()
		if err != nil {
			return nil, err
		}
		return packages.Start(bin, gitEnv(os.Environ()), m.cwd, op)
	}
	bin := m.piPath
	if bin == "" {
		var err error
		if bin, err = exec.LookPath("pi"); err != nil {
			return nil, fmt.Errorf("pi was not found on PATH")
		}
	}
	return packages.Start(bin, envWithoutBridge(os.Environ()), m.cwd, op)
}

// runPkg starts one package command in its own process and shows its output.
func (m *Model) runPkg(op packages.Op) tea.Cmd {
	if m.pkg.run != nil && !m.pkgFinished() {
		return m.showToast("a package command is still running: press l to watch it")
	}
	if op.Local && (m.set.set == nil || !m.set.set.ProjectTrusted()) {
		return m.showToast("project scope needs a trusted project: open plain `pi` there and trust it")
	}
	r, err := m.startPkgProcess(op)
	if err != nil {
		return m.showToast("package: " + err.Error())
	}
	m.pkg.run, m.pkg.log, m.pkg.status, m.pkg.logOpen = r, []string{"$ " + op.Label()}, "running", true
	m.openPkgLog()
	return waitPkg(r)
}

// waitPkg turns the next output line (or the end) into a message.
func waitPkg(r *packages.Run) tea.Cmd {
	return func() tea.Msg {
		l, ok := <-r.Lines
		if ok {
			return pkgLineMsg{run: r, line: l}
		}
		_, err := r.Result()
		return pkgDoneMsg{run: r, err: err}
	}
}

func (m *Model) openPkgLog() {
	if m.picker == "pkglog" {
		m.refreshPkgLog()
		return
	}
	m.picker = "pkglog"
	m.OpenDialog(dialog.Frame{Help: "↑↓ scroll · x stop · esc hide"})
	m.refreshPkgLog()
}

func (m *Model) refreshPkgLog() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "pkglog" || m.pkg.run == nil {
		return
	}
	top.Title = m.pkg.run.Op.Label() + " · " + m.pkg.status
	top.Items = nil
	for _, ln := range m.pkg.log {
		top.Items = append(top.Items, dialog.Item{Label: ln})
	}
	top.Cursor = max(len(top.Selectable())-1, 0) // follow the tail
}

func (m *Model) pkgLine(msg pkgLineMsg) tea.Cmd {
	if msg.run != m.pkg.run {
		return nil
	}
	m.pkg.log = append(m.pkg.log, strings.TrimRight(msg.line, "\r"))
	if len(m.pkg.log) > 2000 {
		m.pkg.log = m.pkg.log[len(m.pkg.log)-2000:]
	}
	m.refreshPkgLog()
	return waitPkg(msg.run)
}

// pkgDone ends a package command: success re-reads the settings (Pi wrote
// them) and offers Apply; failure keeps the log for reading.
func (m *Model) pkgDone(msg pkgDoneMsg) tea.Cmd {
	if msg.run != m.pkg.run {
		return nil
	}
	op := msg.run.Op
	if op.Self { // Pi's own update: Pi is started again whether it worked or not
		return m.piUpdateDone(msg)
	}
	if op.Verb == "git" { // a skill's checkout: success means different skills on disk, which Apply loads
		if msg.err != nil {
			m.pkg.status = "failed: " + msg.err.Error()
			m.refreshPkgLog()
			return m.showToast(op.Label() + " failed: see the log (l)")
		}
		m.pkg.status = "done"
		m.pkg.log = append(m.pkg.log, "", "done. Apply (a) to load the change.")
		m.refreshPkgLog()
		m.addPending("skill checkout updated", settings.ApplyReload)
		if m.set.open {
			m.refreshSettings()
		}
		return tea.Batch(m.showToast("the checkout was updated: Apply to load it"), m.loadSkills())
	}
	if msg.err != nil {
		m.pkg.status = "failed: " + msg.err.Error()
		m.refreshPkgLog()
		return m.showToast(op.Label() + " failed: see the log (l)")
	}
	m.pkg.status = "done"
	m.pkg.log = append(m.pkg.log, "", "done. Apply (a) to load the change.")
	m.refreshPkgLog()
	if m.set.open || m.agentDir != "" {
		m.set.set = settings.Load(m.agentDir, m.cwd)
	}
	m.addPending("package "+op.Verb+" "+shortID(op.Source), settings.ApplyReload)
	if m.set.open {
		m.refreshSettings()
	}
	// the installed versions changed: ask again for what was touched, past the cache
	var recheck tea.Cmd
	if op.Verb == "update" {
		m.reloadPackages()
		var touched []string
		for _, p := range m.pkg.list {
			if op.All || p.Source == op.Source {
				touched = append(touched, p.Identity)
			}
		}
		if len(touched) > 0 {
			recheck = m.checkUpdates(true, touched...)
		}
	}
	return tea.Batch(m.showToast(op.Label()+" finished: Apply to load it"), m.loadSkills(), recheck)
}

// closePkgLog hides the log; a running command keeps running.
func (m *Model) closePkgLog() {
	m.pkg.logOpen = false
	m.closeDialog()
	m.picker = m.settingsPicker()
	m.refreshSettings()
}
