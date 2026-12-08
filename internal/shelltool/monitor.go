package shelltool

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
)

// MonitorEvent is one trigger match.
type MonitorEvent struct {
	ID      int       `json:"eventId"`
	Trigger string    `json:"triggerId"`
	Line    string    `json:"line"`
	At      time.Time `json:"at"`
}

type compiled struct {
	id       string
	literal  string
	re       *regexp.Regexp
	cooldown time.Duration
	last     time.Time
}

// monitor watches one session's output for lines that match triggers.
type monitor struct {
	sessID         string
	triggers       []*compiled
	dedupe         bool
	globalCooldown time.Duration
	maxEvents      int
	stopFirst      bool

	mu         sync.Mutex
	events     []MonitorEvent
	nextID     int
	state      string // active or stopped
	stopReason string
	lastKey    string // trigger + line of the last event, for dedupe
	lastEmit   time.Time
}

// parseRegex reads a pattern, with optional /pattern/flags form (i, m, s).
func parseRegex(src string) (*regexp.Regexp, error) {
	pat, flags := src, ""
	if strings.HasPrefix(src, "/") {
		if i := strings.LastIndex(src, "/"); i > 0 {
			pat, flags = src[1:i], src[i+1:]
		}
	}
	prefix := ""
	for _, f := range flags {
		switch f {
		case 'i', 'm', 's':
			prefix += string(f)
		case 'g', 'u', 'y': // meaningless for a per-line match
		default:
			return nil, fmt.Errorf("unknown regex flag %q", string(f))
		}
	}
	if prefix != "" {
		pat = "(?" + prefix + ")" + pat
	}
	return regexp.Compile(pat)
}

// newMonitor checks a monitor configuration. Every problem is reported before
// anything starts.
func newMonitor(sessID string, m *Monitor) (*monitor, error) {
	if m == nil || len(m.Triggers) == 0 {
		return nil, fmt.Errorf("a monitor needs at least one trigger (monitor.triggers)")
	}
	mon := &monitor{sessID: sessID, dedupe: true, state: "active"}
	seen := map[string]bool{}
	for i, t := range m.Triggers {
		if strings.TrimSpace(t.ID) == "" {
			return nil, fmt.Errorf("monitor.triggers[%d] needs an id", i)
		}
		if seen[t.ID] {
			return nil, fmt.Errorf("monitor.triggers: the id %q is used twice", t.ID)
		}
		seen[t.ID] = true
		if (t.Literal == "") == (t.Regex == "") {
			return nil, fmt.Errorf("monitor.triggers[%d] (%s) needs exactly one of literal or regex", i, t.ID)
		}
		c := &compiled{id: t.ID, literal: t.Literal, cooldown: time.Duration(t.CooldownMs) * time.Millisecond}
		if t.Regex != "" {
			re, err := parseRegex(t.Regex)
			if err != nil {
				return nil, fmt.Errorf("monitor.triggers[%d] (%s): bad regex: %v", i, t.ID, err)
			}
			c.re = re
		}
		mon.triggers = append(mon.triggers, c)
	}
	if m.Persist != nil {
		mon.maxEvents, mon.stopFirst = m.Persist.MaxEvents, m.Persist.StopAfterFirstEvent
	}
	if m.Throttle != nil {
		if m.Throttle.DedupeExactLine != nil {
			mon.dedupe = *m.Throttle.DedupeExactLine
		}
		mon.globalCooldown = time.Duration(m.Throttle.CooldownMs) * time.Millisecond
	}
	return mon, nil
}

// feed checks one line against the triggers and returns the events to report.
func (m *monitor) feed(line string, now time.Time) []MonitorEvent {
	line = strings.TrimRight(ansi.Strip(line), " \t\r")
	if line == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != "active" {
		return nil
	}
	var out []MonitorEvent
	for _, t := range m.triggers {
		hit := (t.literal != "" && strings.Contains(line, t.literal)) || (t.re != nil && t.re.MatchString(line))
		if !hit {
			continue
		}
		if t.cooldown > 0 && !t.last.IsZero() && now.Sub(t.last) < t.cooldown {
			continue
		}
		if m.globalCooldown > 0 && !m.lastEmit.IsZero() && now.Sub(m.lastEmit) < m.globalCooldown {
			continue
		}
		key := t.id + "\x00" + line
		if m.dedupe && key == m.lastKey {
			continue
		}
		t.last, m.lastEmit, m.lastKey = now, now, key
		m.nextID++
		ev := MonitorEvent{ID: m.nextID, Trigger: t.id, Line: line, At: now}
		m.events = append(m.events, ev)
		out = append(out, ev)
		if m.stopFirst {
			m.state, m.stopReason = "stopped", "stopAfterFirstEvent"
			break
		}
		if m.maxEvents > 0 && len(m.events) >= m.maxEvents {
			m.state, m.stopReason = "stopped", fmt.Sprintf("reached persistence.maxEvents (%d)", m.maxEvents)
			break
		}
	}
	return out
}

