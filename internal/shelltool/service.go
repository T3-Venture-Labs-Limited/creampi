package shelltool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
)

// UI is what the service needs from the interface. It must not block.
type UI interface {
	// AgentOpened asks the UI to show a session for the user (interactive mode
	// and attach). The UI decides whether it can: see the editor and dialog rules.
	AgentOpened(id string)
}

// Config wires the service.
type Config struct {
	Mgr    *shell.Manager
	Cwd    func() string           // the folder sessions start in by default
	Agents func() map[string]Agent // the agent table (defaults when nil)
	Notify func(Notice)            // delivers a notice to the agent
	UI     UI                      // may be nil: nobody to show sessions to
}

// Result is what a tool call returns to the agent.
type Result struct {
	Content []Block        `json:"content"`
	Details map[string]any `json:"details"`
	IsError bool           `json:"isError,omitempty"`
}

// Block is one text block of a result.
type Block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func text(format string, a ...any) Result {
	return Result{Content: []Block{{Type: "text", Text: fmt.Sprintf(format, a...)}}, Details: map[string]any{}}
}

func fail(format string, a ...any) Result {
	r := text(format, a...)
	r.IsError = true
	return r
}

func (r Result) with(k string, v any) Result {
	if r.Details == nil {
		r.Details = map[string]any{}
	}
	r.Details[k] = v
	return r
}

// Defaults for supervised sessions.
const (
	defaultQuietMs = 8000
	defaultGraceMs = 15000
	noticeLines    = 30
	noticeChars    = 4000
	settleQuiet    = 150 * time.Millisecond
	settleMax      = 800 * time.Millisecond
)

// Service answers the agent's shell tool calls.
type Service struct {
	cfg Config

	mu     sync.Mutex
	tracks map[string]*track
}

// track is what the service remembers about a session the agent started.
type track struct {
	id, mode string
	started  time.Time

	autoExit bool
	grace    time.Duration
	deadline time.Time // zero: none

	mon *monitor // set for monitor sessions

	// hands-free updates
	hf          bool
	hfInterval  time.Duration
	hfIntervals bool // updateMode "interval": send on the schedule only
	hfMaxChars  int
	hfBudget    int // characters of content still allowed across all updates
	hfLast      time.Time
	hfEnd       int64 // ring offset at the last update
	hfSentQuiet bool  // the current quiet spell has had its update

	mu       sync.Mutex
	reason   string // why creampi ended it: auto-close-quiet, timeout, killed, dismissed
	suppress bool   // no exit notice (the agent ended it itself)
}

// New makes a Service.
func New(cfg Config) *Service {
	if cfg.Cwd == nil {
		cfg.Cwd = func() string { d, _ := os.Getwd(); return d }
	}
	if cfg.Notify == nil {
		cfg.Notify = func(Notice) {}
	}
	return &Service{cfg: cfg, tracks: map[string]*track{}}
}

// SetUI sets what sessions are shown to, once the interface exists.
func (s *Service) SetUI(ui UI) {
	s.mu.Lock()
	s.cfg.UI = ui
	s.mu.Unlock()
}

func (s *Service) ui() UI {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.UI
}

func (s *Service) agents() map[string]Agent {
	if s.cfg.Agents != nil {
		if a := s.cfg.Agents(); a != nil {
			return a
		}
	}
	return DefaultAgents()
}

// Handle is the bridge handler: "shell.call" runs a tool call.
func (s *Service) Handle(_ context.Context, method string, params json.RawMessage) (any, error) {
	if method != "shell.call" {
		return nil, fmt.Errorf("unknown method %s", method)
	}
	return s.Call(params), nil
}

// Call runs one tool call. A rejected call starts nothing and says which option.
func (s *Service) Call(raw json.RawMessage) Result {
	c, err := Parse(raw)
	if err != nil {
		return fail("%s", err.Error())
	}
	switch {
	case c.ListBackground:
		return s.list()
	case len(c.DismissBackground) > 0 && string(c.DismissBackground) != "false" && string(c.DismissBackground) != "null":
		return s.dismiss(c)
	case c.MonitorStatus || c.MonitorEvents:
		return s.monitorQuery(c)
	case c.Attach != "":
		return s.attach(c.Attach)
	case c.SessionID != "":
		return s.onSession(c)
	}
	return s.launch(c)
}

// ---- starting sessions ----------------------------------------------------

