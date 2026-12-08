package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// The /context window: what fills the model's context, and what each skill and tool adds to every request.
// Pi measures the total; every part is an estimate (characters divided by four) and is marked with a ~.
// Only names, paths and sizes are used: the text of the prompt, a context file or a tool never reaches here.

// ctxConv is the size of the conversation, in characters, by who wrote it.
type ctxConv struct{ Prompts, Answers, Results int }

// ctxData is everything the window is built from. It is read off the UI goroutine.
type ctxData struct {
	Window   int      // Pi's context window in tokens, 0 when unknown
	Total    *int     // Pi's measured tokens in use; nil when Pi says unknown (right after a compaction)
	Percent  *float64 // Pi's own percentage of the window, the one the mode line shows
	Sizes    *ContextSizes
	Support  ContextSupport
	SizesErr string // why the companion's sizes could not be read, when it should have
	Conv     ctxConv
	HaveConv bool
	Skills   []skills.Skill // creampi's own list, used while the companion has no request to read
	SkillsOK bool
	Home     string
	Cwd      string
}

// ctxRow is what a selectable row of the window stands for.
type ctxRow struct {
	kind string // "part", "skill" or "tool"
	name string
}

// ctxView is the window's rows and the line under its title.
type ctxView struct {
	Sub   string
	Items []dialog.Item
	Rows  []ctxRow // one per selectable item
}

// fileLabel is a context file's path as short as it can be: inside the session's folder, then inside the
// home folder; and when it is still long the beginning is dropped, so the file's own name stays.
func fileLabel(path, cwd, home string) string {
	if root := strings.TrimRight(cwd, "/"); root != "" && strings.HasPrefix(path, root+"/") {
		path = path[len(root)+1:]
	} else {
		path = shortenPath(path, home)
	}
	if r := []rune(path); len(r) > 44 {
		return "…" + string(r[len(r)-43:])
	}
	return path
}

func ctxTokens(chars int) int { return (chars + 2) / 4 }

// ctxFmt writes an estimate: ~842, ~4.1k, ~46k.
func ctxFmt(tokens int) string {
	switch {
	case tokens < 1000:
		return fmt.Sprintf("~%d", tokens)
	case tokens < 10000:
		return fmt.Sprintf("~%.1fk", float64(tokens)/1000)
	}
	return fmt.Sprintf("~%dk", (tokens+500)/1000)
}

const ctxBarWidth = 10

// ctxNoteWidth is how wide a note's lines are before it goes on to the next row.
const ctxNoteWidth = 56

