package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// mcpState is what the MCP tab remembers.
type mcpState struct {
	servers  []mcp.Server
	problems []string
	status   map[string]mcp.Status // filled only when the user asks (Check connections)
	checked  bool
	checking bool
	inv      Inventory // tool names and extension servers, from the bridge
	haveInv  bool
}

type mcpInvMsg struct {
	inv Inventory
	err error
}

// loadMCP reads the tool names and extension-registered servers from the bridge.
func (m *Model) loadMCP() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		inv, err := be.Inventory(context.Background())
		return mcpInvMsg{inv: inv, err: err}
	}
}

func (m *Model) mcpInventory(msg mcpInvMsg) tea.Cmd {
	if msg.err == nil {
		m.mcp.inv, m.mcp.haveInv = msg.inv, true
	}
	m.refreshSettings()
	return nil
}

func (m *Model) mcpRefresh() {
	if m.set.set == nil {
		return
	}
	m.mcp.servers, m.mcp.problems = mcp.Load(m.set.set, m.mcp.inv.MCP)
	sort.SliceStable(m.mcp.servers, func(i, j int) bool { return mcpGroupRank(m.mcp.servers[i]) < mcpGroupRank(m.mcp.servers[j]) })
	if m.mcp.haveInv {
		mcp.CountTools(m.mcp.servers, m.mcp.inv.Tools)
	}
}

func (m *Model) mcpBody() tabBody {
	m.set.rows = nil
	m.mcpRefresh()
	var items []dialog.Item
	group := ""
	for _, s := range m.mcp.servers {
		if g := mcpGroup(s); g != group {
			group = g
			items = append(items, dialog.Item{Label: g, Header: true})
		}
		mark := "✓"
		switch {
		case s.Invalid != "":
			mark = "!"
		case !s.Enabled:
			mark = "×"
		}
		parts := []string{s.Transport, s.Exposure}
		if m.mcp.haveInv {
			parts = append(parts, fmt.Sprintf("%d tools", s.Tools))
		}
		if st, ok := m.mcp.status[s.Name]; ok {
			parts = append(parts, st.State)
		}
		parts = append(parts, s.Source)
		items = append(items, dialog.Item{Label: mark + " " + s.Name, Hint: strings.Join(parts, " · ")})
		m.set.rows = append(m.set.rows, setRow{kind: "mcp"})
	}
	if len(items) == 0 {
		items = []dialog.Item{{Label: "no MCP servers — add one with `pi mcp add`", Header: true}}
	}
	for _, p := range m.mcp.problems {
		items = append(items, dialog.Item{Label: "! " + ansi.Truncate(p, 70, "…"), Header: true})
	}
	help := "enter toggle · u user · p project · e exposure · c check · i sign in · o sign out"
	return tabBody{Items: items, Preview: m.mcpPreview(), Help: help}
}

func (m *Model) currentMCP() (mcp.Server, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.mcp.servers) {
		return mcp.Server{}, false
	}
	return m.mcp.servers[top.Cursor], true
}

func (m *Model) mcpPreview() []string {
	s, ok := m.currentMCP()
	if !ok {
		return nil
	}
	where := s.Command
	if s.Transport == "http" {
		where = s.Host
	}
	out := []string{strings.TrimSpace(s.Transport + " " + where)}
	if s.File != "" {
		out = append(out, s.File)
	} else if s.Extension != "" {
		out = append(out, "registered by an extension: "+s.Extension)
	}
	var has []string
	if s.HasHeaders {
		has = append(has, "headers")
	}
	if s.HasEnv {
		has = append(has, "env")
	}
	if s.HasOAuth {
		has = append(has, "oauth")
	}
	if len(has) > 0 {
		out = append(out, strings.Join(has, ", ")+": set ("+settings.Hidden+")")
	}
	if s.ToolRules > 0 {
		out = append(out, fmt.Sprintf("%d tool exposure rules", s.ToolRules))
	}
	if s.Override {
		out = append(out, "this project overrides enabled/exposure: "+s.OverrideFile)
	}
	if s.Invalid != "" {
		out = append(out, "! "+s.Invalid)
	}
	if st, ok := m.mcp.status[s.Name]; ok {
		out = append(out, "Pi: "+st.State)
		for _, d := range st.Detail {
			out = append(out, "  "+ansi.Truncate(mcp.Scrub(d), 74, "…"))
		}
	} else if m.mcp.checked {
		out = append(out, "Pi did not report this server")
	}
	return out
}