func (s *Service) launch(c Call) Result {
	if c.Command != "" && c.Spawn != nil {
		return fail("pass either command or spawn, not both")
	}
	mode := c.Mode
	if mode == "" {
		mode = "interactive"
	}
	spec := shell.Spec{Name: c.Name, Reason: c.Reason}
	switch {
	case c.Spawn != nil:
		argv, err := ResolveAgent(s.agents(), c.Spawn.Agent, c.Spawn.Prompt)
		if err != nil {
			return fail("%s", err.Error())
		}
		spec.Argv = argv
	case strings.TrimSpace(c.Command) != "":
		spec.Command = c.Command
	default:
		return fail("give a command, or spawn.agent, to start a session")
	}
	cwd := s.cfg.Cwd()
	if c.Cwd != "" {
		cwd = c.Cwd
		if !filepath.IsAbs(cwd) {
			cwd = filepath.Join(s.cfg.Cwd(), cwd)
		}
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		return fail("the folder %q does not exist", cwd)
	}
	spec.Cwd = cwd

	var mon *monitor
	if mode == "monitor" {
		var err error
		if mon, err = newMonitor("", c.Monitor); err != nil { // checked before anything starts
			return fail("%s. Nothing was started", err.Error())
		}
	} else if c.Monitor != nil {
		return fail("monitor settings need mode \"monitor\". Nothing was started")
	}
	hf := c.HandsFree
	if hf == nil {
		hf = &HandsFree{}
	}
	quiet := ms(hf.QuietThreshold, defaultQuietMs)
	spec.QuietAfter = quiet
	background := c.Background != nil && *c.Background

	tr := &track{mode: mode, grace: ms(hf.GracePeriod, defaultGraceMs), mon: mon}
	if mode == "hands-free" {
		tr.hf = true
		tr.hfInterval = ms(hf.UpdateInterval, 60000)
		tr.hfIntervals = hf.UpdateMode == "interval"
		tr.hfMaxChars = hf.UpdateMaxChars
		if tr.hfMaxChars <= 0 {
			tr.hfMaxChars = 1500
		}
		tr.hfBudget = hf.MaxTotalChars
		if tr.hfBudget <= 0 {
			tr.hfBudget = 100000
		}
		tr.hfLast = time.Now()
	}
	switch mode {
	case "dispatch":
		tr.autoExit = hf.AutoExitOnQuiet == nil || *hf.AutoExitOnQuiet
	default:
		tr.autoExit = hf.AutoExitOnQuiet != nil && *hf.AutoExitOnQuiet
	}
	sess, err := s.cfg.Mgr.Start(spec)
	if err != nil {
		return fail("could not start %q: %v", firstNonEmpty(spec.Command, strings.Join(spec.Argv, " ")), err)
	}
	tr.id, tr.started = sess.ID(), time.Now()
	if c.Timeout > 0 {
		tr.deadline = tr.started.Add(time.Duration(c.Timeout) * time.Millisecond)
	}
	s.mu.Lock()
	s.tracks[tr.id] = tr
	s.mu.Unlock()
	if mon != nil {
		mon.sessID = tr.id
		go s.runMonitor(sess, tr, mon)
	}
	autoExit := tr.autoExit // read before supervise starts: it clears the field once it has fired
	go s.supervise(sess, tr)

	info := sess.Info()
	base := text("")
	base = base.with("sessionId", info.ID).with("name", info.Name).with("mode", mode).with("state", string(info.State))
	switch mode {
	case "dispatch":
		extra := ""
		if autoExit {
			extra = fmt.Sprintf(" It is closed if it prints nothing for %s (after a %s start-up grace).", quiet.Round(time.Second), tr.grace.Round(time.Second))
		}
		base.Content[0].Text = fmt.Sprintf("Started %q in the background as session %s (%s).%s You will be notified when it ends; read its output with sessionId=%q.", info.Command, info.ID, mode, extra, info.ID)
	case "monitor":
		base.Content[0].Text = fmt.Sprintf("Started %q in the background as session %s and a monitor on it (%d trigger%s). You will be messaged when a trigger matches and when the session ends; ask for the history with monitorEvents and sessionId=%q.", info.Command, info.ID, len(mon.triggers), map[bool]string{true: "", false: "s"}[len(mon.triggers) == 1], info.ID)
		base = base.with("monitor", true)
	case "hands-free":
		base.Content[0].Text = fmt.Sprintf("Started %q in the background as session %s (hands-free). You will get progress updates when it goes quiet or every %s, and a message when it ends. Read or type into it any time with sessionId=%q.", info.Command, info.ID, tr.hfInterval.Round(time.Second), info.ID)
	default: // interactive
		if !background && s.ui() != nil {
			s.ui().AgentOpened(info.ID)
			base.Content[0].Text = fmt.Sprintf("Started %q as session %s. The user now controls it (they were offered the session view); you will be notified when it ends. Do not type into it unless the user asks.", info.Command, info.ID)
		} else {
			base.Content[0].Text = fmt.Sprintf("Started %q in the background as session %s. It stays running until it exits; you will be notified when it ends.", info.Command, info.ID)
		}
	}
	return base
}

