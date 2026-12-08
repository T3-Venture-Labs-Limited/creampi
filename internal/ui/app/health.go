package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/health"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// Profile health: what is broken or wasteful in the profile in use, found by checks that only read. The checks run
// in the background at start, when the window opens, after a reload and when a turn ends; the sidebar's health line and
// the header's badge follow the result, so they are right without the window being opened.

// healthState is the latest result of the checks.
type healthState struct {
	findings []health.Finding
	info     []string
	notes    []string // what was not checked, and why
	checked  bool     // a run has finished
	running  bool
	at       time.Time
	rows     []health.Finding // the rows of the open window, in order
}

type healthMsg struct {
	findings []health.Finding
	info     []string
	notes    []string
}

// noteStartup keeps what an extension told creampi before the first turn: the notices of Pi's start, which the
// health window turns into findings. It is called for every notice, and keeps only those that came at start.
func (m *Model) noteStartup(level, text string) {
	if m.turnSeen || strings.TrimSpace(text) == "" {
		return
	}
	m.startNotes = append(m.startNotes, health.Notice{Level: level, Text: text})
}

// healthInputs are what the checks look at, copied on the UI goroutine so the goroutine reads nothing that changes.
type healthInputs struct {
	notes     []health.Notice
	failed    map[string]string
	skills    []health.Skill
	set       *settings.Set
	reg       []mcp.Registered
	tools     []string
	haveTools bool
	mcpStatus map[string]mcp.Status
	toolStats []health.ToolStat
	updates   int
	newerPi   string
	agentDir  string
	cwd       string
	tracing   string // the Langfuse plugin's status line, "" when it has none
}

func (m *Model) healthInputs() healthInputs {
	in := healthInputs{notes: append([]health.Notice(nil), m.startNotes...), failed: map[string]string{}, agentDir: m.agentDir, cwd: m.cwd,
		updates: m.updatesAvailable(), newerPi: m.piNewer, haveTools: m.mcp.haveInv, mcpStatus: map[string]mcp.Status{}, tracing: m.statuses[health.TracingStatusKey]}
	for _, e := range m.exts {
		if m.extFailed(e) {
			in.failed[e.Name] = m.extFailure(e)
		}
	}
	if inv, ok := m.sideSkills(); ok {
		for _, s := range inv.Skills {
			in.skills = append(in.skills, health.Skill{Name: s.Name, File: s.File, Description: s.Description, Collision: s.Collision,
				Enabled: s.Enabled, KnownLoaded: s.KnownLoaded, Loaded: s.Loaded, Origin: s.Origin.Label()})
		}
	}
	in.set = m.set.set // nil until Settings was opened: the run reads the settings itself then
	in.reg = m.mcp.inv.MCP
	in.tools = m.mcp.inv.Tools
	for k, v := range m.mcp.status {
		in.mcpStatus[k] = v
	}
	in.toolStats = m.toolStats()
	return in
}

// toolStats counts this session's tool calls by tool, with the last error of each.
func (m *Model) toolStats() []health.ToolStat {
	by := map[string]*health.ToolStat{}
	var order []string
	for _, it := range m.list.Items() {
		t, ok := it.(*chat.ToolRow)
		if !ok || t.Status < chat.ToolOK {
			continue
		}
		s := by[t.Name]
		if s == nil {
			s = &health.ToolStat{Name: t.Name}
			by[t.Name], order = s, append(order, t.Name)
		}
		if t.Status == chat.ToolError {
			s.Fail++
			s.LastError = t.Result()
		} else {
			s.OK++
		}
	}
	var out []health.ToolStat
	for _, n := range order {
		out = append(out, *by[n])
	}
	return out
}

// runDoctor runs creampi doctor's checks in process (they only read files and look things up on PATH).
func (m *Model) runDoctor(agentDir string) func() []doctor.Finding {
	if m.healthDoctor != nil {
		return func() []doctor.Finding { return m.healthDoctor(agentDir) }
	}
	return func() []doctor.Finding {
		env := doctor.System(extension.Bridge, Version)
		if agentDir != "" {
			env.AgentDir = agentDir
		}
		return doctor.Run(env)
	}
}

