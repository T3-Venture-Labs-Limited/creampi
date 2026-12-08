package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/usage"
)

// The usage window (/usage): one entry per provider the user is signed in to and creampi can
// read, with a bar for each limit and when it resets. Each provider loads and fails on its own;
// results are kept for the session and refreshed in the background once they are a minute old.

const (
	usageStale   = 60 * time.Second // a kept result older than this is refreshed when the window opens
	usageTick    = 20 * time.Second // how often an open window checks for stale results
	usageTimeout = 25 * time.Second // pi auth (10s) plus the request (10s), with some slack
)

// usageProv is one provider the window may show.
type usageProv struct {
	id, name, console string
	load              func(ctx context.Context) usage.Result
}

// usageEntry is what the window knows about one provider.
type usageEntry struct {
	res     usage.Result
	has     bool // a result has arrived at least once
	good    bool // res.Report holds a real reading (not an error)
	report  usage.Report
	err     error     // the latest failure, shown beside an older good reading or alone
	at      time.Time // when the latest answer arrived
	loading bool
	gone    bool // Pi holds no sign-in for it: no entry
}

type usageWin struct {
	scroll int
	gen    int
	// geometry of the last draw, for paging
	bodyH int
}

type usageMsg struct {
	id  string
	res usage.Result
}

type usageTickMsg struct{ gen int }

func (m *Model) debugf(format string, args ...any) {
	if m.DebugLog != nil {
		m.DebugLog.Printf(format, args...)
	}
}

// usageProviders lists what the window may show, readers first.
func (m *Model) usageProviders() []usageProv {
	if m.usageProvs != nil {
		return m.usageProvs
	}
	bin := m.piPath
	if bin == "" {
		bin, _ = exec.LookPath("pi")
	}
	loader := usage.Loader{Auth: usage.PiAuth{Path: bin, Env: pi.ChildEnv(os.Environ()), Dir: m.cwd, Log: m.debugf}}
	var out []usageProv
	for _, r := range usage.Readers() {
		out = append(out, usageProv{id: r.ID(), name: r.Name(), console: r.Console(),
			load: func(ctx context.Context) usage.Result { return loader.Load(ctx, r) }})
	}
	for _, u := range usage.NoReader {
		out = append(out, usageProv{id: u.PiID, name: u.Label, console: u.URL,
			load: func(ctx context.Context) usage.Result { return loader.LoadUnsupported(ctx, u) }})
	}
	return out
}

// openUsage opens the window at once, showing kept results, and loads what is missing or stale.
func (m *Model) openUsage() tea.Cmd {
	m.closeDialogsForViewer()
	m.us = &usageWin{}
	m.us.gen++
	if m.usageData == nil {
		m.usageData = map[string]*usageEntry{}
	}
	return tea.Batch(m.usageRefresh(false), m.usageSchedule())
}

func (m *Model) closeUsage() { m.us = nil }

// usageRefresh loads every provider (force) or only the ones never loaded or older than a minute.
func (m *Model) usageRefresh(force bool) tea.Cmd {
	now := m.now()
	var cmds []tea.Cmd
	for _, p := range m.usageProviders() {
		e := m.usageData[p.id]
		if e == nil {
			e = &usageEntry{}
			m.usageData[p.id] = e
		}
		if e.loading || (!force && e.has && now.Sub(e.at) < usageStale) {
			continue
		}
		e.loading = true
		load, id := p.load, p.id
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), usageTimeout)
			defer cancel()
			return usageMsg{id: id, res: load(ctx)}
		})
	}
	return tea.Batch(cmds...)
}

// usageSchedule checks again in a while, so a window left open keeps its numbers fresh.
func (m *Model) usageSchedule() tea.Cmd {
	if m.us == nil {
		return nil
	}
	gen := m.us.gen
	return m.after(usageTick, func() tea.Msg { return usageTickMsg{gen: gen} })
}

