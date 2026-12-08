package shelltool

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
)

// handsFreeTick sends a progress update when the session has gone quiet since
// the last one, or when the update interval has passed, and there is something
// new to say. Content is the new output, cut to the per-update limit and to the
// total budget; when the budget is gone updates carry no content.
func (s *Service) handsFreeTick(sess *shell.Session, tr *track) {
	tr.mu.Lock()
	interval, last := tr.hfInterval, tr.hfLast
	tr.mu.Unlock()
	end := sess.Ring().End()
	fresh := end != tr.hfEnd
	quiet := sess.State() == shell.Quiet
	if !quiet {
		tr.hfSentQuiet = false
	}
	due := time.Since(last) >= interval
	onQuiet := !tr.hfIntervals && quiet && !tr.hfSentQuiet
	if !(due || onQuiet) || !fresh {
		return
	}
	if onQuiet {
		tr.hfSentQuiet = true
	}
	data, newEnd, _ := sess.Ring().Since(tr.hfEnd)
	tr.hfEnd = newEnd
	tr.mu.Lock()
	tr.hfLast = time.Now()
	tr.mu.Unlock()
	body := tailChars(strings.TrimSpace(plain(data)), min(tr.hfMaxChars, max(tr.hfBudget, 0)))
	info := sess.Info()
	why := fmt.Sprintf("it has printed nothing for %s", sess.QuietAfter().Round(time.Millisecond))
	if !onQuiet {
		why = "the update interval passed"
	}
	head := fmt.Sprintf("Progress of session %q (%s), %s (%s):", info.Name, info.ID, info.State, why)
	switch {
	case tr.hfBudget <= 0:
		head += "\n[content budget used up: read the screen with sessionId]"
	case body != "":
		tr.hfBudget -= len(body)
		head += "\n" + body
	}
	s.cfg.Notify(Notice{CustomType: TypeUpdate, SessionID: info.ID, Text: head})
}

// tailChars keeps the last n characters of text (n<=0 keeps nothing).
func tailChars(text string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(text) <= n {
		return text
	}
	return "…" + text[len(text)-n:]
}

func plain(b []byte) string { return shell.StripANSI(string(b)) }

// monitorQuery answers monitorStatus and monitorEvents.
func (s *Service) monitorQuery(c Call) Result {
	id := c.MonitorSessionID
	if id == "" {
		id = c.SessionID
	}
	if id == "" {
		return fail("monitorStatus and monitorEvents need monitorSessionId or sessionId")
	}
	s.mu.Lock()
	tr := s.tracks[id]
	s.mu.Unlock()
	if tr == nil || tr.mon == nil {
		return fail("session %q has no monitor", id)
	}
	mon := tr.mon
	if c.MonitorEvents {
		evs := mon.history(c.MonitorEventLimit, c.MonitorEventOffset, c.MonitorSinceEventID, c.MonitorTriggerID)
		if len(evs) == 0 {
			return text("No monitor events match.").with("events", []any{})
		}
		var b strings.Builder
		for _, e := range evs {
			fmt.Fprintf(&b, "#%d %s [%s] %s\n", e.ID, e.At.Format("15:04:05"), e.Trigger, e.Line)
		}
		raw, _ := json.Marshal(evs)
		var generic []any
		_ = json.Unmarshal(raw, &generic)
		return text("%s", strings.TrimRight(b.String(), "\n")).with("events", generic)
	}
	mon.mu.Lock()
	state, why, n := mon.state, mon.stopReason, len(mon.events)
	mon.mu.Unlock()
	sessState := "gone"
	if sess, ok := s.cfg.Mgr.Get(id); ok {
		sessState = string(sess.State())
	}
	msg := fmt.Sprintf("Monitor on session %s: %s", id, state)
	if why != "" {
		msg += " (" + why + ")"
	}
	msg += fmt.Sprintf(" · %d event%s · session %s", n, map[bool]string{true: "", false: "s"}[n == 1], sessState)
	return text("%s", msg).with("state", state).with("events", n).with("sessionState", sessState)
}