// runHealth starts the checks in the background. At most one run is going at a time.
func (m *Model) runHealth() tea.Cmd {
	if m.hth.running || m.be == nil {
		return nil
	}
	m.hth.running = true
	in := m.healthInputs()
	be := m.be
	doctorRun := m.runDoctor(m.agentDir)
	return func() tea.Msg {
		var fs []health.Finding
		var notes []string
		var df []health.DoctorFinding
		for _, f := range doctorRun() {
			df = append(df, health.DoctorFinding{Level: int(f.Level), Name: f.Name, Text: f.Text})
		}
		fs = append(fs, health.FromDoctor(df)...)
		fs = append(fs, health.FromNotices(in.notes)...)
		fs = append(fs, health.FromExtensionErrors(in.failed)...)
		fs = append(fs, health.FromSkills(in.skills)...)
		in = completeInputs(be, in)
		fs = append(fs, health.FromMCP(mcpForHealth(in))...)
		fs = append(fs, health.FromTools(in.toolStats)...)
		fs = append(fs, health.FromTracing(in.tracing)...)
		pf, pinfo := profileFindings(in.set, in.tracing != "")
		fs = append(fs, pf...)
		ctxFs, why := contextFindings(be)
		fs = append(fs, ctxFs...)
		if why != "" {
			notes = append(notes, why)
		}
		health.Sort(fs)
		return healthMsg{findings: fs, info: append(health.Info(in.updates, in.newerPi), pinfo...), notes: notes}
	}
}

// mcpForHealth turns the servers in effect into what the check needs: whether each is on, and how many of its tools are
// connected.
func mcpForHealth(in healthInputs) []health.MCPServer {
	if in.set == nil {
		return nil
	}
	servers, _ := mcp.Load(in.set, in.reg)
	if in.haveTools {
		mcp.CountTools(servers, in.tools)
	}
	var out []health.MCPServer
	for _, s := range servers {
		h := health.MCPServer{Name: s.Name, Enabled: s.Enabled, Invalid: s.Invalid, Tools: s.Tools, ToolsKnown: in.haveTools}
		if st, ok := in.mcpStatus[s.Name]; ok {
			h.CheckState = st.State
			h.CheckDetail = strings.Join(st.Detail, "\n")
		}
		out = append(out, h)
	}
	return out
}

