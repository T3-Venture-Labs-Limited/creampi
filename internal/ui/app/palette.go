package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// palEntry is one row of the command palette.
type palEntry struct {
	label    string
	hint     string
	kind     string // action, command, skill, prompt
	action   string // what to do on enter
	command  string // slash name, without the slash
	needsArg bool
	desc     string   // what it does, shown under the list
	slash    string   // how it is typed, when it can be: every slash name, space separated
	names    []string // the slash names alone, without the slash, for the search
}

func localActions() []palEntry {
	var out []palEntry
	for _, c := range commandTable() {
		e := palEntry{label: c.label, hint: keyFor(c.keyID), desc: c.desc, kind: "action", action: c.action, names: c.slashes}
		if len(c.slashes) > 0 {
			e.command = c.slashes[0]
			var shown []string
			for _, n := range c.slashes {
				shown = append(shown, "/"+n)
			}
			e.slash = strings.Join(shown, " ")
		}
		out = append(out, e)
	}
	return out
}

// shadowNames are creampi-local command names. A Pi command with the same
// name is hidden so the local one is listed once (design D3).
func shadowNames() map[string]bool {
	out := map[string]bool{"model": true, "btw": true, "quit": true, "compact": true, "theme": true}
	for name := range localCommands { // every creampi command hides Pi's command of the same name
		out[name] = true
	}
	return out
}

// namesContain says whether any slash name holds the (lower-case) filter.
func namesContain(names []string, filter string) bool {
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), filter) {
			return true
		}
	}
	return false
}

// paletteEntries lists a tab's rows. A search looks in every tab, so a skill or
// prompt is found from the Commands tab and the other way round: the showing tab's
// matches come first, then the other tabs'. A row from another tab always has a
// hint (its kind, or "command" for an action with no key) so its origin shows.
func (m *Model) paletteEntries(tab int, filter string) []palEntry {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		return m.paletteTab(tab, "")
	}
	out := m.paletteTab(tab, filter)
	for t := 0; t < 3; t++ {
		if t == tab {
			continue
		}
		for _, e := range m.paletteTab(t, filter) {
			if e.hint == "" {
				e.hint = "command"
			}
			out = append(out, e)
		}
	}
	return out
}

func (m *Model) paletteTab(tab int, filter string) []palEntry {
	var out []palEntry
	keep := func(e palEntry) {
		if filter != "" && !strings.Contains(strings.ToLower(e.label), filter) && !strings.Contains(strings.ToLower(e.command), filter) && !namesContain(e.names, filter) {
			return
		}
		out = append(out, e)
	}
	switch tab {
	case 1:
		for _, c := range m.commands {
			if c.Source != "skill" {
				continue
			}
			keep(palEntry{label: strings.TrimPrefix(c.Name, "skill:"), hint: "skill", desc: c.Description, slash: "/" + c.Name, kind: "skill", action: "run", command: c.Name, needsArg: c.ArgumentHint != ""})
		}
	case 2:
		for _, c := range m.commands {
			if c.Source != "prompt" {
				continue
			}
			keep(palEntry{label: c.Name, hint: "prompt", desc: c.Description, slash: "/" + c.Name, kind: "prompt", action: "run", command: c.Name, needsArg: c.ArgumentHint != ""})
		}
	default:
		for _, e := range localActions() {
			keep(e)
		}
		seen := shadowNames()
		for _, c := range m.commands {
			if c.Source == "skill" || c.Source == "prompt" || seen[c.Name] {
				continue
			}
			seen[c.Name] = true
			keep(palEntry{label: c.Name, hint: c.Source, desc: c.Description, slash: "/" + c.Name, kind: "command", action: "run", command: c.Name, needsArg: c.ArgumentHint != ""})
		}
	}
	return out
}

func (m *Model) paletteFrame(filter string, tab, cursor int) dialog.Frame {
	entries := m.paletteEntries(tab, filter)
	f := dialog.Frame{
		Title: "Commands", Tabs: []string{"Commands", "Skills", "Prompts"}, Tab: tab,
		ShowFilter: true, Filter: filter, Rows: 14,
		Help: "j/k move  / search  tab  enter select  esc close",
	}
	if cursor >= 0 && cursor < len(entries) {
		if k := entries[cursor].kind; k == "skill" || k == "prompt" || k == "command" {
			f.Help = "j/k move  / search  tab  enter type  esc close"
		} else {
			f.Help = "j/k move  / search  tab  enter run  esc close"
		}
	}
	for _, e := range entries {
		f.Items = append(f.Items, dialog.Item{Label: e.label, Hint: e.hint})
	}
	if cursor >= 0 && cursor < len(entries) { // what the highlighted row does, and how to type it
		e := entries[cursor]
		line := e.desc
		if e.slash != "" {
			line = e.slash + " · " + line
		}
		if strings.TrimSpace(strings.Trim(line, " ·")) != "" {
			f.Preview = []string{line}
		}
	}
	return f
}

func (m *Model) openPalette() {
	m.palette = true
	m.followUp = ""
	m.OpenDialog(m.paletteFrame("", 0, 0))
}

