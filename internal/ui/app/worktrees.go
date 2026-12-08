package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/worktree"
)

// wtState is the worktree dialog's data; git runs in commands, never here.
type wtState struct {
	infos   []worktree.Info
	target  worktree.Info  // the worktree a confirm dialog asks about
	name    string         // a new worktree's name, between the two prompts
	pending *worktree.Info // a move waiting for the agent to go idle
}

type wtInfosMsg struct {
	infos []worktree.Info
	err   string
	open  bool // open the dialog when this arrives
}

type wtCreatedMsg struct {
	c   worktree.Created
	err error
}

type wtRemovedMsg struct {
	path string
	err  error
}

// worktreeLine is the sidebar's worktree line: shown only when the repository
// has more than one worktree.
func (m *Model) worktreeLine() string {
	if len(m.wtList) < 2 {
		return ""
	}
	i := worktree.CurrentIndex(m.wtList, m.cwd)
	if i < 0 {
		return ""
	}
	return fmt.Sprintf("%s · %d worktrees", filepath.Base(m.wtList[i].Path), len(m.wtList))
}

// loadWorktrees gathers git data for the dialog in the background.
func (m *Model) loadWorktrees(open bool) tea.Cmd {
	cwd := m.cwd
	return func() tea.Msg {
		infos, err := worktree.Gather(context.Background(), cwd)
		if err != nil {
			if err == worktree.ErrNotRepo {
				return wtInfosMsg{err: "not a git repository", open: open}
			}
			return wtInfosMsg{err: err.Error(), open: open}
		}
		return wtInfosMsg{infos: infos, open: open}
	}
}

func (m *Model) wtInfos(msg wtInfosMsg) tea.Cmd {
	if msg.err != "" {
		if msg.open {
			return m.showToast("worktrees: " + msg.err)
		}
		return nil
	}
	m.wt.infos = msg.infos
	if msg.open && m.picker != "worktrees" {
		m.picker, m.palette = "worktrees", false
		m.OpenDialog(m.wtFrame(""))
	}
	m.refreshWT()
	return nil
}

func (m *Model) mainWorktree() string {
	if len(m.wt.infos) > 0 {
		return m.wt.infos[0].Path
	}
	return m.cwd
}

func (m *Model) wtLabel(in worktree.Info) string {
	rel, err := filepath.Rel(m.mainWorktree(), in.Path)
	name := rel
	if err != nil || rel == "." {
		name = filepath.Base(in.Path)
	}
	branch := in.Branch
	switch {
	case in.Detached:
		branch = "(detached)"
	case in.Bare:
		branch = "(bare)"
	}
	return name + "  " + branch
}

func (m *Model) wtHint(in worktree.Info) string {
	var parts []string
	if in.Current {
		parts = append(parts, "●")
	}
	switch {
	case in.Prunable:
		parts = append(parts, "missing")
	case in.Err != "":
		parts = append(parts, "?")
	default:
		if in.Changed > 0 {
			parts = append(parts, fmt.Sprintf("%d changed", in.Changed))
		}
		if in.Ahead > 0 {
			parts = append(parts, fmt.Sprintf("↑%d", in.Ahead))
		}
		if in.Behind > 0 {
			parts = append(parts, fmt.Sprintf("↓%d", in.Behind))
		}
		if !in.LastCommit.IsZero() {
			parts = append(parts, pi.Age(in.LastCommit, m.now()))
		}
	}
	return strings.Join(parts, " ")
}

func (m *Model) wtRows(filter string) []worktree.Info {
	f := strings.ToLower(strings.TrimSpace(filter))
	var out []worktree.Info
	for _, in := range m.wt.infos {
		if f == "" || strings.Contains(strings.ToLower(m.wtLabel(in)), f) || strings.Contains(strings.ToLower(in.Path), f) {
			out = append(out, in)
		}
	}
	return out
}

func (m *Model) wtFrame(filter string) dialog.Frame {
	f := dialog.Frame{
		Title: "Worktrees", ShowFilter: true, Filter: filter,
		Help: "enter move here · n new · d remove · / search · esc",
	}
	for _, in := range m.wtRows(filter) {
		f.Items = append(f.Items, dialog.Item{Label: m.wtLabel(in), Hint: m.wtHint(in)})
	}
	return f
}