// contextFindings looks at the fixed context when the companion has sizes to give (a local socket, not the network);
// otherwise it says it was not checked.
func contextFindings(be Backend) ([]health.Finding, string) {
	switch be.ContextSupport() {
	case ContextNoBridge, ContextOldBridge:
		return nil, "The fixed context was not checked: it needs creampi's companion extension."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sz, err := be.ContextSizes(ctx)
	if err != nil || !sz.Seen {
		return nil, "The fixed context was not checked yet: it is measured from the first request."
	}
	window := 0
	if r, err := be.Call(ctx, map[string]any{"type": "get_session_stats"}); err == nil {
		window = contextWindowOf(r.Data)
	}
	if window <= 0 {
		return nil, "The fixed context was not checked: Pi did not say how large the window is."
	}
	return health.FromContext(sz.System, sumChars(sz.Tools), window), ""
}

// healthDone takes a finished run.
func (m *Model) healthDone(msg healthMsg) tea.Cmd {
	m.hth.running = false
	m.hth.findings, m.hth.info, m.hth.notes, m.hth.checked, m.hth.at = msg.findings, msg.info, msg.notes, true, m.now()
	if m.picker == "health" {
		m.refreshHealth()
	}
	return nil
}

// ---- the window ----

func healthMark(s health.State) string {
	if s == health.Broken {
		return "✗"
	}
	return "!"
}

// openHealth is /health: the window opens at once and the checks run again behind it.
func (m *Model) openHealth() tea.Cmd {
	m.palette = false
	m.picker = "health"
	m.OpenDialog(dialog.Frame{Title: "Health", Large: true, Help: "enter go there · j/k move · esc close"})
	m.refreshHealth()
	return m.runHealth()
}

// refreshHealth builds the rows: the areas that have findings first (worst first), then the ones that are fine in one line each.
func (m *Model) refreshHealth() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "health" {
		return
	}
	var items []dialog.Item
	m.hth.rows = nil
	if !m.hth.checked {
		items = append(items, dialog.Item{Label: "checking…", Header: true})
	}
	byArea := map[string][]health.Finding{}
	var areas []string
	for _, f := range m.hth.findings {
		if _, ok := byArea[f.Area]; !ok {
			areas = append(areas, f.Area)
		}
		byArea[f.Area] = append(byArea[f.Area], f)
	}
	for _, a := range areas {
		items = append(items, dialog.Item{Label: a, Header: true, Title: true})
		for _, f := range byArea[a] {
			items = append(items, dialog.Item{Label: healthMark(f.State) + " " + f.Found, Hint: f.State.String(), Find: f.Why + " " + f.Fix})
			m.hth.rows = append(m.hth.rows, f)
		}
	}
	if m.hth.checked {
		var fine []string
		for _, a := range health.Areas {
			if _, ok := byArea[a]; !ok {
				fine = append(fine, a)
			}
		}
		if len(fine) > 0 {
			items = append(items, dialog.Item{Label: "Fine", Header: true, Title: true})
			for _, a := range fine {
				items = append(items, dialog.Item{Label: "✓ " + a, Header: true})
			}
		}
		for _, n := range m.hth.notes {
			items = append(items, dialog.Item{Label: n, Header: true})
		}
		if len(m.hth.info) > 0 {
			items = append(items, dialog.Item{Label: "For your information", Header: true, Title: true})
			for _, ln := range m.hth.info {
				items = append(items, dialog.Item{Label: ln, Header: true})
			}
		}
	}
	top.Items = items
	if top.Cursor >= len(m.hth.rows) {
		top.Cursor = max(len(m.hth.rows)-1, 0)
	}
	top.Preview = m.healthPreview(top.Cursor)
}

// healthPreview is the detail of the highlighted finding: why it matters, how to fix it, and where Enter goes.
func (m *Model) healthPreview(i int) []string {
	if i < 0 || i >= len(m.hth.rows) {
		return nil
	}
	f := m.hth.rows[i]
	out := []string{f.Found, "", "Why: " + f.Why, "Fix: " + f.Fix}
	switch f.Go.Kind {
	case "copy":
		out = append(out, "", "Enter copies: "+f.Go.Arg)
	case "settings":
		out = append(out, "", "Enter opens the "+f.Go.Arg+" tab")
	case "window":
		out = append(out, "", "Enter opens "+f.Go.Arg)
	}
	return out
}

// healthEnter is Enter on a finding: go where it is fixed, or copy the command that fixes it.
func (m *Model) healthEnter() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.hth.rows) {
		return nil
	}
	f := m.hth.rows[top.Cursor]
	if f.Go.Kind == "" {
		return nil
	}
	m.picker = ""
	m.closeDialog()
	switch f.Go.Kind {
	case "copy":
		return tea.Batch(m.copyText(f.Go.Arg), m.showToast("copied: "+f.Go.Arg))
	case "settings":
		tab := map[string]int{"skills": setSkills, "packages": setPackages, "mcp": setMCP, "tools": setTools, "memory": setMemory, "session": setSession}[f.Go.Arg]
		return m.openSettings(tab)
	case "window":
		if f.Go.Arg == "context" {
			return m.openContext()
		}
		if f.Go.Arg == "problems" {
			return m.openProblems()
		}
		if f.Go.Arg == "secrets" {
			return m.openSecrets()
		}
	}
	return nil
}

// ---- at a glance: the sidebar's line and the header's badge ----

// healthLine is the sidebar's line under the session's name: a mark in the worst state's colour and the number of
// findings, or a quiet line once the checks have run and found nothing. Nothing before the first run has finished.
func (m *Model) healthLine() (sidebar.Line, bool) {
	if !m.hth.checked {
		return sidebar.Line{}, false
	}
	worst, n := health.Worst(m.hth.findings)
	if n == 0 {
		return sidebar.Line{Text: "✓ profile healthy"}, true
	}
	kind := sidebar.KindWarning
	if worst == health.Broken {
		kind = sidebar.KindError
	}
	return sidebar.Line{Text: fmt.Sprintf("%s %s", healthMark(worst), plural2(n, "finding")), Kind: kind, Ref: "view:health"}, true
}