func (m *Model) usageTick(msg usageTickMsg) tea.Cmd {
	if m.us == nil || msg.gen != m.us.gen {
		return nil
	}
	return tea.Batch(m.usageRefresh(false), m.usageSchedule())
}

// usageDone takes one provider's answer. It works whether or not the window is open, so a
// result that arrives after Esc is still kept for the next time.
func (m *Model) usageDone(msg usageMsg) tea.Cmd {
	e := m.usageData[msg.id]
	if e == nil {
		e = &usageEntry{}
		if m.usageData == nil {
			m.usageData = map[string]*usageEntry{}
		}
		m.usageData[msg.id] = e
	}
	e.loading, e.has, e.at, e.res = false, true, m.now(), msg.res
	e.gone = msg.res.State == usage.CredNone && msg.res.Err == nil
	switch {
	case e.gone:
		e.good, e.err, e.report = false, nil, usage.Report{}
	case msg.res.Err == nil:
		e.good, e.err, e.report = true, nil, msg.res.Report
	default:
		e.err = msg.res.Err // an older good reading stays on screen beside this
		if msg.res.State == usage.CredExpired {
			e.good, e.report = false, usage.Report{}
		}
	}
	return nil
}

// ---- keys and mouse ----

func (m *Model) usageKey(msg tea.KeyPressMsg) tea.Cmd {
	u := m.us
	page := max(u.bodyH-1, 1)
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.closeUsage()
	case "r":
		return m.usageRefresh(true)
	case "j", "down":
		u.scroll++
	case "k", "up":
		u.scroll = max(u.scroll-1, 0)
	case "pgdown", "space", "ctrl+d":
		u.scroll += page
	case "pgup", "ctrl+u":
		u.scroll = max(u.scroll-page, 0)
	case "g", "home":
		u.scroll = 0
	case "G", "end":
		u.scroll = 1 << 30
	}
	return nil
}

func (m *Model) usageMouse(msg tea.MouseMsg) tea.Cmd {
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		if d := wheelDir(msg.Mouse()) * wheelLines; d != 0 {
			m.us.scroll = max(m.us.scroll+d, 0)
		}
	}
	return nil
}

// ---- drawing ----

// relTime writes how long until t: "2h 10m", "6d 11h", "45m", "under a minute".
func relTime(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
}

// ageText writes how old a result is, or "" while it is fresh.
func ageText(d time.Duration) string {
	if d < usageStale {
		return ""
	}
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours())/24)
}

// bar draws a bar of width w for a percentage, filled in a colour that warns as it fills.
func (m *Model) bar(pct float64, w int) string {
	st := &m.styles
	filled := int(pct/100*float64(w) + 0.5)
	if pct > 0 && filled == 0 {
		filled = 1
	}
	filled = min(max(filled, 0), w)
	style := st.Primary
	switch {
	case pct >= 90:
		style = st.Err
	case pct >= 70:
		style = st.Warn
	}
	return style.Render(strings.Repeat("█", filled)) + st.Faint.Render(strings.Repeat("░", w-filled))
}

