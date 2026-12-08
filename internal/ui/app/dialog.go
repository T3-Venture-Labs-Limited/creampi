package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// OpenDialog pushes a dialog and remembers focus and the draft, so closing it
// puts both back. Later tasks use this for the palette, pickers and extension
// requests.
func (m *Model) OpenDialog(f dialog.Frame) {
	m.dialogs.Open(f, m.focus, m.ed.Value())
	m.focus = keys.Dialog
}

// closeDialog pops the top dialog and restores the focus and draft it covered.
func (m *Model) closeDialog() {
	focus, text, ok := m.dialogs.Close()
	if !ok {
		return
	}
	m.ed.SetValue(text)
	if m.dialogs.Len() > 0 {
		m.focus = keys.Dialog
		return
	}
	m.setFocus(focus)
}

func (m *Model) dialogKey(k string) (tea.Model, tea.Cmd) {
	top := m.dialogs.Top()
	if top == nil {
		return m, nil
	}
	if m.picker == "prompthist" { // a search that is over in one key, as in a shell: esc leaves, ctrl+r goes to the next match
		switch k {
		case "esc":
			m.picker = ""
			m.ph.gen++
			m.closeDialog()
			return m, nil
		case "ctrl+r":
			top.Move(1)
			return m.dialogKeyTail(k)
		}
	}
	if top.ShowFilter && !top.Input {
		if top.Searching && k == "enter" {
			top.Searching = false // choosing ends the search: a dialog that stays open is idle when it is back
		}
		if top.Searching { // typed text goes into the search; Enter, tab and the rest are the dialog's
			if (k == "space" || k == " ") && m.handOver() {
				return m, nil
			}
			was := top.Filter
			if top.SearchKey(k) {
				if top.Filter != was { // the filter changed: the first match is the highlighted row
					top.Cursor = 0
				}
				return m.dialogKeyTail(k)
			}
		} else if k == "/" {
			top.StartSearch()
			return m.dialogKeyTail(k)
		} else if k == "esc" && top.Filter != "" { // a kept filter goes first, then the dialog closes
			top.Filter = ""
			return m.dialogKeyTail("filter") // not "esc": the list is filtered again
		}
	}
	if !top.Input && m.pagingKey(k, top) {
		return m.dialogKeyTail(k)
	}
	switch k {
	case "esc":
		if m.extCur != nil {
			return m, m.cancelExt()
		}
		if m.picker == "sessdel" || m.picker == "sessdelperm" || m.picker == "sessfork" { // back to the manager
			m.backToSessions()
			return m, nil
		}
		if m.followUp == "renamefile" {
			m.followUp = ""
			m.backToSessions()
			return m, nil
		}
		if m.followUp == "fleetsteer" || m.picker == "fleetconfirm" {
			m.backToFleet()
			return m, nil
		}
		if m.picker == "fleet" {
			m.closeFleet()
			m.picker = ""
			m.closeDialog()
			return m, nil
		}
		if m.followUp == "wtname" || m.followUp == "wtbase" || m.picker == "wtdel" || m.picker == "wtmove" || m.picker == "wtwarn" {
			m.backToWT()
			return m, nil
		}
		if m.picker == "worktrees" {
			m.closeWT()
			return m, nil
		}
		m.palette = false
		if m.picker == "aninput" || m.picker == "anenum" || m.picker == "anqueue" { // back to the window, not out of it
			m.backToAnnotate()
			return m, nil
		}
		if m.picker == "pkglog" {
			m.closePkgLog()
			return m, nil
		}
		if m.picker == "setview" && len(m.mem.hits) > 0 && m.dialogs.Len() > 2 {
			m.closeDialog() // from a file opened at a search hit back to the hits
			m.picker = "memsearch"
			return m, nil
		}
		if m.picker == "memsearch" {
			m.mem.hits = nil
			m.backToSettings()
			return m, nil
		}
		if m.picker == "settings" && m.set.tab == setAgents && m.agentsBack() {
			return m, nil
		}
		if m.picker == "settings" && m.pkg.open != "" { // back from a package's entries to the list
			m.pkg.open = ""
			m.dialogs.Top().Cursor = 0
			m.refreshSettings()
			return m, nil
		}
		if m.picker == "setsave" || m.picker == "setenum" || m.picker == "setview" || m.picker == "skillcopy" || m.picker == "skillgit" || m.followUp == "setpattern" || m.followUp == "setinput" {
			m.followUp = ""
			m.skillCopy, m.skillGit = nil, nil
			m.backToSettings()
			return m, nil
		}
		if m.picker == "piupdate" { // declined: nothing runs, Pi keeps running
			m.picker = ""
			m.closeDialog()
			return m, nil
		}
		if m.picker == "model" && m.modelPickFor != "" {
			m.modelPickFor = ""
			m.backToSettings()
			return m, nil
		}
		if m.picker == "applywait" {
			m.picker = m.settingsPicker()
			m.closeDialog()
			return m, nil
		}
		if m.picker == "settings" {
			m.closeSettings()
		}
		if m.picker == "lensrun" || m.picker == "lensreport" {
			m.lensCap = nil // stop capturing; later notifies are toasts again
		}
		m.closeSessions()
		m.picker = ""
		m.followUp = ""
		m.closeDialog()
		return m, nil
	case "enter":
		if m.extCur != nil {
			return m, m.acceptExt()
		}
		if m.followUp == "setinput" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			do := m.set.input
			m.followUp, m.set.input = "", nil
			m.closeDialog()
			m.picker = m.settingsPicker()
			m.refreshSettings()
			if do == nil || strings.TrimSpace(text) == "" {
				return m, nil
			}
			return m, do(text)
		}
		if m.followUp == "setpattern" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			return m, m.savePattern(text)
		}
		if m.followUp == "fleetsteer" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			return m, m.steerFleet(text)
		}
		if m.followUp == "wtname" || m.followUp == "wtbase" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			return m, m.wtPrompt(text)
		}
		if m.followUp == "renamefile" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			m.followUp = ""
			m.backToSessions()
			return m, m.doRenameFile(text)
		}
		if m.followUp == "compact" || m.followUp == "rename" {
			text := ""
			if top := m.dialogs.Top(); top != nil {
				text = top.Text
			}
			kind := m.followUp
			m.followUp = ""
			m.closeDialog()
			if kind == "rename" {
				return m, m.doRename(text)
			}
			return m, m.runCompact(text)
		}
		if m.picker == "openlist" {
			return m, m.openListAccept()
		}
		if m.picker == "context" {
			return m, m.contextAccept()
		}
		if m.picker == "problems" {
			return m, m.problemsAccept()
		}
		if m.picker == "notifications" {
			cmd, _ := m.notificationsKey("enter")
			return m, cmd
		}
		if m.picker == "outline" {
			return m, m.outlineAccept()
		}
		if m.picker == "prompthist" {
			return m, m.promptHistAccept()
		}
		if m.picker == "annotate" {
			return m, m.annotateEnter()
		}
		if m.picker == "anenum" {
			return m, m.annotateEnumChosen()
		}
		if m.picker == "aninput" {
			return m, m.annotateInputDone()
		}
		if m.picker == "anqueue" {
			return m, m.annotateQueueChosen()
		}
		if m.picker == "piupdate" {
			return m, m.piUpdateChosen()
		}
		if m.picker == "health" {
			return m, m.healthEnter()
		}
		if m.picker == "skillcopy" {
			return m, m.copyChosen()
		}
		if m.picker == "skillgit" {
			return m, m.gitChosen()
		}
		if m.palette {
			return m, m.runPalette()
		}
		if m.picker == "openspec" {
			return m, m.osAction("apply")
		}
		if m.picker == "lens" {
			return m, m.runLens()
		}
		if m.picker == "lensreport" {
			return m, nil
		}
		if m.picker == "worktrees" {
			if in, ok := m.selectedWT(); ok {
				return m, m.wtMove(in)
			}
			return m, nil
		}
		if m.picker == "wtdel" {
			return m, m.confirmRemoveWT()
		}
		if m.picker == "applywait" {
			return m, m.applyChoice()
		}
		if m.picker == "settings" {
			if cmd, ok := m.settingsKey("enter"); ok {
				return m, cmd
			}
			return m, nil
		}
		if m.picker == "loginfb" {
			return m, m.loginFallbackChoice()
		}
		if m.picker == "plainpi" {
			return m, m.plainPiChoice()
		}
		if m.picker == "memsearch" {
			return m, m.memoryHitOpened()
		}
		if m.picker == "setsave" {
			return m, m.confirmSave()
		}
		if m.picker == "setenum" {
			return m, m.enumChosen()
		}
		if m.picker == "fleetconfirm" {
			return m, m.confirmFleet()
		}
		if m.picker == "secrets" {
			return m, m.openSecretsFile()
		}
		if m.picker == "fleet" {
			if r, ok := m.selectedFleet(); ok {
				return m, m.openInspector(r)
			}
			return m, nil
		}
		if m.picker == "wtmove" {
			return m, m.confirmMoveWT()
		}
		if m.picker == "wtwarn" {
			return m, m.confirmWarnWT()
		}
		if m.picker == "sessfork" {
			return m, m.confirmFork()
		}
		if m.picker == "sessdel" {
			return m, m.confirmDelete(false)
		}
		if m.picker == "sessdelperm" {
			return m, m.confirmDelete(true)
		}
		if m.picker == "model" {
			return m, m.chooseModel()
		}
		if m.picker == "think" {
			return m, m.chooseLevel()
		}
		if m.picker == "sessions" {
			return m, m.resumeSelected()
		}
		if m.picker == "fork" {
			return m, m.forkSelected()
		}
		if m.picker == "theme" {
			return m, m.chooseTheme()
		}
		if m.picker == "imgwarn" {
			return m, m.imgWarnChoice()
		}
		if m.picker == "export" {
			return m, m.copyExportPath()
		}
		if m.picker == "info" {
			m.picker = ""
			m.closeDialog()
			return m, nil
		}
		if m.picker == "tree" {
			return m, m.treeEnter()
		}
		if m.picker == "treesum" {
			return m, m.treeNavigate()
		}
	case "up":
		top.Move(-1)
	case "down":
		top.Move(1)
	case "tab", "right":
		top.SetTab(top.Tab + 1)
	case "shift+tab", "left":
		top.SetTab(top.Tab - 1)
	case "k", "j", "l", "h":
		// vim keys move in every list; only a text field takes them as letters, and a
		// search takes them only while it is active (handled above)
		if top.Input {
			top.Text += k
			break
		}
		switch k {
		case "k":
			top.Move(-1)
		case "j":
			top.Move(1)
		case "l":
			top.SetTab(top.Tab + 1)
		case "h":
			top.SetTab(top.Tab - 1)
		}
	case "ctrl+j":
		if top.Input && top.Multiline {
			top.Text += "\n"
		}
	case "backspace":
		if top.Input && top.Text != "" {
			r := []rune(top.Text)
			top.Text = string(r[:len(r)-1])
		} else if top.ShowFilter && top.Filter != "" {
			r := []rune(top.Filter)
			top.Filter = string(r[:len(r)-1])
		}
	default:
		if m.picker == "openspec" {
			if cmd, ok := m.osKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "sessions" && !top.Input { // its letters are commands only where no text field is typed into
			if cmd, ok := m.sessKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "notifications" {
			if cmd, ok := m.notificationsKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "lensreport" && k == "y" {
			return m, m.copyLensReport()
		}
		if m.picker == "secrets" && !top.Input {
			if cmd, ok := m.secretsKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "fleet" {
			if cmd, ok := m.fleetKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "pkglog" && k == "x" && m.pkg.run != nil {
			m.pkg.run.Stop()
			return m, nil
		}
		if m.picker == "settings" && !top.Input { // a text field on top owns the letters
			if cmd, ok := m.settingsKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "annotate" && !top.Searching && !top.Input {
			if cmd, ok := m.annotateKey(k); ok {
				return m, cmd
			}
		}
		if m.picker == "outline" && k == "n" && !top.Searching && !top.Input {
			m.toggleOutlineNotes()
			return m, nil
		}
		if m.picker == "model" && k == "a" && !top.Searching && !top.Input {
			m.modelShowAll = !m.modelShowAll // the providers the picker keeps out of the way
			m.refreshPicker()
			return m, nil
		}
		if m.picker == "worktrees" && !top.Input {
			if cmd, ok := m.wtKey(k); ok {
				return m, cmd
			}
		}
		if k == "f" && m.picker == "tree" { // the only dialog where f is a command, not text
			if row, ok := m.selectedTreeRow(); ok && row.Kind == "user" {
				return m, m.treeFork(row)
			}
			return m, m.showToast("fork starts from a user message")
		}
		text := k
		if k == "space" { // Bubble Tea names the space key; the field wants the character
			text = " "
		}
		if top.Input && len([]rune(text)) == 1 {
			top.Text += text
		}
	}
	return m.dialogKeyTail(k)
}

// pagingKey moves the highlight to the first or last row (g, G) or by half a page
// (ctrl+d, ctrl+u) in a list dialog. It reports whether it handled the key.
func (m *Model) pagingKey(k string, top *dialog.Frame) bool {
	switch k {
	case "g":
		top.First()
	case "G":
		top.Last()
	case "ctrl+d", "ctrl+u":
		top.Half(map[string]int{"ctrl+d": 1, "ctrl+u": -1}[k])
	default:
		return false
	}
	return true
}

// dialogKeyTail is what every dialog key ends with: the window that shows details for the
// highlighted row or is filtered by the search brings them up to date.
func (m *Model) dialogKeyTail(k string) (tea.Model, tea.Cmd) {
	top := m.dialogs.Top()
	if top == nil {
		return m, nil
	}
	if m.palette && k != "enter" && k != "esc" {
		m.refreshPalette()
	}
	if m.picker == "model" && k != "enter" && k != "esc" {
		m.refreshPicker()
	}
	if m.picker == "sessions" && k != "enter" && k != "esc" {
		return m, m.refreshSessions()
	}
	if m.picker == "worktrees" && k != "enter" && k != "esc" {
		m.refreshWT()
	}
	if m.picker == "problems" && k != "enter" && k != "esc" {
		m.refreshProblems()
	}
	if m.picker == "notifications" && k != "enter" && k != "esc" {
		m.refreshNotifications()
	}
	if m.picker == "outline" && k != "enter" && k != "esc" {
		m.refreshOutline()
	}
	if m.picker == "prompthist" && k != "enter" && k != "esc" {
		m.refreshPromptHist()
	}
	if m.picker == "health" && k != "enter" && k != "esc" {
		m.refreshHealth()
	}
	if m.picker == "fleet" && k != "enter" && k != "esc" {
		return m, m.fleetMoved()
	}
	if m.picker == "settings" && k != "esc" {
		m.refreshSettings()
	}
	if m.followUp == "setpattern" {
		m.patternTyped()
	}
	if m.picker == "openspec" && k != "enter" && k != "esc" {
		return m, m.refreshOS()
	}
	return m, nil
}