// wrapWords breaks s into lines of at most width characters at spaces.
func wrapWords(s string, width int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = w
		case len([]rune(cur))+1+len([]rune(w)) <= width:
			cur += " " + w
		default:
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// ctxBar is a bar of the share one part takes of the window.
func ctxBar(tokens, whole int) string {
	if whole <= 0 {
		return strings.Repeat("░", ctxBarWidth) + "    "
	}
	share := float64(tokens) / float64(whole)
	n := int(share*ctxBarWidth + 0.5)
	if tokens > 0 && n == 0 {
		n = 1
	}
	n = min(n, ctxBarWidth)
	pct := share * 100
	label := fmt.Sprintf("%2.0f%%", pct)
	if pct > 0 && pct < 1 {
		label = "<1%"
	}
	return strings.Repeat("█", n) + strings.Repeat("░", ctxBarWidth-n) + " " + fmt.Sprintf("%3s", label)
}

func ctxHint(tokens, whole int) string {
	return fmt.Sprintf("%6s  %s", ctxFmt(tokens), ctxBar(tokens, whole))
}

func sumChars(l []Sized) (n int) {
	for _, s := range l {
		n += s.Chars
	}
	return n
}

func sortedBySize(l []Sized) []Sized {
	out := append([]Sized(nil), l...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Chars != out[j].Chars {
			return out[i].Chars > out[j].Chars
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// buildContext lays the window out from what was read.
func buildContext(d ctxData) ctxView {
	var v ctxView
	// a note is as many header rows as it needs, so a narrow window shows all of it
	header := func(s string) {
		for _, ln := range wrapWords(s, ctxNoteWidth) {
			v.Items = append(v.Items, dialog.Item{Label: ln, Header: true})
		}
	}
	title := func(s string) { v.Items = append(v.Items, dialog.Item{Label: s, Header: true, Title: true}) }
	row := func(kind, name, label, hint string) {
		v.Items = append(v.Items, dialog.Item{Label: label, Hint: hint, Find: name})
		v.Rows = append(v.Rows, ctxRow{kind: kind, name: name})
	}

	switch {
	case d.Total != nil && d.Window > 0:
		pct := float64(*d.Total) * 100 / float64(d.Window)
		if d.Percent != nil { // the same figure as the mode line
			pct = *d.Percent
		}
		v.Sub = fmt.Sprintf("Pi measured %s of %s tokens in use (%s)", ctxFmt(*d.Total)[1:], ctxFmt(d.Window)[1:], sidebar.PercentText(&pct))
	case d.Total != nil:
		v.Sub = fmt.Sprintf("Pi measured %s tokens in use", ctxFmt(*d.Total)[1:])
	case d.Window > 0:
		v.Sub = fmt.Sprintf("Pi has not measured the context yet (window %s tokens)", ctxFmt(d.Window)[1:])
	default:
		v.Sub = "Pi has not measured the context yet"
	}

	sz := d.Sizes
	seen := sz != nil && sz.Seen
	whole := d.Window
	if whole <= 0 && d.Total != nil {
		whole = *d.Total
	}

	// the parts of the context, in two groups, each largest first; a part with no size goes last
	type part struct {
		name, label string
		tokens      int // -1: unknown
	}
	var every, conv []part
	if seen {
		files, skillChars, sections := sumChars(sz.Files), sumChars(sz.Skills), sumChars(sz.Sections)
		every = append(every, part{"system prompt", "System prompt", ctxTokens(max(sz.System-files-skillChars-sections-sz.Memory, 0))})
		for _, f := range sz.Files {
			every = append(every, part{"file " + f.Name, fileLabel(f.Name, d.Cwd, d.Home), ctxTokens(f.Chars)})
		}
		for _, sec := range sz.Sections {
			every = append(every, part{"section " + sec.Name, "Section " + sec.Name, ctxTokens(sec.Chars)})
		}
		every = append(every, part{"skills", fmt.Sprintf("Skills list (%d)", len(sz.Skills)), ctxTokens(skillChars)})
		if sz.Tools != nil {
			every = append(every, part{"tools", fmt.Sprintf("Tool declarations (%d)", len(sz.Tools)), ctxTokens(sumChars(sz.Tools))})
		} else {
			every = append(every, part{"tools", "Tool declarations", -1})
		}
		if sz.Memory > 0 {
			every = append(every, part{"memory", "Memory", ctxTokens(sz.Memory)})
		}
	} else if d.SkillsOK {
		n, tokens := 0, 0
		for _, sk := range d.Skills {
			if sk.Effective() && sk.ModelInvocable {
				n++
				tokens += sk.Tokens
			}
		}
		every = append(every, part{"skills", fmt.Sprintf("Skills list (%d)", n), tokens})
	}
	if d.HaveConv {
		conv = []part{
			{"prompts", "Your prompts", ctxTokens(d.Conv.Prompts)},
			{"answers", "Answers", ctxTokens(d.Conv.Answers)},
			{"results", "Tool results", ctxTokens(d.Conv.Results)},
		}
	}
	known := 0 // tokens of the parts that have a size
	emit := func(ps []part) {
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].tokens > ps[j].tokens })
		for _, p := range ps {
			if p.tokens < 0 {
				row("part", p.name, p.label, "unknown")
				continue
			}
			known += p.tokens
			row("part", p.name, p.label, ctxHint(p.tokens, whole))
		}
	}
	if len(every) > 0 {
		title("In every request · ~ is an estimate: characters ÷ 4")
		emit(every)
	}
	if len(conv) > 0 || d.Total != nil {
		title("The conversation")
		emit(conv)
	}
	if d.Total != nil {
		switch diff := *d.Total - known; {
		case diff >= 0:
			row("part", "unaccounted", "Not accounted for", ctxHint(diff, whole))
		default:
			row("part", "unaccounted", "The estimates are over Pi's total by", fmt.Sprintf("%6s", ctxFmt(-diff)))
		}
	}

	// what is missing, and why
	switch {
	case d.Support == ContextNoBridge:
		header("System prompt, context file and tool sizes need creampi's companion extension, which is not connected.")
	case d.Support == ContextOldBridge:
		header("The companion extension is older than this creampi and cannot report sizes: run `creampi install`, then restart.")
	case d.SizesErr != "":
		header("The companion did not answer: " + d.SizesErr)
	case !seen:
		header("Sizes are measured from the first request: send a message, then open this window again.")
	case sz.Tools == nil:
		header("This model's request format cannot be measured, so the tools' sizes are unknown; the difference is above.")
	}

	// each skill, then each tool, by what it adds to every request
	switch {
	case seen && len(sz.Skills) > 0:
		title(fmt.Sprintf("Skills · %d · largest first", len(sz.Skills)))
		for _, s := range sortedBySize(sz.Skills) {
			row("skill", s.Name, s.Name, fmt.Sprintf("%6s", ctxFmt(ctxTokens(s.Chars))))
		}
	case !seen && d.SkillsOK:
		var list []skills.Skill
		for _, s := range d.Skills {
			if s.Effective() && s.ModelInvocable {
				list = append(list, s)
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Tokens != list[j].Tokens {
				return list[i].Tokens > list[j].Tokens
			}
			return list[i].Name < list[j].Name
		})
		if len(list) > 0 {
			title(fmt.Sprintf("Skills · %d · largest first", len(list)))
			for _, s := range list {
				row("skill", s.Name, s.Name, fmt.Sprintf("%6s", ctxFmt(s.Tokens)))
			}
		}
	}
	if seen && len(sz.Tools) > 0 {
		title(fmt.Sprintf("Tools · %d · largest first", len(sz.Tools)))
		for _, t := range sortedBySize(sz.Tools) {
			row("tool", t.Name, t.Name, fmt.Sprintf("%6s", ctxFmt(ctxTokens(t.Chars))))
		}
	}
	return v
}

// ---- reading and showing ----

type ctxState struct {
	gen  int
	rows []ctxRow
	pick *ctxRow // a row to open after the window it leads to has read its lists
}

type ctxLoadMsg struct {
	gen  int
	data ctxData
}

// conversation size by role from Pi's own message list, in characters
func conversationSize(raw []json.RawMessage) ctxConv {
	var c ctxConv
	for _, r := range raw {
		var m struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(r, &m) != nil {
			continue
		}
		n := contentChars(m.Content)
		switch m.Role {
		case "assistant":
			c.Answers += n
		case "toolResult":
			c.Results += n
		default: // user, and the notes and summaries Pi sends in a user's place
			c.Prompts += n
		}
	}
	return c
}

// contentChars counts the text in a message's content: a string, or a list of parts whose text and
// tool-call arguments count. Pictures and reasoning are not counted.
func contentChars(raw json.RawMessage) int {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return len([]rune(s))
	}
	var parts []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return 0
	}
	n := 0
	for _, p := range parts {
		switch p.Type {
		case "text":
			n += len([]rune(p.Text))
		case "toolCall":
			n += len(p.Arguments)
		}
	}
	return n
}