func (m *Model) mcpKey(k string) (tea.Cmd, bool) {
	s, ok := m.currentMCP()
	switch k {
	case "c":
		return m.mcpCheck(), true
	}
	if !ok {
		return nil, k == "enter"
	}
	switch k {
	case "enter", "space":
		return m.mcpToggle(s, m.scopeLayer()), true
	case "u":
		return m.mcpToggle(s, settings.User), true
	case "p":
		return m.mcpToggle(s, settings.Project), true
	case "e":
		return m.mcpExposure(s), true
	case "i":
		return m.mcpAuth(s, "login"), true
	case "o":
		return m.mcpAuth(s, "logout"), true
	}
	return nil, false
}

func (m *Model) mcpSave(edits []settings.Edit, err error, label string) tea.Cmd {
	if err != nil {
		return m.showToast("mcp: " + err.Error())
	}
	return m.confirmEdits(saveJob{edits: edits, label: label, how: settings.ApplyReload})
}

func (m *Model) mcpToggle(s mcp.Server, layer settings.Layer) tea.Cmd {
	on := !s.Enabled
	edits, err := mcp.PlanEnabled(m.set.set, m.mcp.servers, s.Name, layer, on)
	return m.mcpSave(edits, err, fmt.Sprintf("mcp %s %s (%s)", s.Name, map[bool]string{true: "on", false: "off"}[on], layer))
}

func (m *Model) mcpExposure(s mcp.Server) tea.Cmd {
	layer := m.scopeLayer()
	m.chooseEnum("Exposure of "+s.Name+" ("+string(layer)+")", s.Exposure, mcp.Exposures, func(v string) tea.Cmd {
		edits, err := mcp.PlanExposure(m.set.set, m.mcp.servers, s.Name, layer, v)
		return m.mcpSave(edits, err, fmt.Sprintf("mcp %s exposure %s (%s)", s.Name, v, layer))
	})
	return nil
}

// mcpCheck asks the running Pi for its MCP status (/mcp) on request only.
func (m *Model) mcpCheck() tea.Cmd {
	if m.mcp.checking {
		return nil
	}
	if m.working {
		return m.showToast("wait until Pi is idle to check connections")
	}
	m.lensGen++
	gen, be := m.lensGen, m.be
	m.lensCap = &lensCapture{cmd: "mcp", label: "MCP", gen: m.lensGen, onDone: m.mcpChecked}
	m.mcp.checking = true
	return tea.Batch(m.showToast("asking Pi for MCP status…"), func() tea.Msg {
		_, err := be.Call(context.Background(), map[string]any{"type": "prompt", "message": "/mcp"})
		return lensDoneMsg{gen: gen, err: err}
	})
}

func (m *Model) mcpChecked(lines []string, err error) tea.Cmd {
	m.mcp.checking = false
	if err != nil {
		return m.showToast("mcp: " + err.Error())
	}
	m.mcp.status, m.mcp.checked = mcp.ParseStatus(strings.Join(lines, "\n")), true
	m.refreshSettings()
	return tea.Batch(m.showToast(fmt.Sprintf("Pi reported %d MCP servers", len(m.mcp.status))), m.loadMCP())
}

// mcpAuth hands the terminal to `pi mcp login|logout <name>` while Pi is idle.
func (m *Model) mcpAuth(s mcp.Server, verb string) tea.Cmd {
	if m.working {
		return m.showToast("wait until Pi is idle to sign " + map[string]string{"login": "in", "logout": "out"}[verb])
	}
	if s.Transport != "http" {
		return m.showToast(s.Name + " is a stdio server: sign-in applies to HTTP servers")
	}
	what := "mcp " + verb + " " + s.Name
	if m.execPi != nil {
		return m.execPi([]string{"mcp", verb, s.Name}, what)
	}
	bin := m.piPath
	if bin == "" {
		var err error
		if bin, err = exec.LookPath("pi"); err != nil {
			return m.showToast("pi was not found on PATH")
		}
	}
	// bin is the pi binary creampi started or found on PATH; the verb is fixed and the name comes from mcp.json
	c := exec.Command(bin, "mcp", verb, s.Name) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c.Env = os.Environ()
	c.Dir = m.cwd
	return tea.ExecProcess(c, func(err error) tea.Msg { return loginDoneMsg{what: what, err: err} })
}

// mcpGroup is the heading a server is listed under.
func mcpGroup(s mcp.Server) string {
	switch s.Source {
	case "extension":
		return "Registered by extensions"
	case "project", "project override":
		return "Project"
	}
	return "User"
}

func mcpGroupRank(s mcp.Server) int {
	return map[string]int{"User": 0, "Project": 1, "Registered by extensions": 2}[mcpGroup(s)]
}