// usageLines is the window's content at width cw: one block per provider that has an entry.
func (m *Model) usageLines(cw int) []string {
	st := &m.styles
	now := m.now()
	provs := m.usageProviders()
	nameW := 8
	for _, p := range provs {
		if e := m.usageData[p.id]; e != nil && e.good {
			for _, w := range e.report.Windows {
				nameW = max(nameW, min(ansi.StringWidth(w.Name), 14))
			}
		}
	}
	barW := min(max(cw-2-nameW-1-1-4-2-18, 6), 24)
	var out []string
	pending, shown := 0, 0
	for _, p := range provs {
		e := m.usageData[p.id]
		switch {
		case e == nil || (!e.has && e.loading):
			pending++
			out = append(out, "", st.Base.Bold(true).Render(p.name)+st.Faint.Render("  loading…"))
			shown++
			continue
		case e.gone:
			continue
		case !e.has:
			continue
		}
		shown++
		head := st.Base.Bold(true).Render(p.name)
		if e.good && e.report.Plan != "" {
			head += st.Faint.Render(" · " + e.report.Plan)
		}
		if age := ageText(now.Sub(e.at)); age != "" {
			head += st.Faint.Render(" · " + age)
		}
		if e.loading {
			head += st.Faint.Render(" · refreshing…")
			pending++
		}
		out = append(out, "", ansi.Truncate(head, cw, "…"))
		if !e.good {
			out = append(out, "  "+m.usageErr(e.err))
			continue
		}
		rep := e.report
		if rep.Note != "" {
			out = append(out, "  "+st.Muted.Render(rep.Note))
			if rep.Console != "" {
				out = append(out, "  "+st.Faint.Render(rep.Console))
			}
			continue
		}
		for _, w := range rep.Windows {
			name := ansi.Truncate(w.Name, nameW, "…")
			line := "  " + st.Subtle.Render(padTo(name, nameW)) + " "
			if w.HasPercent {
				line += m.bar(w.Percent, barW) + " " + st.Base.Render(fmt.Sprintf("%3.0f%%", w.Percent))
			} else {
				line += strings.Repeat(" ", barW) + "     "
			}
			if !w.ResetsAt.IsZero() {
				if d := w.ResetsAt.Sub(now); d > 0 {
					line += "  " + st.Faint.Render("resets in "+relTime(d))
				} else {
					line += "  " + st.Faint.Render("reset due")
				}
			}
			out = append(out, ansi.Truncate(line, cw, "…"))
			if w.Detail != "" {
				out = append(out, ansi.Truncate("  "+strings.Repeat(" ", nameW+1)+st.Faint.Render(w.Detail), cw, "…"))
			}
		}
		for _, ln := range rep.Lines {
			out = append(out, ansi.Truncate("  "+st.Faint.Render(ln), cw, "…"))
		}
		if e.err != nil {
			out = append(out, "  "+st.Faint.Render("refresh failed: "+e.err.Error()))
		}
	}
	if shown == 0 {
		return []string{"", st.Muted.Render("Nothing to show: no sign-in with a readable usage was found."), st.Faint.Render("Sign in to a provider with /login.")}
	}
	if len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	_ = pending
	return out
}

// usageErr is the reason an entry has no reading.
func (m *Model) usageErr(err error) string {
	st := &m.styles
	msg := "could not read usage"
	if err != nil {
		msg = err.Error()
	}
	style := st.Err
	if err == usage.ErrExpired || err == usage.ErrTimeout || err == usage.ErrNetwork {
		style = st.Warn
	}
	return style.Render("✗ " + msg)
}

// usageLayer draws the window centred over the screen.
func (m *Model) usageLayer() *lipgloss.Layer {
	u := m.us
	if u == nil {
		return nil
	}
	st := &m.styles
	boxW := min(m.w-2, 96)
	cw := max(boxW-4, 20) // the border takes 2 columns and the padding 2
	lines := m.usageLines(cw)
	bodyH := max(min(len(lines), m.overlayBodyRows(9)), 1) // leaves the mode line and a margin
	u.bodyH = bodyH
	u.scroll = min(max(u.scroll, 0), max(len(lines)-bodyH, 0))
	view := lines[u.scroll:min(u.scroll+bodyH, len(lines))]
	for len(view) < bodyH {
		view = append(view, "")
	}
	if u.scroll > 0 {
		view[0] = ansi.Truncate(view[0], max(cw-10, 4), "") + st.Faint.Render(" ↑ more")
	}
	if u.scroll+bodyH < len(lines) {
		view[bodyH-1] = ansi.Truncate(view[bodyH-1], max(cw-10, 4), "") + st.Faint.Render(" ↓ more")
	}
	box := m.overlayBox(st.Primary.Bold(true).Render("Usage"), view, "j/k scroll · r refresh · esc close", boxW, cw)
	bw, bh := lipgloss.Size(box)
	return lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-bh)/2, 0)).Z(25)
}