// openContext opens the window at once with "measuring…" and fills it when the numbers arrive.
func (m *Model) openContext() tea.Cmd {
	m.ctx.gen++
	m.ctx.rows = nil
	m.palette = false
	m.picker = "context"
	m.OpenDialog(dialog.Frame{
		Title: "Context", Large: true,
		Items: []dialog.Item{{Label: "measuring…", Header: true}},
		Help:  "enter on a skill or tool: its switch · j/k move · esc close",
	})
	return m.contextLoad()
}

func (m *Model) contextLoad() tea.Cmd {
	be, gen := m.be, m.ctx.gen
	if be == nil {
		return nil
	}
	cwd, home, agentDir := m.cwd, m.homeDir(), m.agentDir
	set, haveSkills := m.set.set, m.set.skillsReady
	inv, cmds := m.set.skills, append(m.commands[:0:0], m.commands...)
	return func() tea.Msg {
		d := ctxData{Support: be.ContextSupport(), Home: home, Cwd: cwd}
		if r, err := be.Call(context.Background(), map[string]any{"type": "get_session_stats"}); err == nil {
			var s struct {
				Context *struct {
					Tokens  *float64 `json:"tokens"`
					Window  int      `json:"contextWindow"`
					Percent *float64 `json:"percent"`
				} `json:"contextUsage"`
			}
			if json.Unmarshal(r.Data, &s) == nil && s.Context != nil {
				d.Window, d.Percent = s.Context.Window, s.Context.Percent
				if s.Context.Tokens != nil {
					t := int(*s.Context.Tokens)
					d.Total = &t
				}
			}
		}
		if r, err := be.Call(context.Background(), map[string]any{"type": "get_messages"}); err == nil {
			var md struct {
				Messages []json.RawMessage `json:"messages"`
			}
			if json.Unmarshal(r.Data, &md) == nil {
				d.Conv, d.HaveConv = conversationSize(md.Messages), true
			}
		}
		if d.Support == ContextReady {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			sz, err := be.ContextSizes(ctx)
			cancel()
			if err != nil {
				d.SizesErr = err.Error()
			} else {
				d.Sizes = &sz
			}
		}
		if d.Sizes == nil || !d.Sizes.Seen { // creampi's own list of skills, while the companion has no request to read
			if !haveSkills {
				if set == nil {
					set = settings.Load(agentDir, cwd)
				}
				inv = skills.Discover(skills.Options{Home: home, Cwd: cwd, Set: set})
				inv.MarkLoaded(cmds, len(cmds) > 0)
			}
			d.Skills, d.SkillsOK = inv.Skills, true
		}
		return ctxLoadMsg{gen: gen, data: d}
	}
}