func ms(v, def int) time.Duration {
	if v <= 0 {
		v = def
	}
	return time.Duration(v) * time.Millisecond
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- supervising ----------------------------------------------------------

func (s *Service) supervise(sess *shell.Session, tr *track) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	// supervise owns these two from here on
	autoExit, deadline := tr.autoExit, tr.deadline
	for {
		select {
		case <-sess.Done():
			s.exited(sess, tr)
			return
		case <-tick.C:
			if !deadline.IsZero() && time.Now().After(deadline) {
				tr.setReason("timeout")
				go sess.Terminate()
				deadline = time.Time{}
			}
			if tr.hf {
				s.handsFreeTick(sess, tr)
			}
			if autoExit && sess.State() == shell.Quiet && time.Since(tr.started) >= tr.grace {
				tr.setReason("auto-close-quiet")
				go sess.Terminate()
				autoExit = false
			}
		}
	}
}

func (t *track) setReason(r string) {
	t.mu.Lock()
	if t.reason == "" {
		t.reason = r
	}
	t.mu.Unlock()
}

func (t *track) why() (reason string, suppressed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reason, t.suppress
}

// exited tells the agent a session it started has ended.
func (s *Service) exited(sess *shell.Session, tr *track) {
	if tr.mon != nil { // a monitored session reports through its monitor
		return
	}
	reason, suppressed := tr.why()
	if suppressed {
		return
	}
	info := sess.Info()
	ran := time.Since(tr.started).Round(time.Second)
	var how string
	switch reason {
	case "auto-close-quiet":
		how = fmt.Sprintf("closed by creampi because it printed nothing for the quiet time (completionReason: auto-close-quiet; it was sent a hang-up and its exit was not awaited as a verdict on the task)")
	case "timeout":
		how = "ended by creampi because the call's timeout ran out"
	case "dismissed", "killed":
		how = "ended on request"
	default:
		how = fmt.Sprintf("exited with code %d", info.ExitCode)
	}
	tail := sess.Output(shell.Query{Lines: noticeLines, MaxChars: noticeChars})
	body := fmt.Sprintf("Shell session %q (%s) ended: %s.\nCommand: %s\nFolder: %s\nRan for %s.\n", info.Name, info.ID, how, info.Command, info.Cwd, ran)
	if tail.Text != "" {
		body += "\nLast output:\n" + tail.Text
	} else {
		body += "\nIt printed no output."
	}
	s.cfg.Notify(Notice{CustomType: TypeTransfer, Text: body, SessionID: info.ID})
}

// ---- working with existing sessions ---------------------------------------

func (s *Service) session(id string) (*shell.Session, *track, Result, bool) {
	sess, ok := s.cfg.Mgr.Get(id)
	if !ok {
		return nil, nil, fail("no session %q (list them with listBackground)", id), false
	}
	s.mu.Lock()
	tr := s.tracks[id]
	s.mu.Unlock()
	return sess, tr, Result{}, true
}

func (s *Service) onSession(c Call) Result {
	sess, tr, bad, ok := s.session(c.SessionID)
	if !ok {
		return bad
	}
	if c.Kill {
		if tr != nil {
			tr.mu.Lock()
			tr.suppress = true
			tr.mu.Unlock()
		}
		sess.Terminate()
		return s.outputResult(sess, c, "Ended session %s.\n")
	}
	if c.Settings != nil {
		if c.Settings.QuietThreshold > 0 {
			sess.SetQuietAfter(time.Duration(c.Settings.QuietThreshold) * time.Millisecond)
		}
		if c.Settings.UpdateInterval > 0 && tr != nil && tr.hf {
			tr.mu.Lock()
			tr.hfInterval = time.Duration(c.Settings.UpdateInterval) * time.Millisecond
			tr.mu.Unlock()
		}
		if c.Input == "" && !c.Submit && len(c.InputKeys) == 0 && len(c.InputHex) == 0 && c.Paste == "" {
			return text("Updated the settings of session %s.", sess.ID()).with("sessionId", sess.ID())
		}
	}
	in := shell.Input{Text: c.Input, Keys: c.InputKeys, Hex: c.InputHex, Paste: c.Paste, Submit: c.Submit}
	if in.Text != "" || len(in.Keys) > 0 || len(in.Hex) > 0 || in.Paste != "" || in.Submit {
		if err := sess.Send(in); err != nil {
			return fail("could not send input to %s: %v", sess.ID(), err)
		}
		settle(sess)
		return s.outputResult(sess, c, "Sent input to session %s.\n")
	}
	return s.outputResult(sess, c, "")
}