func (m *Model) refreshPalette() {
	top := m.dialogs.Top()
	if top == nil || !m.palette {
		return
	}
	cur := top.Cursor
	next := m.paletteFrame(top.Filter, top.Tab, cur)
	top.Items, top.Preview, top.Help = next.Items, next.Preview, next.Help
	if cur >= len(top.Selectable()) {
		cur = 0
		again := m.paletteFrame(top.Filter, top.Tab, cur)
		top.Preview, top.Help = again.Preview, again.Help
	}
	top.Cursor = cur
}

func (m *Model) runPalette() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	entries := m.paletteEntries(top.Tab, top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(entries) {
		return nil
	}
	e := entries[top.Cursor]
	m.palette = false
	m.closeDialog()
	if e.kind == "skill" || e.kind == "prompt" || e.kind == "command" {
		// a skill, template or extension command usually wants more text after it
		// (/ponytail full): type it, never run it. A second Enter runs it, as in Pi.
		m.typeCommand(e.command)
		return nil
	}
	if e.needsArg {
		m.setFocus(keys.Editor)
		m.ed.SetValue("/" + strings.TrimPrefix(e.command, "/") + " ")
		return nil
	}
	return m.runAction(e.action, e.command, e.label)
}

// runAction runs a creampi action by its name: what the commands dialog does on Enter and
// what a slash command of the same meaning does (/sessions, /new, /model, ...). command is
// the slash name a "local" action runs; label is only used to say an action is not built.
func (m *Model) runAction(action, command, label string) tea.Cmd {
	switch action {
	case "compact":
		m.followUp = "compact"
		m.OpenDialog(dialog.Frame{Title: "Compact session", Input: true, Placeholder: "optional instructions", Help: "enter start · esc cancel"})
		return nil
	case "quit":
		return m.quit()
	case "toggle":
		return m.toggleLayout()
	case "copy":
		return m.copyLast()
	case "local":
		cmd, _ := m.runLocal(command, "")
		return cmd
	case "run":
		return m.call("command", map[string]any{"type": "prompt", "message": "/" + command})
	case "model":
		return m.loadModels()
	case "think":
		return m.loadLevels()
	case "theme":
		m.openThemePicker()
		return nil
	case "export":
		return m.doExport()
	case "info":
		return m.loadInfo()
	case "tree":
		return m.loadTree()
	case "openspec":
		return m.openOpenSpec("")
	case "settings":
		return m.openSettings(setSession)
	case "worktrees":
		return m.loadWorktrees(true)
	case "lens":
		return m.openLens()
	case "diff":
		return m.openDiff()
	case "usage":
		return m.openUsage()
	case "context":
		return m.openContext()
	case "notifications":
		return m.openNotifications()
	case "problems":
		return m.openProblems()
	case "updatepi":
		return m.updatePi()
	case "health":
		return m.openHealth()
	case "outline":
		return m.openOutline()
	case "history":
		return m.openPromptHist()
	case "annotate":
		return m.annotateTurn(m.list.LastTurn())
	case "fleet":
		return m.openFleet()
	case "btw":
		return m.openBtw("")
	case "spawn":
		return m.askSpawn()
	case "attach":
		return m.chooseAttach()
	case "takeover":
		return m.takeoverShell("")
	case "dismiss":
		return m.dismissShell("")
	case "new":
		return m.doNew()
	case "resume":
		return m.loadSessions()
	case "fork":
		return m.loadForks()
	case "clone":
		return m.doClone()
	case "rename":
		m.followUp = "rename"
		m.OpenDialog(dialog.Frame{Title: "Rename session", Input: true, Placeholder: "name", Help: "enter save · esc cancel"})
		return nil
	default:
		return m.showToast(label + " is not built yet")
	}
}

func (m *Model) runCompact(instructions string) tea.Cmd {
	m.followUp = ""
	m.closeDialog()
	cmd := map[string]any{"type": "compact"}
	if strings.TrimSpace(instructions) != "" {
		cmd["customInstructions"] = strings.TrimSpace(instructions)
	}
	return m.call("compact", cmd)
}

// typeCommand puts "/name " in the prompt, focuses it and sends nothing.
func (m *Model) typeCommand(name string) {
	m.setFocus(keys.Editor)
	m.ed.SetValue("/" + strings.TrimPrefix(name, "/") + " ")
	m.syncCompl() // the command's argument-hint, or its suggestions, show at once
}

// handOver is the space after a complete name in the dialog's filter: the dialog
// closes and the prompt gets "/name " to continue in. It reports whether it did.
func (m *Model) handOver() bool {
	top := m.dialogs.Top()
	if top == nil || !m.palette {
		return false
	}
	typed := strings.TrimSpace(top.Filter)
	if typed == "" || strings.ContainsAny(typed, " \t") {
		return false
	}
	for _, tab := range []int{top.Tab, 0, 1, 2} { // the tab showing first, then the others
		for _, e := range m.paletteEntries(tab, "") {
			if e.command == "" || e.kind == "action" && e.slash == "" {
				continue
			}
			if strings.EqualFold(typed, e.command) || strings.EqualFold(typed, strings.TrimPrefix(e.command, "skill:")) {
				m.palette = false
				m.closeDialog()
				m.typeCommand(e.command)
				return true
			}
			for _, n := range e.names { // another slash name of the same action: /sessions for Resume
				if strings.EqualFold(typed, n) {
					m.palette = false
					m.closeDialog()
					m.typeCommand(n)
					return true
				}
			}
		}
	}
	return false
}
