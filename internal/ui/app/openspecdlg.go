package app

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// osGroupsMsg carries a change's tasks.md groups, read off the UI goroutine.
type osGroupsMsg struct {
	name   string
	groups []openspec.Group
}

const maxPreviewGroups = 6

// verifyAvailable reports whether an OpenSpec verify skill is installed.
func (m *Model) verifyAvailable() bool {
	for _, c := range m.commands {
		if c.Source == "skill" && strings.Contains(c.Name, "openspec-verify") {
			return true
		}
	}
	return false
}

// openOpenSpec opens the change dialog with the cursor on change sel (or the
// first one). It does nothing but tell the user when this folder has no
// OpenSpec.
func (m *Model) openOpenSpec(sel string) tea.Cmd {
	s := m.os.snap
	if !s.Shown() || s.Missing {
		msg := "no OpenSpec in this folder"
		if s.Shown() {
			msg = "openspec CLI not found"
		}
		return m.showToast(msg)
	}
	m.palette = false
	m.picker = "openspec"
	m.os.groups, m.os.asked = map[string][]openspec.Group{}, map[string]bool{}
	f := m.osFrame()
	for i, c := range s.Changes {
		if c.Name == sel {
			f.Cursor = i
		}
	}
	m.OpenDialog(f)
	return m.refreshOS()
}

func (m *Model) osHelp() string {
	h := "a apply · e explore · c archive · p propose"
	if m.verifyAvailable() {
		h += " · v verify"
	}
	return h + " · esc"
}

// osFrame builds the dialog from the current snapshot and group cache.
func (m *Model) osFrame() dialog.Frame {
	f := dialog.Frame{Title: "OpenSpec", Help: m.osHelp()}
	s := m.os.snap
	if s == nil {
		return f
	}
	for _, c := range s.Changes {
		f.Items = append(f.Items, dialog.Item{Label: changeIcon(c) + " " + c.Name, Hint: tasksText(c)})
	}
	if len(s.Changes) == 0 {
		f.Preview = []string{"no active changes · p proposes one"}
	}
	return f
}

// selectedChange is the change under the cursor.
func (m *Model) selectedChange() (openspec.Change, bool) {
	top := m.dialogs.Top()
	if top == nil || m.os.snap == nil || top.Cursor < 0 || top.Cursor >= len(m.os.snap.Changes) {
		return openspec.Change{}, false
	}
	return m.os.snap.Changes[top.Cursor], true
}

// refreshOS rebuilds the items and preview after any key or new data, and asks
// for the selected change's task groups once.
func (m *Model) refreshOS() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || m.picker != "openspec" {
		return nil
	}
	next := m.osFrame()
	top.Items, top.Help = next.Items, next.Help
	top.Preview = next.Preview
	c, ok := m.selectedChange()
	if !ok {
		return nil
	}
	top.Preview = m.osPreview(c)
	if m.os.asked[c.Name] {
		return nil
	}
	m.os.asked[c.Name] = true
	root := c.ChangeRoot
	if root == "" {
		root = filepath.Join(m.os.snap.Root, "openspec", "changes", c.Name)
	}
	name := c.Name
	return func() tea.Msg { return osGroupsMsg{name: name, groups: openspec.LoadGroups(root)} }
}

func (m *Model) osPreview(c openspec.Change) []string {
	head := c.Name
	if c.Schema != "" {
		head += " · " + c.Schema
	}
	if c.Status != "" {
		head += " · " + c.Status
	}
	out := []string{head}
	if m.os.snap != nil && m.os.snap.Stale {
		out = append(out, "stale: "+m.os.snap.Err)
	}
	if c.Err != "" {
		out = append(out, "status failed: "+c.Err)
	}
	var arts []string
	for _, a := range c.Artifacts {
		arts = append(arts, artifactIcon(a.Status)+" "+a.ID)
	}
	if len(arts) > 0 {
		out = append(out, strings.Join(arts, "  "))
	}
	groups, loaded := m.os.groups[c.Name]
	switch {
	case !loaded:
		out = append(out, "reading tasks…")
	case len(groups) == 0:
		out = append(out, "no task groups")
	default:
		for i, g := range groups {
			if i == maxPreviewGroups {
				out = append(out, fmt.Sprintf("… %d more groups", len(groups)-i))
				break
			}
			title := g.Title
			if title == "" {
				title = "(ungrouped)"
			}
			out = append(out, fmt.Sprintf("%s  %d/%d", title, g.Done, g.Total))
		}
	}
	return out
}

func (m *Model) osGroups(msg osGroupsMsg) tea.Cmd {
	if m.os.groups == nil {
		return nil
	}
	m.os.groups[msg.name] = msg.groups
	return m.refreshOS()
}

// osKey handles the dialog's action letters. ok is false for other keys.
func (m *Model) osKey(k string) (tea.Cmd, bool) {
	switch k {
	case "a", "e", "c", "p", "v":
		return m.osAction(map[string]string{"a": "apply", "e": "explore", "c": "archive", "p": "propose", "v": "verify"}[k]), true
	}
	return nil, false
}

// osAction puts the matching command in the editor for the user to send or
// edit, and closes the dialog. Propose names no change.
func (m *Model) osAction(kind string) tea.Cmd {
	var text string
	switch kind {
	case "propose":
		text = "/opsx-propose "
	default:
		c, ok := m.selectedChange()
		if !ok {
			return m.showToast("no change selected")
		}
		if kind == "verify" && !m.verifyAvailable() {
			return m.showToast("no OpenSpec verify skill installed")
		}
		text = "/opsx-" + kind + " " + c.Name
	}
	m.picker = ""
	m.closeDialog()
	m.setFocus(keys.Editor)
	m.ed.SetValue(text)
	return nil
}