// settle waits for the program to react to input: until it has printed nothing
// for a moment, but not long.
func settle(sess *shell.Session) {
	deadline := time.Now().Add(settleMax)
	last := sess.Ring().End()
	quietSince := time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)
		if end := sess.Ring().End(); end != last {
			last, quietSince = end, time.Now()
		} else if time.Since(quietSince) >= settleQuiet {
			return
		}
	}
}

func (s *Service) outputResult(sess *shell.Session, c Call, lead string) Result {
	q := shell.Query{Lines: c.OutputLines, MaxChars: c.OutputMaxChars, Drain: c.Drain, Incremental: c.Incremental, Caller: "agent"}
	if c.OutputOffset != nil {
		q.Paged, q.Offset = true, *c.OutputOffset
	}
	res := sess.Output(q)
	info := sess.Info()
	head := fmt.Sprintf("Session %s (%s) · %s", info.Name, info.ID, info.State)
	if info.State == shell.Exited {
		head += fmt.Sprintf(" · exit code %d", info.ExitCode)
	}
	body := res.Text
	if body == "" {
		body = "(no output)"
	}
	note := ""
	if res.Truncated {
		note = "\n[truncated: " + truncNote(q) + "]"
	}
	if lead != "" {
		lead = fmt.Sprintf(lead, info.ID)
	}
	r := text("%s%s\n\n%s%s", lead, head, body, note)
	r = r.with("sessionId", info.ID).with("state", string(info.State)).with("truncated", res.Truncated).with("lines", res.Lines).with("totalLines", res.Total)
	if q.Paged || res.Next > 0 {
		r = r.with("nextOffset", res.Next)
	}
	if info.State == shell.Exited {
		r = r.with("exitCode", info.ExitCode)
	}
	return r
}

func truncNote(q shell.Query) string {
	switch {
	case q.Drain:
		return "older output was dropped before it could be read, or the character limit cut it"
	case q.Incremental:
		return "more lines are waiting: call again"
	}
	return "the character limit cut the start of the text"
}

func (s *Service) attach(id string) Result {
	sess, _, bad, ok := s.session(id)
	if !ok {
		return bad
	}
	if s.cfg.UI == nil {
		return fail("there is no user interface to show session %s in", id)
	}
	s.ui().AgentOpened(sess.ID())
	return text("Offered session %s to the user. They control it now.", sess.ID()).with("sessionId", sess.ID())
}

func (s *Service) list() Result {
	infos := s.cfg.Mgr.List()
	if len(infos) == 0 {
		return text("No shell sessions.").with("sessions", []any{})
	}
	var b strings.Builder
	var out []map[string]any
	for _, i := range infos {
		last := i.LastLine
		if len(last) > 80 {
			last = last[:80] + "…"
		}
		fmt.Fprintf(&b, "%s (%s) · %s · %s · in %s", i.Name, i.ID, i.State, i.Command, i.Cwd)
		if last != "" {
			fmt.Fprintf(&b, " · last: %s", last)
		}
		b.WriteString("\n")
		out = append(out, map[string]any{"sessionId": i.ID, "name": i.Name, "state": string(i.State), "command": i.Command, "cwd": i.Cwd})
	}
	return text("%s", strings.TrimRight(b.String(), "\n")).with("sessions", out)
}

func (s *Service) dismiss(c Call) Result {
	var ids []string
	var one string
	if json.Unmarshal(c.DismissBackground, &one) == nil && one != "" {
		ids = []string{one}
	} else {
		for _, i := range s.cfg.Mgr.List() {
			ids = append(ids, i.ID)
		}
	}
	n := 0
	for _, id := range ids {
		s.mu.Lock()
		tr := s.tracks[id]
		s.mu.Unlock()
		if tr != nil {
			tr.mu.Lock()
			tr.suppress = true
			tr.mu.Unlock()
		}
		if err := s.cfg.Mgr.Dismiss(id); err != nil {
			return fail("%v", err)
		}
		s.mu.Lock()
		delete(s.tracks, id)
		s.mu.Unlock()
		n++
	}
	return text("Dismissed %d session%s.", n, map[bool]string{true: "", false: "s"}[n == 1])
}