func (m *Model) contextLoaded(msg ctxLoadMsg) tea.Cmd {
	if msg.gen != m.ctx.gen || m.picker != "context" {
		return nil
	}
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	v := buildContext(msg.data)
	top.Items, top.Sub = v.Items, v.Sub
	m.ctx.rows = v.Rows
	if top.Cursor >= len(v.Rows) {
		top.Cursor = max(len(v.Rows)-1, 0)
	}
	return nil
}

// contextAccept is Enter: on a skill or a tool, go to its switch.
func (m *Model) contextAccept() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.ctx.rows) {
		return nil
	}
	r := m.ctx.rows[top.Cursor]
	switch r.kind {
	case "skill":
		m.picker = ""
		m.closeDialog()
		m.set.pick = &setPick{tab: setSkills, name: r.name}
		return m.openSettings(setSkills)
	case "tool":
		m.picker = ""
		m.closeDialog()
		m.set.pick = &setPick{tab: setTools, name: r.name}
		return m.openSettings(setTools)
	}
	return nil
}

// setPick is a row of a Settings tab to put the highlight on once the tab has its rows.
type setPick struct {
	tab  int
	name string
}

// applyPick moves the highlight to the picked row when the open tab has it. The pick is dropped once
// the tab has read its rows, found or not.
func (m *Model) applyPick(tab int, names []string, ready bool) (int, bool) {
	p := m.set.pick
	if p == nil || p.tab != tab {
		return 0, false
	}
	for i, n := range names {
		if n == p.name {
			m.set.pick = nil
			return i, true
		}
	}
	if ready {
		m.set.pick = nil
	}
	return 0, false
}
