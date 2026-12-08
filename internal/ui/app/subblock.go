package app

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// The pinned subagent block above the prompt. It lists this
// session's background children one to a line: a mark that turns while the child runs, its name,
// what it is doing now, how long it has run and what it has spent. A child that ends stays for a
// moment with how it ended, so a run is not just gone.

const (
	subBlockMax   = 8                // most rows the block ever takes
	subHoldDone   = 10 * time.Second // how long a child that ended well stays
	subHoldFailed = 30 * time.Second // and one that failed or was stopped
	subPollEvery  = time.Second      // how often the children's status files are read while the block shows
	subNameMax    = 24               // widest the name column gets
	subTimeW      = 6                // "12m05s"
	subTokW       = 6                // "56.3k"
)

// subLinger is a child the snapshot no longer lists as going. until is zero while how it ended is
// not known yet: the snapshot drops a finished run at once and its status file is read a moment later.
type subLinger struct {
	card  subagents.Card
	until time.Time
	tries int
}

type subLoadMsg struct {
	file     string
	statuses []subagents.Status
}

type subTickMsg struct{}

// subStatuses is every status file creampi has read. The fleet window reads every run and the block
// only the ones that can still be going, so the window's read stands alone when it is the later one;
// when the block's is (it reads while the window is closed), its runs replace the window's copies.
func (m *Model) subStatuses() []subagents.Status {
	if len(m.subs.statuses) == 0 || (!m.fleet.readAt.IsZero() && !m.subs.readAt.After(m.fleet.readAt)) {
		return m.fleet.statuses
	}
	mine := map[string]bool{}
	for _, st := range m.subs.statuses {
		mine[st.RunID] = true
	}
	out := make([]subagents.Status, 0, len(m.fleet.statuses)+len(m.subs.statuses))
	for _, st := range m.fleet.statuses {
		if !mine[st.RunID] {
			out = append(out, st)
		}
	}
	return append(out, m.subs.statuses...)
}

// subCards is this session's running children. Foreground runs are not listed:
// their tool row already shows them.
func (m *Model) subCards() []subagents.Card {
	return m.subs.snap.Cards(m.subStatuses(), m.now())
}

// subRows is what the block lists: the children that need the user first, then the others that are
// going, then the ones that have just ended.
func (m *Model) subRows() []subagents.Card {
	rows := m.subCards()
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].State == "attention" && rows[j].State != "attention" })
	now := m.now()
	for _, l := range m.subs.linger {
		if l.until.IsZero() || now.Before(l.until) {
			rows = append(rows, l.card)
		}
	}
	return rows
}

// subNote keeps the children that have just left the snapshot, so the block can say how each ended.
// It runs on every snapshot and after every read of the status files.
func (m *Model) subNote() {
	if file := m.openFile(); file != m.subs.file { // another session: its children are not this one's
		m.subs.file, m.subs.prev, m.subs.linger, m.subs.statuses, m.subs.readAt = file, nil, nil, nil, time.Time{}
	}
	now := m.now()
	cur, runs := map[string]subagents.Card{}, map[string]bool{}
	for _, c := range m.subCards() {
		cur[c.Key], runs[c.RunID] = c, true
	}
	// going reports whether a card is still listed. A run is first listed alone and a moment later
	// with itself as its only step, under another key: that is the same child, not one that left.
	going := func(c subagents.Card) bool {
		_, ok := cur[c.Key]
		return ok || (c.Key == c.RunID && runs[c.RunID])
	}
	var keep []subLinger
	for _, l := range m.subs.linger {
		if going(l.card) {
			continue // resumed: it is listed as going again
		}
		card, ended := m.subs.snap.Final(l.card, m.subStatuses(), now)
		switch {
		case ended && l.until.IsZero():
			l.card, l.until = card, now.Add(subHold(card.State))
		case ended:
			l.card = card // its status file may arrive after the snapshot said it ended, with what it said last
		case l.until.IsZero():
			if l.tries++; l.tries > 3 {
				continue // nothing says how it ended: do not guess
			}
		}
		if !l.until.IsZero() && !now.Before(l.until) {
			continue
		}
		keep = append(keep, l)
	}
	for _, c := range m.subs.prev {
		if going(c) {
			continue
		}
		l := subLinger{card: c}
		if card, ok := m.subs.snap.Final(c, m.subStatuses(), now); ok {
			l.card, l.until = card, now.Add(subHold(card.State))
		}
		keep = append(keep, l)
	}
	m.subs.prev, m.subs.linger = cur, keep
}

func subHold(state string) time.Duration {
	if state == "done" {
		return subHoldDone
	}
	return subHoldFailed
}

// subWatching reports whether the block has anything to keep current.
func (m *Model) subWatching() bool {
	if len(m.subs.linger) > 0 {
		return true
	}
	for _, r := range m.subs.snap.Runs {
		if r.Active() {
			return true
		}
	}
	return false
}

