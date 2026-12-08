package app

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// Notifications are what Pi, its extensions and creampi itself announce: updates, skills defined twice, a cwd that
// is too large, and the like. They are kept out of the conversation, in a list that /notifications opens; the
// header (or the sidebar) shows how many arrived since the list was last looked at.

// notification is one entry. The same level and text again is counted, not listed twice.
type notification struct {
	level  string // info, warning or error
	text   string
	count  int
	at     time.Time
	unread bool
}

// maxNotifications is how many entries are kept; the oldest go first.
const maxNotifications = 200

// notifications are the entries, oldest first.
type notifications struct {
	list []notification
}

// unread is how many entries arrived, or came again, since the list was last looked at.
func (n *notifications) unread() int {
	c := 0
	for _, e := range n.list {
		if e.unread {
			c++
		}
	}
	return c
}

func (n *notifications) markRead() {
	for i := range n.list {
		n.list[i].unread = false
	}
}

// cleanNotice is a notice's text as it is kept: no colour codes or control characters, no trailing space.
func cleanNotice(text string) string {
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= ' ' && r != 0x7f {
			return r
		}
		return -1
	}, ansi.Strip(text))
	return strings.TrimRight(text, " \n")
}

func noticeLevel(level string) string {
	if level == "warning" || level == "error" {
		return level
	}
	return "info"
}

// announce keeps a notice from Pi, an extension or creampi in the notifications list. A warning or an error also
// shows as a toast in a chat, so it is seen at once; an info notice is only counted. The start screen says how
// many there are itself, so it does not toast.
func (m *Model) announce(level, text string) tea.Cmd {
	text = cleanNotice(m.scrub(text))
	if strings.TrimSpace(text) == "" {
		return nil
	}
	level = noticeLevel(level)
	m.addNotification(level, text)
	if (level == "warning" || level == "error") && !m.showLanding() {
		return m.showToastKind(strings.Join(strings.Fields(text), " ")+"  · /notifications", level)
	}
	return nil
}

// announceOnce is announce for a notice that may be raised again: a repeat is counted without a second toast.
func (m *Model) announceOnce(level, text string) tea.Cmd {
	clean := cleanNotice(m.scrub(text))
	for _, n := range m.ntf.list {
		if n.level == noticeLevel(level) && n.text == clean {
			return nil
		}
	}
	return m.announce(level, text)
}

func (m *Model) addNotification(level, text string) {
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	keep := m.notificationAt() // the highlighted entry stays highlighted when the rows shift
	e := notification{level: level, text: text, count: 1, at: now, unread: true}
	for i, n := range m.ntf.list {
		if n.level == level && n.text == text {
			e.count = n.count + 1
			m.ntf.list = append(m.ntf.list[:i:i], m.ntf.list[i+1:]...) // it moves to the newest
			break
		}
	}
	m.ntf.list = append(m.ntf.list, e)
	if len(m.ntf.list) > maxNotifications {
		m.ntf.list = append([]notification(nil), m.ntf.list[len(m.ntf.list)-maxNotifications:]...)
	}
	m.refreshNotifications(keep)
}

// notificationsWorst is the most serious level among the unread entries.
func (m *Model) notificationsWorst() string {
	worst := "info"
	for _, n := range m.ntf.list {
		if !n.unread {
			continue
		}
		switch n.level {
		case "error":
			return "error"
		case "warning":
			worst = "warning"
		}
	}
	return worst
}

// notificationsBadge is the header's count of unread notifications, in the colour of the worst; "" when none.
func (m *Model) notificationsBadge() string {
	if m.ntf.unread() == 0 {
		return ""
	}
	st := m.styles.Info
	switch m.notificationsWorst() {
	case "error":
		st = m.styles.Err
	case "warning":
		st = m.styles.Warn
	}
	return st.Render(fmt.Sprintf("◆ %d", m.ntf.unread()))
}

// notificationsLine is the sidebar's line under the session: the unread count, which opens the list.
func (m *Model) notificationsLine() (sidebar.Line, bool) {
	if m.ntf.unread() == 0 {
		return sidebar.Line{}, false
	}
	kind := sidebar.KindUntracked
	switch m.notificationsWorst() {
	case "error":
		kind = sidebar.KindError
	case "warning":
		kind = sidebar.KindWarning
	}
	return sidebar.Line{Text: "◆ " + plural2(m.ntf.unread(), "notification"), Kind: kind, Ref: "view:notifications"}, true
}

