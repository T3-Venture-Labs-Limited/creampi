package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// builtinTools are Pi's own tools; everything else a bridge reports comes from
// an extension or an MCP server.
var builtinTools = map[string]bool{"read": true, "bash": true, "powershell": true, "edit": true, "write": true, "grep": true, "find": true, "ls": true}

// toolGroup names the group a tool is listed under.
func toolGroup(t ToolInfo) string {
	switch {
	case builtinTools[t.Name]:
		return "Built-in"
	case t.Namespace != "":
		return "From " + t.Namespace
	}
	return "From extensions"
}

func (m *Model) toolRowsList() []ToolInfo {
	infos := append([]ToolInfo(nil), m.mcp.inv.ToolInfo...)
	if len(infos) == 0 { // an older bridge: names only
		for _, n := range m.mcp.inv.Tools {
			infos = append(infos, ToolInfo{Name: n})
		}
	}
	rank := func(t ToolInfo) int {
		if builtinTools[t.Name] {
			return 0
		}
		return 1
	}
	sort.SliceStable(infos, func(i, j int) bool {
		if ri, rj := rank(infos[i]), rank(infos[j]); ri != rj {
			return ri < rj
		}
		if gi, gj := toolGroup(infos[i]), toolGroup(infos[j]); gi != gj {
			return gi < gj
		}
		return infos[i].Name < infos[j].Name
	})
	return infos
}

func (m *Model) toolsBody() tabBody {
	m.set.rows = nil
	m.set.toolRows = nil
	if !m.mcp.haveInv {
		return tabBody{Items: []dialog.Item{{Label: "asking Pi which tools exist…", Header: true}}}
	}
	sel := m.set.set.Tools()
	chosen := map[string]bool{}
	for _, t := range sel.Tools {
		chosen[t] = true
	}
	var items []dialog.Item
	group := ""
	for _, t := range m.toolRowsList() {
		if g := toolGroup(t); g != group {
			group = g
			items = append(items, dialog.Item{Label: g, Header: true})
		}
		mark := "○"
		if t.Active {
			mark = "●"
		}
		hint := "off"
		if t.Active {
			hint = "on"
		}
		if t.Active != chosen[t.Name] { // what is running differs from what the settings say
			switch {
			case chosen[t.Name]:
				hint += " · settings: on (Apply)"
			case t.Active:
				hint += " · on by an extension or MCP server"
			default:
				hint += " · settings: off (Apply)"
			}
		}
		items = append(items, dialog.Item{Label: mark + " " + t.Name, Hint: hint})
		m.set.toolRows = append(m.set.toolRows, t)
		m.set.rows = append(m.set.rows, setRow{kind: "tool"})
	}
	if len(items) == 0 {
		items = []dialog.Item{{Label: "Pi reported no tools", Header: true}}
	}
	return tabBody{Items: items, Preview: m.toolPreview(sel), Help: "enter on/off at the scope · o this session only · r reset · u user · p project"}
}

func (m *Model) currentTool() (ToolInfo, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.set.toolRows) {
		return ToolInfo{}, false
	}
	return m.set.toolRows[top.Cursor], true
}

func (m *Model) toolPreview(sel settings.ToolSelection) []string {
	t, ok := m.currentTool()
	if !ok {
		return []string{"The model is told about the tools that are on.", "", "Turning a tool on is picked up by Apply. Turning one off needs Pi to restart on this session, which Apply does."}
	}
	out := []string{t.Name, ""}
	if t.Description != "" {
		out = append(out, t.Description, "")
	}
	state := "off"
	if t.Active {
		state = "on"
	}
	out = append(out, "now: "+state, "defaultTools says: "+sourceTag(sel.Source))
	if t.Exposure != "" {
		out = append(out, "exposure: "+t.Exposure)
	}
	if sel.Replaced {
		out = append(out, "", "a project list replaces the user's selection")
	}
	return out
}

func (m *Model) toolsKey(k string) (tea.Cmd, bool) {
	t, ok := m.currentTool()
	if !ok {
		return nil, k == "enter"
	}
	switch k {
	case "enter", "space":
		return m.editTool(t, m.scopeLayer(), -1), true
	case "u":
		return m.editTool(t, settings.User, -1), true
	case "p":
		return m.editTool(t, settings.Project, -1), true
	case "r":
		return m.editTool(t, m.scopeLayer(), settings.ToolInherit), true
	case "o":
		return m.sessionTool(t), true
	}
	return nil, false
}

// editTool turns a tool on or off at one scope (want < 0 means "the opposite of
// what it is now") and asks before writing. Turning off needs a restart of Pi.
func (m *Model) editTool(t ToolInfo, layer settings.Layer, want settings.ToolWant) tea.Cmd {
	if layer == settings.Project && !m.set.set.ProjectTrusted() {
		return m.showToast("project scope needs a trusted project: open plain `pi` there and trust it")
	}
	chosen := false
	for _, n := range m.set.set.Tools().Tools {
		if n == t.Name {
			chosen = true
		}
	}
	if want < 0 {
		want = settings.ToolOn
		if chosen || t.Active {
			want = settings.ToolOff
		}
	}
	edits, err := settings.PlanTool(m.set.set, layer, t.Name, want)
	if err != nil {
		return m.showToast("tool: " + err.Error())
	}
	if len(edits) == 0 {
		return m.showToast(fmt.Sprintf("%s: nothing to change at %s scope", t.Name, layer))
	}
	how, what := settings.ApplyReload, "on"
	if want == settings.ToolOff {
		how, what = settings.ApplyRestart, "off"
	}
	if want == settings.ToolInherit {
		how, what = settings.ApplyRestart, "reset" // a reset may remove a tool
	}
	if want != settings.ToolInherit && m.be.CanSetTools() {
		how = settings.ApplyLive // the running session is changed at once (below): no Apply to wait for
	}
	return m.confirmEdits(saveJob{
		edits: edits, label: "tool " + t.Name + " " + strings.TrimSpace(what) + " (" + string(layer) + ")", how: how,
		// defaultTools is read when a session STARTS and a resumed session keeps the tools
		// it had, so the running session is changed too, through the bridge
		after: func() tea.Cmd {
			if want == settings.ToolInherit {
				return m.loadMCP()
			}
			return m.setToolLive(t.Name, want == settings.ToolOn)
		},
	})
}

// sessionTool switches a tool on or off for the running session only: nothing is
// written to a settings file and no Apply is needed. Pi records the change in the
// session, so it stays when the session is resumed.
func (m *Model) sessionTool(t ToolInfo) tea.Cmd {
	if !m.be.CanSetTools() {
		return m.showToast("this Pi bridge cannot change tools in a running session: update with `creampi install`")
	}
	return m.setToolLive(t.Name, !t.Active)
}

// setToolLive makes one tool active or not in the running session, leaving every
// other tool as it is, then reads the tool list again.
func (m *Model) setToolLive(name string, on bool) tea.Cmd {
	if !m.be.CanSetTools() {
		return m.loadMCP()
	}
	var names []string
	for _, ti := range m.mcp.inv.ToolInfo {
		if ti.Active && ti.Name != name {
			names = append(names, ti.Name)
		}
	}
	if on {
		names = append(names, name)
	}
	be := m.be
	return func() tea.Msg {
		_, err := be.SetTools(context.WithoutCancel(context.Background()), names)
		if err != nil {
			return errMsg{what: "tools", err: err}
		}
		inv, err := be.Inventory(context.Background())
		return mcpInvMsg{inv: inv, err: err}
	}
}