func (m *Model) wtPreview(in worktree.Info) []string {
	out := []string{in.Path}
	if in.Upstream != "" {
		out = append(out, "tracks "+in.Upstream)
	}
	if in.Locked {
		out = append(out, "locked")
	}
	if in.Prunable {
		out = append(out, "folder is gone: `git worktree prune` clears it")
	}
	if in.Err != "" {
		out = append(out, in.Err)
	}
	return out
}

func (m *Model) refreshWT() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "worktrees" {
		return
	}
	next := m.wtFrame(top.Filter)
	top.Items = next.Items
	if top.Cursor >= len(top.Selectable()) {
		top.Cursor = 0
	}
	top.Preview = nil
	if rows := m.wtRows(top.Filter); top.Cursor < len(rows) {
		top.Preview = m.wtPreview(rows[top.Cursor])
	}
}

func (m *Model) selectedWT() (worktree.Info, bool) {
	top := m.dialogs.Top()
	if top == nil {
		return worktree.Info{}, false
	}
	rows := m.wtRows(top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return worktree.Info{}, false
	}
	return rows[top.Cursor], true
}

// backToWT closes a prompt or confirm and returns to the worktree list.
func (m *Model) backToWT() {
	m.closeDialog()
	m.picker, m.followUp = "worktrees", ""
	m.refreshWT()
}

// wtKey handles the worktree dialog's own keys.
func (m *Model) wtKey(k string) (tea.Cmd, bool) {
	switch k {
	case "n":
		m.followUp = "wtname"
		m.OpenDialog(dialog.Frame{Title: "New worktree", Input: true, Placeholder: "name", Help: "enter next · esc cancel"})
		return nil, true
	case "d":
		return m.askRemoveWT(), true
	}
	return nil, false
}

// wtPrompt answers the two create prompts: the name, then the base.
func (m *Model) wtPrompt(text string) tea.Cmd {
	switch m.followUp {
	case "wtname":
		name := worktree.Sanitize(text)
		if name == "" {
			return m.showToast("a name with letters or digits is needed")
		}
		m.wt.name = name
		m.closeDialog()
		m.followUp = "wtbase"
		base := m.wtCfg.Base
		if base == "" {
			base = worktree.DefaultBaseFor(context.Background(), m.mainWorktree())
		}
		m.OpenDialog(dialog.Frame{
			Title: "Base for " + worktree.BranchName(m.wtCfg.BranchPrefix, name), Input: true, Text: base,
			Help: "enter create · esc cancel",
		})
		return nil
	case "wtbase":
		name, base, main, from, prefix := m.wt.name, strings.TrimSpace(text), m.mainWorktree(), m.cwd, m.wtCfg.BranchPrefix
		m.backToWT()
		return func() tea.Msg {
			c, err := worktree.Create(context.Background(), main, name, base, from, prefix)
			return wtCreatedMsg{c: c, err: err}
		}
	}
	return nil
}

func (m *Model) wtCreated(msg wtCreatedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast("worktree: " + msg.err.Error())
	}
	m.wt.target = worktree.Info{Worktree: worktree.Worktree{Path: msg.c.Path, Branch: msg.c.Branch}}
	if m.picker == "worktrees" { // offer to move the session there
		m.picker = "wtmove"
		m.OpenDialog(dialog.Frame{
			Title:   "Move this session there?",
			Items:   []dialog.Item{{Label: "Stay here"}, {Label: "Move session to " + msg.c.Name}},
			Preview: []string{msg.c.Path, "on " + msg.c.Branch},
			Help:    "enter choose · esc stay",
		})
	}
	return tea.Batch(m.loadWorktrees(false), m.showToast("created "+msg.c.Branch))
}

func (m *Model) askRemoveWT() tea.Cmd {
	in, ok := m.selectedWT()
	if !ok {
		return nil
	}
	if why := worktree.CanRemove(in); why != "" {
		return m.showToast("can't remove: " + why)
	}
	m.wt.target = in
	m.picker = "wtdel"
	m.OpenDialog(dialog.Frame{
		Title:   "Remove worktree?",
		Items:   []dialog.Item{{Label: "Cancel"}, {Label: "Remove worktree"}},
		Preview: []string{m.wtLabel(in), in.Path},
		Help:    "enter choose · esc back",
	})
	return nil
}