func (m *monitor) stop(reason string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != "active" {
		return false
	}
	m.state, m.stopReason = "stopped", reason
	return true
}

func (m *monitor) active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state == "active"
}

// history returns events newest-first filtered like the tool's monitorEvents query.
func (m *monitor) history(limit, skip, since int, trigger string) []MonitorEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []MonitorEvent
	for i := len(m.events) - 1; i >= 0; i-- {
		e := m.events[i]
		if e.ID <= since || (trigger != "" && e.Trigger != trigger) {
			continue
		}
		all = append(all, e)
	}
	if skip > len(all) {
		skip = len(all)
	}
	all = all[skip:]
	if limit <= 0 {
		limit = 20
	}
	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

// lineSplitter turns a stream of raw output into lines. A partial last line is
// kept until its newline comes, or released by flushPartial after the output has
// paused (a prompt never ends with a newline).
type lineSplitter struct{ buf []byte }

func (l *lineSplitter) push(p []byte) []string {
	l.buf = append(l.buf, p...)
	var out []string
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		out = append(out, lastCR(string(l.buf[:i])))
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 64*1024 { // a line this long is not text worth matching
		l.buf = l.buf[len(l.buf)-4096:]
	}
	return out
}

// lastCR is what a terminal shows for a line: the text after the last carriage
// return (a progress bar rewrites its line with them), ignoring the CR that
// ends a "\r\n" line.
func lastCR(s string) string {
	s = strings.TrimRight(s, "\r")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func (l *lineSplitter) flushPartial() (string, bool) {
	if len(l.buf) == 0 {
		return "", false
	}
	s := lastCR(string(l.buf))
	l.buf = nil
	return s, true
}

// ---- running a monitor ---------------------------------------------------

const (
	monitorPoll     = 100 * time.Millisecond
	partialLineWait = 300 * time.Millisecond
)

// runMonitor reads the session's ring by offset (so it can never miss a line to a
// slow subscriber) and reports matches to the agent until the monitor stops or the
// session ends. It returns when the session has ended.
func (s *Service) runMonitor(sess *shell.Session, tr *track, mon *monitor) {
	var off int64
	var split lineSplitter
	lastData := time.Now()
	tick := time.NewTicker(monitorPoll)
	defer tick.Stop()
	report := func(evs []MonitorEvent) {
		for _, ev := range evs {
			s.cfg.Notify(Notice{CustomType: TypeMonitorEvent, SessionID: sess.ID(), Text: fmt.Sprintf(
				"Monitor event #%d from session %q (%s), trigger %q:\n%s", ev.ID, sess.Info().Name, sess.ID(), ev.Trigger, ev.Line)})
		}
		mon.mu.Lock()
		stopped, why := mon.state == "stopped", mon.stopReason
		mon.mu.Unlock()
		if stopped && len(evs) > 0 {
			s.cfg.Notify(Notice{CustomType: TypeMonitorLifecycle, SessionID: sess.ID(), Text: fmt.Sprintf(
				"Monitor for session %q (%s) stopped: %s. The session itself keeps running; dismiss it with dismissBackground when it is no longer needed.", sess.Info().Name, sess.ID(), why)})
		}
	}
	drain := func() {
		data, end, _ := sess.Ring().Since(off)
		off = end
		if len(data) > 0 {
			lastData = time.Now()
			for _, line := range split.push(data) {
				report(mon.feed(line, time.Now()))
			}
		}
	}
	for {
		select {
		case <-sess.Done():
			drain()
			if line, ok := split.flushPartial(); ok {
				report(mon.feed(line, time.Now()))
			}
			s.monitorEnded(sess, tr, mon)
			return
		case <-tick.C:
			drain()
			if time.Since(lastData) >= partialLineWait {
				if line, ok := split.flushPartial(); ok {
					report(mon.feed(line, time.Now()))
				}
			}
		}
	}
}

func (s *Service) monitorEnded(sess *shell.Session, tr *track, mon *monitor) {
	_, suppressed := tr.why()
	wasActive := mon.stop("session ended")
	if suppressed {
		return
	}
	info := sess.Info()
	mon.mu.Lock()
	n := len(mon.events)
	mon.mu.Unlock()
	state := "was still watching"
	if !wasActive {
		state = "had already stopped"
	}
	tail := sess.Output(shell.Query{Lines: 15, MaxChars: 2000})
	body := fmt.Sprintf("Monitored session %q (%s) ended (exit code %d). The monitor %s; it reported %d event%s.", info.Name, info.ID, info.ExitCode, state, n, map[bool]string{true: "", false: "s"}[n == 1])
	if tail.Text != "" {
		body += "\n\nLast output:\n" + tail.Text
	}
	s.cfg.Notify(Notice{CustomType: TypeMonitorLifecycle, SessionID: info.ID, Text: body})
}
