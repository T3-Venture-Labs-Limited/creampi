package app

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/agents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// saveJob is a set of edits waiting for the user to confirm them.
type saveJob struct {
	edits  []settings.Edit
	label  string         // the pending-list label
	how    settings.Apply // how Pi picks the change up
	accept bool           // the user has seen the disk's current values
	after  func() tea.Cmd // runs after a successful save
	file   *fileSave      // an agent file edit instead of settings edits
	set    *settings.Set  // the settings the edits are for, when they are not the running profile's (another profile)
	note   string         // said at the top of the prompt
}

// confirmEdits shows the key-level preview of edits and asks before writing.
// Nothing is written until the user chooses Save.
func (m *Model) confirmEdits(job saveJob) tea.Cmd {
	set := m.set.set
	if job.set != nil {
		set = job.set
	}
	if set == nil {
		return nil
	}
	cs, err := set.Preview(job.edits)
	if err != nil {
		return m.showToast(saveError(err))
	}
	m.set.job = &job
	m.openSavePrompt("Save changes?", cs, job.note)
	return nil
}

func (m *Model) openSavePrompt(title string, cs []settings.Change, note string) {
	file := ""
	if len(cs) > 0 {
		file = cs[0].File
	}
	var lines []string
	if note != "" {
		lines = append(lines, note)
	}
	for _, c := range cs {
		lines = append(lines, string(c.Layer)+"  "+c.Key, "  - "+c.Old, "  + "+c.New)
	}
	if file != "" {
		lines = append(lines, "file: "+file)
	}
	if m.picker != "setsave" {
		m.picker = "setsave"
		m.OpenDialog(dialog.Frame{Help: "enter choose · esc back"})
	}
	top := m.dialogs.Top()
	top.Title, top.Items, top.Preview, top.Cursor = title, []dialog.Item{{Label: "Cancel"}, {Label: "Save"}}, lines, 0
}

func saveError(err error) string {
	var pe *settings.ParseError
	if errors.As(err, &pe) {
		return "can't save: " + pe.Error()
	}
	return "can't save: " + err.Error()
}

// backToSettings closes a prompt above the Settings screen.
func (m *Model) backToSettings() {
	m.closeDialog()
	m.picker = m.settingsPicker()
	m.set.job = nil
	m.refreshSettings()
}

// confirmSave runs the choice made in the preview dialog.
func (m *Model) confirmSave() tea.Cmd {
	top := m.dialogs.Top()
	job := m.set.job
	if top == nil || job == nil || top.Cursor != 1 {
		m.backToSettings()
		return nil
	}
	if job.file != nil {
		err := agents.WriteAgentFile(job.file.path, job.file.prev, job.file.next)
		m.backToSettings()
		if errors.Is(err, agents.ErrChangedOnDisk) {
			return m.showToast("the agent file changed on disk since you opened it: nothing was saved; open it again")
		}
		if err != nil {
			return m.showToast(saveError(err))
		}
		cmds := []tea.Cmd{m.showToast("saved: " + job.label)}
		if job.after != nil {
			cmds = append(cmds, job.after())
		}
		return tea.Batch(cmds...)
	}
	set := m.set.set
	if job.set != nil {
		set = job.set
	}
	err := set.Save(job.edits, settings.SaveOptions{Accept: job.accept})
	var ce *settings.ChangedOnDiskError
	if errors.As(err, &ce) {
		job.accept = true // the next Save is the answer to the second question
		m.openSavePrompt("Changed on disk — save anyway?", ce.Changes, "The file changed since you opened this screen. These are its current values.")
		return nil
	}
	if err != nil {
		m.backToSettings()
		return m.showToast(saveError(err))
	}
	m.backToSettings()
	if job.how == settings.ApplyReload || job.how == settings.ApplyRestart {
		m.addPending(job.label, job.how)
		m.refreshSettings()
	}
	cmds := []tea.Cmd{m.showToast("saved: " + job.label)}
	if job.after != nil {
		cmds = append(cmds, job.after())
		m.refreshSettings() // the hook may have changed what the rows show
	}
	return tea.Batch(cmds...)
}

// scopeLayer is where the Settings screen saves right now.
func (m *Model) scopeLayer() settings.Layer {
	if m.set.scope == settings.Project {
		return settings.Project
	}
	return settings.User
}

// chooseEnum asks the user to pick one of a few values, then calls pick.
func (m *Model) chooseEnum(title, current string, options []string, pick func(string) tea.Cmd) {
	m.set.enumPick = pick
	m.set.enumOpts = options
	m.picker = "setenum"
	f := dialog.Frame{Title: title, Help: "enter choose · esc back"}
	for i, o := range options {
		hint := ""
		if o == current {
			hint = "current"
			f.Cursor = i
		}
		f.Items = append(f.Items, dialog.Item{Label: o, Hint: hint})
	}
	m.OpenDialog(f)
}

func (m *Model) enumChosen() tea.Cmd {
	top := m.dialogs.Top()
	pick, opts := m.set.enumPick, m.set.enumOpts
	if top == nil || pick == nil || top.Cursor < 0 || top.Cursor >= len(opts) {
		m.backToSettings()
		return nil
	}
	choice := opts[top.Cursor]
	m.backToSettings()
	return pick(choice)
}

func joinLabel(parts ...string) string { return strings.Join(parts, " ") }