// subPoll reads the status files of the runs that can still be going, off the UI goroutine. One read
// is in flight at a time, and the next is asked for a second after the last one arrived.
func (m *Model) subPoll() tea.Cmd {
	if m.subs.polling || !m.subWatching() {
		return nil
	}
	m.subs.polling = true
	since := m.now()
	for _, r := range m.subs.snap.Runs {
		if r.Active() && !r.Started.IsZero() && r.Started.Before(since) {
			since = r.Started
		}
	}
	for _, l := range m.subs.linger {
		if !l.card.Started.IsZero() && l.card.Started.Before(since) {
			since = l.card.Started
		}
	}
	root, file := m.subTempRoot(), m.openFile()
	since = since.Add(-time.Minute)
	return func() tea.Msg { return subLoadMsg{file: file, statuses: subagents.ReadStatusesSince(root, since)} }
}

func (m *Model) subLoaded(msg subLoadMsg) tea.Cmd {
	if msg.file == m.openFile() {
		m.subs.statuses, m.subs.readAt = msg.statuses, time.Now()
	}
	m.subNote()
	if !m.subWatching() {
		m.subs.polling = false
		return nil
	}
	return m.after(subPollEvery, func() tea.Msg { return subTickMsg{} })
}

func (m *Model) subTick() tea.Cmd {
	m.subs.polling = false
	m.subNote() // a child whose moment is over leaves even when nothing else changed
	return m.subPoll()
}

// subAnimating reports whether the block shows a turning mark, which needs the animation clock.
func (m *Model) subAnimating() bool {
	if m.reduced || m.subBlockRows() < 2 {
		return false
	}
	for _, c := range m.subCards() {
		if c.State == "running" {
			return true
		}
	}
	return false
}

// subBlockRows is how many rows the block takes. It must equal what subBlock draws.
func (m *Model) subBlockRows() int {
	n := len(m.subRows())
	if n == 0 || m.showLanding() {
		return 0
	}
	room := m.h - 6 // chat keeps at least 3, plus editor, status and help
	if room < 2 {
		return 0
	}
	cap := min(subBlockMax, room/3)
	if cap < 1 {
		cap = 1
	}
	if m.subRowOnScreen() {
		return 1
	}
	return min(1+n, cap)
}

// subBlockShown reports whether the block is on screen, in which case the status line does not
// repeat its counts.
func (m *Model) subBlockShown() bool { return m.subBlockRows() > 0 }

// subRowOnScreen reports whether a running foreground subagent row is inside the
// chat view, in which case the block stays compact to avoid repeating it.
func (m *Model) subRowOnScreen() bool {
	for _, it := range m.list.Visible() {
		row, ok := it.(*chat.ToolRow)
		if ok && row.Name == "subagent" && row.Status < chat.ToolOK {
			return true
		}
	}
	return false
}

// subBlock draws the block. It returns exactly subBlockRows lines.
func (m *Model) subBlock(width int) []string {
	rows := m.subBlockRows()
	if rows == 0 {
		return nil
	}
	cards := m.subRows()
	width = max(width, 1)
	out := []string{m.subHead(cards, width)}
	if rows == 1 {
		return out
	}
	shown := cards
	if 1+len(cards) > rows { // the last row says how many are not listed
		shown = cards[:rows-2]
	}
	nameW := 0
	for _, c := range shown {
		nameW = max(nameW, ansi.StringWidth(c.Name))
	}
	nameW = min(nameW, subNameMax, max(width/4, 8))
	now := m.now()
	for _, c := range shown {
		out = append(out, m.subLine(c, nameW, width, now))
	}
	if len(shown) < len(cards) {
		out = append(out, ansi.Truncate(m.styles.Muted.Render(fmt.Sprintf("   +%d more", len(cards)-len(shown))), width, "…"))
	}
	for len(out) < rows {
		out = append(out, "")
	}
	return out[:rows]
}

// subHead is the block's title line: the name, the counts by state, a rule to the edge and, when it
// fits, what the children have spent and the key that opens the fleet window.
// "Subagents · 3 running · 1 needs attention ───────────── 3.7k tok · ctrl+f".
func (m *Model) subHead(cards []subagents.Card, width int) string {
	st := &m.styles
	n := map[string]int{}
	tok := 0
	for _, c := range cards {
		n[c.State]++
		tok += c.Tokens
	}
	sep := st.Muted.Render(" · ")
	head, plain := st.Base.Bold(true).Render("Subagents"), "Subagents"
	add := func(count int, word string, style func(...string) string) {
		if count == 0 {
			return
		}
		s := fmt.Sprintf("%d %s", count, word)
		head, plain = head+sep+style(s), plain+" · "+s
	}
	add(n["attention"], oneOrMany(n["attention"], "needs attention", "need attention"), st.Warn.Render)
	add(n["running"], "running", st.Subtle.Render)
	add(n["queued"], "queued", st.Muted.Render)
	add(n["failed"], "failed", st.Err.Render)
	add(n["stopped"], "stopped", st.Muted.Render)
	add(n["done"], "done", st.Muted.Render)
	if ansi.StringWidth(plain) >= width {
		return ansi.Truncate(head, width, "…")
	}
	tail := "ctrl+f"
	if tok > 0 {
		tail = subTok(tok) + " tok · " + tail
	}
	room := width - ansi.StringWidth(plain) - 1
	if ansi.StringWidth(tail)+4 > room { // no room for a rule and the tail: the rule alone
		return head + " " + theme.RuleFill(room, st)
	}
	return head + " " + theme.RuleFill(room-ansi.StringWidth(tail)-1, st) + " " + st.Muted.Render(tail)
}