// notificationRows are the entries newest first, filtered by text.
func (m *Model) notificationRows(filter string) []notification {
	q := strings.ToLower(strings.TrimSpace(filter))
	var out []notification
	for i := len(m.ntf.list) - 1; i >= 0; i-- {
		n := m.ntf.list[i]
		if q == "" || strings.Contains(strings.ToLower(n.text), q) || strings.Contains(n.level, q) {
			out = append(out, n)
		}
	}
	return out
}

func (n notification) mark() string {
	switch n.level {
	case "error":
		return "✗"
	case "warning":
		return "!"
	}
	return "·"
}

// copyText is the entry as it is copied: the level, the text, and how often it came.
func (n notification) copyText() string {
	s := "[" + n.level + "] " + n.text
	if n.count > 1 {
		s += fmt.Sprintf(" (×%d)", n.count)
	}
	return s
}

func (m *Model) notificationsFrame(filter string, cursor int) dialog.Frame {
	f := dialog.Frame{
		Title: "Notifications", Large: true, ShowFilter: true, Filter: filter,
		Help: "j/k move · y copy · Y copy all · / search · esc close",
	}
	rows := m.notificationRows(filter)
	for _, n := range rows {
		hint := n.level
		if n.count > 1 {
			hint = fmt.Sprintf("×%d %s", n.count, n.level)
		}
		f.Items = append(f.Items, dialog.Item{Label: n.mark() + " " + strings.Join(strings.Fields(n.text), " "), Hint: hint})
	}
	if len(rows) == 0 {
		msg := "no notifications"
		if filter != "" {
			msg = "nothing matches"
		}
		f.Items = append(f.Items, dialog.Item{Label: msg, Header: true})
		return f
	}
	if cursor >= 0 && cursor < len(rows) {
		n := rows[cursor]
		f.Preview = append(strings.Split(n.text, "\n"), "", fmt.Sprintf("%s · %s", n.level, n.at.Format("15:04:05")))
		if n.count > 1 {
			f.Preview[len(f.Preview)-1] += fmt.Sprintf(" · %d times", n.count)
		}
	}
	return f
}

// notificationsOnTop is true while the notifications window is the dialog in front: not covered by an extension's
// question, which leaves the picker as it was.
func (m *Model) notificationsOnTop() bool {
	top := m.dialogs.Top()
	return top != nil && m.picker == "notifications" && m.extCur == nil && !top.Input && top.Title == "Notifications"
}

// notificationAt is the highlighted entry, or nil.
func (m *Model) notificationAt() *notification {
	if !m.notificationsOnTop() {
		return nil
	}
	top := m.dialogs.Top()
	rows := m.notificationRows(top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return nil
	}
	return &rows[top.Cursor]
}

// openNotifications is /notifications: the list, newest first. Opening it marks every entry read.
func (m *Model) openNotifications() tea.Cmd {
	m.palette = false
	m.picker = "notifications"
	m.ntf.markRead()
	m.OpenDialog(m.notificationsFrame("", 0))
	return nil
}

// refreshNotifications rebuilds the open list after a move, a search or a new entry. keep, when given, is the
// entry to leave highlighted.
func (m *Model) refreshNotifications(keep ...*notification) {
	if !m.notificationsOnTop() {
		return
	}
	top := m.dialogs.Top()
	m.ntf.markRead() // it arrived while the list was in view
	rows := m.notificationRows(top.Filter)
	cur := top.Cursor
	if len(keep) > 0 && keep[0] != nil {
		for i, n := range rows {
			if n.level == keep[0].level && n.text == keep[0].text {
				cur = i
			}
		}
	}
	if cur >= len(rows) {
		cur = 0
	}
	next := m.notificationsFrame(top.Filter, cur)
	top.Items, top.Preview, top.Cursor = next.Items, next.Preview, cur
}

// notificationsKey is y or Enter (copy the highlighted entry) and Y (copy every entry shown).
func (m *Model) notificationsKey(k string) (tea.Cmd, bool) {
	top := m.dialogs.Top()
	if !m.notificationsOnTop() || top.Searching {
		return nil, false
	}
	rows := m.notificationRows(top.Filter)
	switch k {
	case "y", "enter":
		if top.Cursor < 0 || top.Cursor >= len(rows) {
			return nil, true
		}
		return m.copyText(rows[top.Cursor].copyText()), true
	case "Y":
		if len(rows) == 0 {
			return nil, true
		}
		var all []string
		for _, n := range rows {
			all = append(all, n.copyText())
		}
		return m.copyText(strings.Join(all, "\n\n")), true
	}
	return nil, false
}