func (m *Model) confirmRemoveWT() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 {
		m.backToWT()
		return nil
	}
	in, main := m.wt.target, m.mainWorktree()
	m.backToWT()
	return func() tea.Msg {
		return wtRemovedMsg{path: in.Path, err: worktree.Remove(context.Background(), main, in)}
	}
}

func (m *Model) wtRemoved(msg wtRemovedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast("worktree: " + msg.err.Error())
	}
	return tea.Batch(m.loadWorktrees(false), m.showToast("removed "+filepath.Base(msg.path)))
}

type wtMovedMsg struct {
	target string
	err    error
}

// backgroundRuns names runs that keep working in the old folder after a move:
// shell sessions (they keep their own folder). Subagent runs are not listed yet.
func (m *Model) backgroundRuns() []string {
	var out []string
	for _, i := range m.shellsRunning() {
		out = append(out, "shell "+i.Name)
	}
	return out
}

// wtMove checks a move and either starts it or asks first (spec: move session
// into a worktree). The checks happen here so a refused move changes nothing.
func (m *Model) wtMove(in worktree.Info) tea.Cmd {
	switch {
	case in.Current:
		return m.showToast("already in " + filepath.Base(in.Path))
	case in.Prunable:
		return m.showToast("that worktree's folder is gone")
	case m.be == nil || !m.be.CanMove():
		return m.showToast("moving a session needs the creampi extension")
	}
	if ok, why := worktree.CanMoveTo(m.agentDir, m.mainWorktree(), in.Path); !ok {
		return m.showToast(why)
	}
	var warn []string
	for _, cur := range m.wt.infos {
		if cur.Current && cur.Changed > 0 {
			warn = append(warn, fmt.Sprintf("%d uncommitted file%s stay in %s", cur.Changed, plural(cur.Changed), filepath.Base(cur.Path)))
		}
	}
	if runs := m.backgroundRuns(); len(runs) > 0 {
		warn = append(warn, "still running in the old folder: "+strings.Join(runs, ", "))
	}
	m.wt.target = in
	if len(warn) == 0 {
		return m.startMove(in)
	}
	m.picker = "wtwarn"
	m.OpenDialog(dialog.Frame{
		Title:   "Move anyway?",
		Items:   []dialog.Item{{Label: "Cancel"}, {Label: "Move to " + filepath.Base(in.Path)}},
		Preview: warn,
		Help:    "enter choose · esc back",
	})
	return nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (m *Model) confirmWarnWT() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 {
		m.backToWT()
		return nil
	}
	return m.startMove(m.wt.target)
}

// startMove closes the worktree dialogs and runs the move at once, or as soon
// as the agent is idle (the extension waits for idle too, but creampi's 15 s
// confirmation clock must not run while a turn is still going).
func (m *Model) startMove(in worktree.Info) tea.Cmd {
	m.closeWT()
	if m.working {
		m.wt.pending = &in
		return m.showToast("moving to " + filepath.Base(in.Path) + " when the agent finishes")
	}
	return m.runMove(in.Path)
}

func (m *Model) runMove(target string) tea.Cmd {
	be := m.be
	m.wt.pending = nil
	return tea.Batch(m.showToast("moving to "+filepath.Base(target)+"…"), func() tea.Msg {
		return wtMovedMsg{target: target, err: be.MoveSession(context.Background(), target)}
	})
}

// movePending starts a move that was waiting for the agent to finish.
func (m *Model) movePending() tea.Cmd {
	if m.wt.pending == nil || m.working {
		return nil
	}
	return m.runMove(m.wt.pending.Path)
}

// wtMoved follows the session into the new folder, or reports why it stayed.
func (m *Model) wtMoved(msg wtMovedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast("move failed, staying in " + filepath.Base(m.cwd) + ": " + msg.err.Error())
	}
	return tea.Batch(m.afterSessionChange("move", nil, ""), m.lookupBranch(), m.osKick(), m.showToast("moved to "+filepath.Base(msg.target)))
}

func (m *Model) closeWT() {
	for m.dialogs.Len() > 0 {
		m.closeDialog()
	}
	m.picker, m.followUp = "", ""
}

func (m *Model) confirmMoveWT() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 {
		m.backToWT()
		return nil
	}
	// the new worktree is not in the loaded list yet: look it up by path
	for _, in := range m.wt.infos {
		if in.Path == m.wt.target.Path {
			return m.wtMove(in)
		}
	}
	return m.wtMove(m.wt.target)
}