func oneOrMany(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// subLine is one child: " ⠹ name   what it is doing now          1m24s  1.6k". The time and the tokens
// keep their columns, the name column is as wide as the widest name shown, and what is left is for
// the activity. A narrow terminal drops the tokens, then the activity.
func (m *Model) subLine(c subagents.Card, nameW, width int, now time.Time) string {
	st := &m.styles
	mark, nameStyle := st.Muted.Render("·"), st.Base
	switch c.State {
	case "running":
		mark = m.clock.Spinner()
	case "attention":
		mark, nameStyle = st.Warn.Render("!"), st.Warn
	case "done":
		mark, nameStyle = st.OK.Render("✓"), st.Subtle
	case "failed":
		mark, nameStyle = st.Err.Render("×"), st.Subtle
	case "stopped":
		mark, nameStyle = st.Muted.Render("■"), st.Subtle
	}
	name := ansi.Truncate(c.Name, nameW, "…")
	left := " " + mark + " " + nameStyle.Render(name) + strings.Repeat(" ", max(nameW-ansi.StringWidth(name), 0))
	leftW := 3 + nameW

	end := now
	if !c.Ended.IsZero() {
		end = c.Ended
	}
	age := ""
	if c.State != "queued" { // a queued child has not started
		age = subDur(end.Sub(c.Started))
	}
	right, rightW := st.Muted.Render(fmt.Sprintf("%*s", subTimeW, age)), subTimeW
	if width >= 50 {
		tok := ""
		if c.Tokens > 0 {
			tok = subTok(c.Tokens)
		}
		right, rightW = right+st.Faint.Render(fmt.Sprintf("%*s", subTokW, tok)), rightW+subTokW
	}
	if leftW+1+rightW > width { // not even the time fits: the name alone
		return ansi.Truncate(left, width, "…")
	}
	mid := width - leftW - rightW - 3
	if mid < 8 {
		return left + strings.Repeat(" ", width-leftW-rightW) + right
	}
	act := ansi.Truncate(m.subActivity(c), mid, "…")
	return left + "  " + act + strings.Repeat(" ", mid-ansi.StringWidth(act)+1) + right
}

// subActivity is what a child is doing, or how it ended: the tool it last called and on what, else
// what it last said, else its task.
func (m *Model) subActivity(c subagents.Card) string {
	st := &m.styles
	said := m.scrub(plainSaid.Replace(c.Output))
	with := func(word string, style func(...string) string) string {
		if said == "" {
			return style(word)
		}
		return style(word) + st.Muted.Render(" · "+said)
	}
	switch c.State {
	case "attention":
		return with("needs attention", st.Warn.Render)
	case "done":
		return with("done", st.OK.Render)
	case "failed":
		return with("failed", st.Err.Render)
	case "stopped":
		return st.Muted.Render("stopped")
	case "queued":
		return st.Muted.Render("queued")
	}
	switch {
	case c.Tool != "":
		if args := m.scrub(tildeHome(c.ToolArgs)); args != "" {
			return st.ToolName.Render(c.Tool) + " " + st.Subtle.Render(args)
		}
		return st.ToolName.Render(c.Tool)
	case said != "":
		return st.Subtle.Render(said)
	case c.Task != "":
		return st.Muted.Render(m.scrub(c.Task))
	}
	return st.Muted.Render("starting…")
}

// plainSaid takes the Markdown marks out of a line a child wrote: on one row they are only noise.
var plainSaid = strings.NewReplacer("**", "", "__", "", "`", "")

// tildeHome writes the home folder as "~" wherever it appears in a tool's arguments.
func tildeHome(s string) string {
	home, err := os.UserHomeDir()
	if err != nil || len(home) < 2 {
		return s
	}
	return strings.ReplaceAll(s, home, "~")
}

// subDur is an elapsed time in at most six columns: "45s", "1m24s", "2h05m".
func subDur(d time.Duration) string {
	s := int(max(d, 0).Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
}

// subTok is a token count in at most five columns: "986", "1.6k", "56.3k", "1.2M".
func subTok(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// subBlockText joins the block for the region above the prompt.
func (m *Model) subBlockText(width int) string {
	return strings.Join(m.subBlock(width), "\n")
}