func plural2(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// healthBadge is the header's badge: the mark and the number, in the worst state's colour; "" when nothing is wrong.
func (m *Model) healthBadge() string {
	worst, n := health.Worst(m.hth.findings)
	if !m.hth.checked || n == 0 {
		return ""
	}
	st := m.styles.Warn
	if worst == health.Broken {
		st = m.styles.Err
	}
	return st.Render(fmt.Sprintf("%s %d", healthMark(worst), n))
}

// clickedHealthBadge says whether a click is on the header's badge.
func (m *Model) clickedHealthBadge(l image.Rectangle, x, y int, draw func(image.Rectangle) string) bool {
	badge := ansi.Strip(m.healthBadge())
	if badge == "" || l.Empty() || y < l.Min.Y || y >= l.Max.Y {
		return false
	}
	row := strings.Split(ansi.Strip(draw(l)), "\n")
	if y-l.Min.Y >= len(row) {
		return false
	}
	line := row[y-l.Min.Y]
	i := strings.LastIndex(line, badge)
	if i < 0 {
		return false
	}
	x0 := ansi.StringWidth(line[:i])
	return x-l.Min.X >= x0 && x-l.Min.X < x0+ansi.StringWidth(badge)
}

// contextWindowOf is Pi's context window in tokens, from get_session_stats, or 0.
func contextWindowOf(data json.RawMessage) int {
	var s struct {
		ContextUsage *struct {
			Window int `json:"contextWindow"`
		} `json:"contextUsage"`
	}
	if json.Unmarshal(data, &s) != nil || s.ContextUsage == nil {
		return 0
	}
	return s.ContextUsage.Window
}

// completeInputs fills in what the Settings window would have read, when it has not been opened: the settings files
// (read-only) and the tool and server inventory the companion keeps (a local socket).
func completeInputs(be Backend, in healthInputs) healthInputs {
	if in.set == nil && in.agentDir != "" {
		in.set = settings.Load(in.agentDir, in.cwd)
	}
	if !in.haveTools {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if inv, err := be.Inventory(ctx); err == nil {
			in.tools, in.reg, in.haveTools = inv.Tools, inv.MCP, true
		}
	}
	return in
}

// profileFindings are the checks on the profile's packages: a local package folder that is gone, a login
// package that subagent children will not load, and tracing not installed (information).
func profileFindings(set *settings.Set, tracing bool) ([]health.Finding, []string) {
	if set == nil {
		return nil, nil
	}
	pkgs := packages.List(set)
	var entries []health.PackageEntry
	var parent []health.ChildPkg
	for _, p := range pkgs {
		entries = append(entries, health.PackageEntry{Source: p.Source, Dir: p.Dir, Exists: p.Installed})
		if p.Installed {
			name := p.Name
			if name == "" {
				name = filepath.Base(p.Dir)
			}
			parent = append(parent, health.ChildPkg{Name: name, Source: p.Source, Dir: p.Dir})
		}
	}
	fs := health.FromPackages(entries)
	var children []string
	listed := false
	for _, key := range []string{"subagents.defaultExtensions", "subagents.defaultSubagentOnlyExtensions"} {
		v := set.Get(key)
		if !v.Found || !v.Raw.IsArray() {
			continue
		}
		if key == "subagents.defaultExtensions" {
			listed = true
		}
		for _, e := range v.Raw.Array() {
			children = append(children, e.String())
		}
	}
	fs = append(fs, health.FromChildExtensions(parent, children, listed)...)
	for _, st := range addons.Inspect(set, func(string) (string, error) { return "", os.ErrNotExist }) {
		if st.Addon.ID == "langfuse" && (st.Present || st.Configured) {
			tracing = true
		}
	}
	return fs, health.TracingInfo(tracing)
}
