package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/notify"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/worktree"
)

// factsMsg is a fresh read of get_state, get_session_stats and get_commands.
type factsMsg struct {
	model, provider, thinking, session string
	steering, followUp                 string
	autoCompact                        *bool
	skills                             []string
	modelRef                           string // provider/id, which `--model` takes (model is the display name)
	commands                           []pi.Command
	input                              []string
	gotInput                           bool
	stats                              statsMsg
	gotSkills                          bool
	err                                string
	compactions                        int // compaction entries the session file records
	seq                                int // which refresh this is; see Model.liveFloor
}

// statsMsg is Pi's context use and cost. It comes with the facts, and on its own after each
// assistant turn, so a long run does not show the context use it had when it started.
type statsMsg struct {
	ok        bool // Pi answered; a failed call keeps what is shown
	percent   *float64
	tokens    int
	hasTokens bool
	cost      float64
	hasCost   bool
	seq       int // which refresh this is: an older answer never replaces a newer one
}

// fetchStats asks Pi for get_session_stats. It runs off the UI goroutine.
func fetchStats(be Backend) statsMsg {
	var msg statsMsg
	r, err := be.Call(context.Background(), map[string]any{"type": "get_session_stats"})
	if err != nil {
		return msg
	}
	msg.ok = true
	var d struct {
		Cost    *float64 `json:"cost"`
		Context *struct {
			Tokens  *float64 `json:"tokens"`
			Percent *float64 `json:"percent"`
		} `json:"contextUsage"`
	}
	_ = json.Unmarshal(r.Data, &d)
	if d.Cost != nil {
		msg.cost, msg.hasCost = *d.Cost, true
	}
	if d.Context != nil {
		msg.percent = d.Context.Percent
		if d.Context.Tokens != nil {
			msg.tokens, msg.hasTokens = int(*d.Context.Tokens), true
		}
	}
	return msg
}

// loadStats refreshes only the context use and cost: cheaper than loadFacts, so it can run
// after every assistant turn.
func (m *Model) loadStats() tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	m.statsSeq++
	seq := m.statsSeq
	return func() tea.Msg {
		msg := fetchStats(be)
		msg.seq = seq
		return msg
	}
}

// applyStats shows a stats answer unless a newer one was already shown.
func (m *Model) applyStats(msg statsMsg) {
	if !msg.ok || msg.seq < m.statsShown {
		return
	}
	m.statsShown = msg.seq
	m.percent = msg.percent
	m.ctxTokens, m.hasTokens = msg.tokens, msg.hasTokens
	m.cost, m.hasCost = msg.cost, msg.hasCost
}

type branchMsg struct {
	cwd, branch string
	wts         []worktree.Worktree // all worktrees of the repository, for the sidebar line
}

// loadFacts asks Pi for the model card, context usage and skills. It never
// touches the UI goroutine's state itself.
func (m *Model) loadFacts() tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	m.factsSeq++
	m.statsSeq++
	seq, keepUI, statsSeq := m.factsSeq, m.keepUI, m.statsSeq
	return func() tea.Msg {
		var msg factsMsg
		msg.seq = seq
		msg.compactions = pi.CountCompactions(be.SessionFile()) // a file read, so here and not on the UI goroutine
		if r, err := be.Call(context.Background(), map[string]any{"type": "get_state"}); err != nil {
			msg.err = err.Error()
		} else {
			var d struct {
				Model *struct {
					ID       string   `json:"id"`
					Name     string   `json:"name"`
					Provider string   `json:"provider"`
					Input    []string `json:"input"`
				} `json:"model"`
				Thinking    string `json:"thinkingLevel"`
				Session     string `json:"sessionName"`
				Steering    string `json:"steeringMode"`
				FollowUp    string `json:"followUpMode"`
				AutoCompact *bool  `json:"autoCompactionEnabled"`
			}
			_ = json.Unmarshal(r.Data, &d)
			if d.Model != nil {
				msg.model, msg.provider = d.Model.Name, d.Model.Provider
				if d.Model.Provider != "" && d.Model.ID != "" {
					msg.modelRef = d.Model.Provider + "/" + d.Model.ID
				}
				msg.input, msg.gotInput = d.Model.Input, len(d.Model.Input) > 0
				if msg.model == "" {
					msg.model = d.Model.ID
				}
			}
			msg.thinking, msg.session = d.Thinking, d.Session
			msg.steering, msg.followUp, msg.autoCompact = d.Steering, d.FollowUp, d.AutoCompact
		}
		msg.stats = fetchStats(be)
		msg.stats.seq = statsSeq
		if r, err := be.Call(context.Background(), map[string]any{"type": "get_commands"}); err == nil {
			msg.gotSkills = true
			var d struct {
				Commands []pi.Command `json:"commands"`
			}
			_ = json.Unmarshal(r.Data, &d)
			seen := map[string]bool{}
			mt := pi.NewMatcher()
			mt.Keep(keepUI)
			msg.commands = skills.FillArgumentHints(mt.FilterCommands(d.Commands))
			for _, c := range msg.commands {
				if c.Source != "skill" || seen[c.Name] {
					continue
				}
				seen[c.Name] = true
				msg.skills = append(msg.skills, strings.TrimPrefix(c.Name, "skill:"))
			}
		}
		return msg
	}
}

// lookupBranch asks git which branch cwd is on. A failure (not a repo) is an
// empty branch, not an error the user has to see.
func (m *Model) lookupBranch() tea.Cmd {
	cwd := m.cwd
	if cwd == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", "-C", cwd, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err != nil {
			return branchMsg{cwd: cwd}
		}
		wts, _ := worktree.Worktrees(ctx, cwd)
		return branchMsg{cwd: cwd, branch: strings.TrimSpace(string(out)), wts: wts}
	}
}

// noteUsage records streamed token usage so the mode line can show a live rate: the reply's
// tokens over the time since the reply began.
func (m *Model) noteUsage(raw json.RawMessage) {
	var u struct {
		Usage struct {
			Output int `json:"output"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &u) != nil || u.Usage.Output <= 0 {
		return
	}
	m.msgOut = u.Usage.Output
	if m.msgStart.IsZero() {
		m.msgStart = m.now()
	}
	if el := m.now().Sub(m.msgStart); el >= 200*time.Millisecond {
		m.tps = float64(u.Usage.Output) / el.Seconds()
		m.hasTPS, m.tpsLive = true, true
	}
}

// endReplyRate adds a finished reply to the run's totals. The final message's usage is the
// authority: a provider may report nothing while streaming.
func (m *Model) endReplyRate(raw json.RawMessage) {
	var e struct {
		Message struct {
			Usage struct {
				Output int `json:"output"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Message.Usage.Output > m.msgOut {
		m.msgOut = e.Message.Usage.Output
	}
	if m.msgOut > 0 && !m.msgStart.IsZero() {
		m.runOut += m.msgOut
		m.runGen += m.now().Sub(m.msgStart)
	}
	m.msgStart, m.msgOut = time.Time{}, 0
}

// finishTurn replaces the live rate with the run's average over the time spent writing
// replies; the time tools ran is not in it.
func (m *Model) finishTurn() {
	out, gen := m.runOut, m.runGen
	if m.msgOut > 0 && !m.msgStart.IsZero() { // a reply that never got its message_end
		out += m.msgOut
		gen += m.now().Sub(m.msgStart)
	}
	if out > 0 && gen > 0 {
		m.tps = float64(out) / gen.Seconds()
		m.hasTPS = true
	}
	m.tpsLive = false
	m.msgStart, m.msgOut, m.runOut, m.runGen = time.Time{}, 0, 0, 0
}

// filesFrom lists edit and write paths on the active branch, once each.
func filesFrom(raw []json.RawMessage) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, r := range raw {
		var msg struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(r, &msg) != nil || msg.Role != "assistant" {
			continue
		}
		for _, b := range blocksOf(msg.Content) {
			if b.Type == "toolCall" && (b.Name == "edit" || b.Name == "write") {
				add(pathArg(b.Args))
			}
		}
	}
	return out
}

func pathArg(raw json.RawMessage) string {
	var a struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(raw, &a)
	return a.Path
}

func (m *Model) noteFile(name string, args json.RawMessage) {
	if name != "edit" && name != "write" {
		return
	}
	p := pathArg(args)
	if p == "" {
		return
	}
	for _, have := range m.files {
		if have == p {
			return
		}
	}
	m.files = append(m.files, p)
}

func (m *Model) sideData() sidebar.Data {
	d := sidebar.Data{
		Tall: m.h >= 40, Look: m.logoLook(), Version: Version, Profile: m.profile, Title: m.sessionTitle(),
		Phase:  m.motionPhase() + 1,
		Lines:  m.sessionLines(),
		Scroll: m.sideScroll, Focused: m.focus == keys.Sidebar, Sel: m.sideSel,
	}
	// the sections that have a full view first (Changes, Diagnostics, Skills), then Status, then what
	// other capabilities add
	for _, build := range []func() (sidebar.Section, bool){m.changesSection, m.lensSection, m.skillsSection, m.statusSection, m.shellSection} {
		if sec, ok := build(); ok {
			d.Sections = append(d.Sections, sec)
		}
	}
	// Extensions have their own window (/extensions), so the sidebar does not list them. One that
	// failed to load is the exception: it is a problem to see.
	var broken []sidebar.Entry
	for _, e := range m.exts {
		if m.extFailed(e) {
			broken = append(broken, sidebar.Entry{Label: e.Name, Mark: "load error"})
		}
	}
	if len(broken) > 0 {
		d.Sections = append(d.Sections, sidebar.Section{Title: "Problems", Entries: broken})
	}
	return d
}

// sessionLines are the lines under the session's name: the worktree, when the repository has more than one.
func (m *Model) sessionLines() []sidebar.Line {
	var out []sidebar.Line
	if wt := m.worktreeLine(); wt != "" {
		out = append(out, sidebar.Line{Text: "⌥ " + wt})
	}
	if hl, ok := m.healthLine(); ok {
		out = append(out, hl)
	}
	if nl, ok := m.notificationsLine(); ok {
		out = append(out, nl)
	}
	return out
}

func joinMark(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + ", " + b
}

func (m *Model) widgetLines(place string) []string {
	var out []string
	for _, k := range m.widgetKeys {
		w := m.widgets[k]
		if w.place == place {
			out = append(out, w.lines...)
		}
	}
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

// desktop raises a notification when the focus rules say so. Tests replace
// onNotify; the real path writes OSC 777, or notify-send when tmux will not
// pass the sequence through.
func (m *Model) desktop(title, body string) tea.Cmd {
	runFor := time.Duration(0)
	if !m.runStart.IsZero() {
		runFor = m.now().Sub(m.runStart)
	}
	if !notify.Should(m.notifyOn, m.focusKnown, m.focused, runFor) {
		return nil
	}
	if m.onNotify != nil {
		return m.onNotify(title, body)
	}
	inTmux := os.Getenv("TMUX") != ""
	if inTmux && m.passthrough == "" {
		out, err := exec.Command("tmux", "show", "-gv", "allow-passthrough").Output()
		if err != nil {
			m.passthrough = "off"
		} else {
			m.passthrough = strings.TrimSpace(string(out))
		}
	}
	if inTmux && notify.PassthroughOff(m.passthrough) {
		return func() tea.Msg {
			name, args := notify.Fallback(runtime.GOOS, title, body)
			_ = exec.Command(name, args...).Run()
			return nil
		}
	}
	return tea.Raw(notify.OSC777(title, body, inTmux))
}

func (m *Model) applyFacts(msg factsMsg) (tea.Model, tea.Cmd) {
	if msg.model != "" {
		m.modelName = msg.model
		if msg.provider != "" {
			m.model = msg.provider + "/" + msg.model
		} else {
			m.model = msg.model
		}
	}
	m.provider = msg.provider
	if msg.modelRef != "" {
		m.modelRef = msg.modelRef
	}
	m.compactions = msg.compactions // the session file is the record: it counts every compaction
	// a refresh issued before the user's last live change (thinking, steering, follow-up,
	// auto-compaction) shows the old value: it must not put it back
	if msg.seq > m.liveFloor {
		m.thinking = msg.thinking
		m.live.steering, m.live.followUp, m.live.autoCompact = msg.steering, msg.followUp, msg.autoCompact
	}
	if msg.model != "" {
		m.modelInput, m.gotInput = msg.input, msg.gotInput
	}
	if msg.session != "" {
		m.sessionName = msg.session
	}
	m.applyStats(msg.stats)
	if msg.gotSkills {
		m.skills = msg.skills
		m.commands = msg.commands
	}
	var cmds []tea.Cmd
	if msg.gotSkills && !m.skillChecked && m.agentDir != "" {
		m.skillChecked = true
		cmds = append(cmds, m.checkSkillCollisions())
	}
	if c, ok := m.be.(interface{ Cwd() string }); ok {
		if cwd := c.Cwd(); cwd != "" && cwd != m.cwd {
			if m.cwd != cwd {
				m.cwd = cwd
				m.refreshReasoning() // the project's settings may differ
			}
			m.resetLens()
			cmds = append(cmds, m.lookupBranch(), m.osKick())
		}
	}
	if msg.err != "" {
		cmds = append(cmds, m.showToast("load state: "+msg.err))
	}
	return m, tea.Batch(cmds...)
}

// checkSkillCollisions finds skills that share a name, which Pi settles silently (the
// first wins) and never reports to an RPC client, and raises one warning per collision
// naming both files. It reads the skill folders off the UI goroutine.
func (m *Model) checkSkillCollisions() tea.Cmd {
	agent, cwd, home := m.agentDir, m.cwd, m.homeDir()
	cmds := append(m.commands[:0:0], m.commands...)
	return func() tea.Msg {
		set := settings.Load(agent, cwd)
		inv := skills.Discover(skills.Options{Home: home, Cwd: cwd, Set: set})
		inv.MarkLoaded(cmds, len(cmds) > 0)
		var notes []NoticeMsg
		short := func(p string) string {
			if home != "" && strings.HasPrefix(p, home) {
				return "~" + strings.TrimPrefix(p, home)
			}
			return p
		}
		for _, s := range inv.Skills {
			if s.Collision != "" {
				notes = append(notes, NoticeMsg{Level: "warning", Text: fmt.Sprintf("Skill %q is defined twice: using %s, skipping %s", s.Name, short(s.Collision), short(s.File))})
			}
		}
		return skillsScanMsg{inv: inv, notes: notes}
	}
}

// skillsScanMsg is what the skill folders hold, with the notices about skills that share a name.
type skillsScanMsg struct {
	inv   skills.Inventory
	notes []NoticeMsg
}

// noticesMsg is several startup notices found at once.
type noticesMsg []NoticeMsg

// SetAgentDir fills the Extensions section from Pi's settings. Display only.
func (m *Model) SetAgentDir(dir string) {
	m.agentDir = dir
	m.exts = pi.ListExtensions(dir)
	m.refreshReasoning()
}

// LoadConfig reads the notifications switch. A missing file leaves it on.
func (m *Model) LoadConfig() { m.loadConfigFrom(config.Path()) }

func (m *Model) loadConfigFrom(path string) {
	f := config.Load(path)
	m.healthFile = f.HealthFile
	m.notifyOn = f.NotifyOn()
	m.termProgress = f.ProgressOn(os.Getenv)
	m.mouseOn = f.MouseOn()
	m.sidebarShown = !f.Compact
	m.SetReducedMotion(f.ReducedMotion)
	m.SetToolDensity(chat.ParseDensity(f.ToolDensity))
	m.SetFoldTurns(f.FoldOn())
	m.cursor = f.Cursor
	m.powerline = f.PowerlineOn()
	m.setGlyphSet(f.Glyphs)
	m.modelCfg = f.Models
	m.wtCfg = f.Worktrees
	m.titleCfg = f.SessionTitles
	m.keepUI = f.Extensions.KeepUI
	if m.matcher != nil {
		m.matcher.Keep(m.keepUI)
	}
}

// promptCursor is the terminal cursor at x, y drawn as the user chose: a bar,
// block or underline, blinking or steady, in the theme's cursor colour or the
// terminal's own. Reduced motion stops the blinking. The terminal does the
// blinking, so it costs no redraws, and Bubble Tea puts the cursor shape and
// colour back to the terminal's defaults when it hides the cursor or exits.
func (m *Model) promptCursor(x, y int) *tea.Cursor {
	c := tea.NewCursor(x, y)
	switch m.cursor.Shape {
	case "block":
		c.Shape = tea.CursorBlock
	case "underline":
		c.Shape = tea.CursorUnderline
	default:
		c.Shape = tea.CursorBar
	}
	c.Blink = m.cursor.BlinkOn() && !m.reduced
	if m.cursor.Color != "terminal" {
		c.Color = m.styles.T.Cursor
	}
	return c
}

// SetFoldTurns turns the folding of finished turns on or off, folding the turns
// already in the transcript or showing them whole again at once.
func (m *Model) SetFoldTurns(on bool) {
	m.foldOn = on
	if on {
		m.foldTurns()
	} else {
		m.list.UnfoldAll()
	}
}

// foldTurns folds the finished turns that are not folded yet, when folding is on.
func (m *Model) foldTurns() {
	if m.foldOn {
		m.list.FoldTurns()
	}
}

// refreshReasoning reads Pi's hideThinkingBlock the way Pi would (user settings, then the
// trusted project's) and shows or hides reasoning text in the chat to match, at once.
func (m *Model) refreshReasoning() {
	if m.agentDir == "" {
		return
	}
	hide := false
	if v := settings.Load(m.agentDir, m.cwd).Get("hideThinkingBlock"); v.Found {
		hide = v.Raw.Bool()
	}
	if m.clock.ShowReasoning != !hide {
		m.clock.ShowReasoning = !hide
		m.list.Invalidate()
	}
}

// SetToolDensity sets how much of a tool's output the transcript shows and
// redraws it at once.
func (m *Model) SetToolDensity(d chat.Density) {
	m.clock.Density = d
	m.list.Invalidate()
}

// SetReducedMotion replaces animation with static indicators. The clock is
// never armed, so nothing redraws on a timer.
func (m *Model) SetReducedMotion(on bool) {
	m.reduced = on
	m.clock.Reduced = on
}

func (m *Model) extFailed(e pi.Extension) bool {
	for p, err := range m.extErr {
		if err == "" {
			continue
		}
		if e.Path != "" && (p == e.Path || strings.HasPrefix(p, e.Path)) {
			return true
		}
		if e.Name != "" && strings.Contains(p, e.Name) {
			return true
		}
	}
	return false
}

// maxBefore bounds the file creampi reads to show a write as a diff.
const maxBefore = 256 << 10

// noteBefore tells a write row what it is about to replace, so it can be drawn as
// a diff, or labelled as a new file. Pi runs the tools after the whole assistant
// message has streamed, so this still sees the file as it was. A file that is
// too large, unreadable or not a regular file leaves the row without a before.
// (Two writes to one path in a single message both see the original.)
//
// The path is the model's, as it is for the write Pi is about to do under the
// user's own account. creampi only reads it, to draw in the user's terminal what
// the write replaces; nothing read here is sent anywhere.
func (m *Model) noteBefore(row *chat.ToolRow, name string, args json.RawMessage) {
	if name != "write" {
		return
	}
	p := pathArg(args)
	if p == "" {
		return
	}
	if strings.HasPrefix(p, "~/") {
		p = filepath.Join(m.homeDir(), p[2:])
	} else if !filepath.IsAbs(p) {
		p = filepath.Join(m.cwd, p)
	}
	info, err := os.Stat(p)
	switch {
	case os.IsNotExist(err):
		row.SetBefore(false, "")
	case err != nil || !info.Mode().IsRegular() || info.Size() > maxBefore:
	default:
		if b, err := os.ReadFile(p); err == nil {
			row.SetBefore(true, string(b))
		}
	}
}

// SetProfile names the Pi profile creampi runs under. The default profile is not named:
// the start screen and the window title only say something when there is something to tell.
func (m *Model) SetProfile(name string) {
	if name == "default" {
		name = ""
	}
	m.profile = name
}

// AddNotice keeps a notice in the notifications list from outside the update loop (start-up).
func (m *Model) AddNotice(level, text string) { _ = m.announce(level, text) }

// ProfileRef is a Pi profile creampi found when it started: its name and its agent folder.
type ProfileRef struct{ Name, AgentDir string }

// SetProfiles gives the Skills tab the profiles found at start. It is never filled again while creampi runs, because
// finding profiles runs the user's launcher scripts.
func (m *Model) SetProfiles(list []ProfileRef) { m.profiles = list }

// otherProfiles are the found profiles other than the one running, by agent folder.
func (m *Model) otherProfiles() []ProfileRef {
	var out []ProfileRef
	for _, p := range m.profiles {
		if sameDir(p.AgentDir, m.agentDir) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca, cb := canonDir(a), canonDir(b)
	return ca == cb
}

func canonDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}
