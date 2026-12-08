package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// The annotate window (ga on a turn, /annotate for the last one) finds the turn's Langfuse trace and lets the user score it with
// the project's own score configs, comment on it, queue it for review or open it in the browser. creampi contacts the server only
// when the window opens, when it is asked to look again and when something is saved: nothing runs in the background.

// annotateState is the window and what it needs.
type annotateState struct {
	gen     int
	turn    chat.Turn
	cl      *langfuse.Client
	project string
	trace   *langfuse.Trace
	// loaded is true once the lookup answered; problem is what to say when there is no trace or the lookup failed
	loaded  bool
	problem string
	notes   []string // what could not be read besides the trace (the configs, the scores, the queues)
	configs []langfuse.ScoreConfig
	scores  []langfuse.Score
	queues  []langfuse.Queue
	acts    []annotateAct // what each selectable row of the window does, in order
	// the score being made
	cfg     langfuse.ScoreConfig
	value   langfuse.Value
	comment string
	step    string // "value", "comment" or "tracecomment" while a text field is open
}

// annotateAct is what Enter does on a row.
type annotateAct struct{ kind, arg string }

type annotateLoadedMsg struct {
	gen     int
	trace   *langfuse.Trace
	project string
	configs []langfuse.ScoreConfig
	scores  []langfuse.Score
	queues  []langfuse.Queue
	problem string
	notes   []string
}

type annotateDoneMsg struct {
	gen  int
	what string // "score", "comment" or "queue"
	text string // what to tell the user on success
	err  error
}

// annotateClient makes the client the window talks through. Tests replace it.
func (m *Model) annotateSettings() (langfuse.Settings, error) {
	if m.lfSettings != nil {
		return m.lfSettings()
	}
	vals := map[string]string{}
	if m.sec.vault != nil {
		for k, v := range m.sec.vault.Set() {
			vals[k] = v
		}
	}
	getenv := func(k string) string {
		if v := os.Getenv(k); v != "" { // creampi's own environment first, then the profile's secrets
			return v
		}
		return vals[k]
	}
	return langfuse.Load(getenv, func() ([]byte, error) { return os.ReadFile(filepath.Join(m.agentDir, "langfuse.json")) })
}

// sessionIDOf is the id in a session file's name (<time>_<id>.jsonl).
func sessionIDOf(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), ".jsonl")
	if i := strings.LastIndex(base, "_"); i >= 0 {
		return base[i+1:]
	}
	return base
}

// annotateAtCursor is ga: the turn the chat cursor is in.
func (m *Model) annotateAtCursor() tea.Cmd {
	c, ok := m.list.Cursor()
	if !ok {
		return m.annotateTurn(m.list.LastTurn())
	}
	return m.annotateTurn(m.list.TurnAt(c.Idx))
}

func (m *Model) annotateTurn(t chat.Turn, ok bool) tea.Cmd {
	if !ok {
		return m.showToast("there is no prompt to annotate yet")
	}
	s, err := m.annotateSettings()
	if err != nil { // not set up, or an address that is refused: say it and send nothing
		return m.showToast(err.Error())
	}
	if m.openFile() == "" {
		return m.showToast("this session has no file yet, so it has no trace")
	}
	m.palette = false
	m.picker = "annotate"
	m.an = annotateState{gen: m.an.gen + 1, turn: t, cl: langfuse.New(s)}
	m.OpenDialog(m.annotateFrame())
	return m.annotateLoad()
}

// annotateLoad asks the server: the turn's trace, then what the trace has and the project offers.
func (m *Model) annotateLoad() tea.Cmd {
	cl, t, gen, sid := m.an.cl, m.an.turn, m.an.gen, sessionIDOf(m.openFile())
	return func() tea.Msg {
		ctx := context.Background()
		out := annotateLoadedMsg{gen: gen}
		tr, err := cl.FindTrace(ctx, sid, langfuse.TurnRef{Number: t.Number, At: t.At})
		if err != nil {
			out.problem = err.Error()
			if errors.Is(err, langfuse.ErrNoTrace) {
				out.problem += " (r looks again)"
			}
			return out
		}
		out.trace = &tr
		note := func(what string, err error) {
			if err != nil {
				out.notes = append(out.notes, what+": "+err.Error())
			}
		}
		var e error
		out.project, e = cl.ProjectID(ctx)
		note("the project", e)
		out.configs, e = cl.ScoreConfigs(ctx)
		note("the score configs", e)
		out.scores, e = cl.Scores(ctx, tr.ID)
		note("the scores", e)
		out.queues, e = cl.Queues(ctx)
		note("the queues", e)
		return out
	}
}

func (m *Model) annotateLoaded(msg annotateLoadedMsg) tea.Cmd {
	if msg.gen != m.an.gen {
		return nil
	}
	a := &m.an
	a.loaded, a.trace, a.problem, a.notes = true, msg.trace, msg.problem, msg.notes
	a.project, a.configs, a.scores, a.queues = msg.project, msg.configs, msg.scores, msg.queues
	if msg.trace != nil {
		m.list.MarkTurn(a.turn.PromptID, len(a.scores))
	}
	m.refreshAnnotate()
	return nil
}

// shownConfigs are the configs the window offers: the project's, or one yes-or-no score when it has none.
func (a *annotateState) shownConfigs() []langfuse.ScoreConfig {
	if len(a.configs) == 0 {
		return []langfuse.ScoreConfig{langfuse.DefaultConfig()}
	}
	return a.configs
}

// annotateFrame builds the window from the state.
func (m *Model) annotateFrame() dialog.Frame {
	a := &m.an
	f := dialog.Frame{Title: "Annotate", Large: true, Help: "enter choose · o open · r look again · esc close"}
	a.acts = nil
	head := func(s string) { f.Items = append(f.Items, dialog.Item{Label: s, Header: true}) }
	row := func(label, hint string, act annotateAct) {
		f.Items = append(f.Items, dialog.Item{Label: label, Hint: hint})
		a.acts = append(a.acts, act)
	}
	head("Turn " + fmt.Sprint(a.turn.Number) + ": " + a.turn.Line)
	switch {
	case !a.loaded:
		head("looking for the trace…")
		return f
	case a.trace == nil:
		head(a.problem)
		row("Look again", "", annotateAct{kind: "again"})
		return f
	}
	by := "matched by the turn number"
	if a.trace.ByTime {
		by = "matched by time: the turn numbers did not agree"
	}
	head("Trace " + a.trace.Short() + " · " + a.trace.Start.Local().Format("Jan 2 15:04:05") + " · " + by)
	for _, n := range a.notes {
		head("! " + n)
	}
	head("Score")
	for _, c := range a.shownConfigs() {
		row(c.Name, c.Kind(), annotateAct{kind: "score", arg: c.Name})
	}
	head("Trace")
	row("Comment on the trace", "", annotateAct{kind: "comment"})
	if len(a.queues) > 0 {
		row("Add to an annotation queue", "", annotateAct{kind: "queue"})
	}
	row("Open in the browser", "o", annotateAct{kind: "open"})
	if len(a.scores) > 0 {
		head("Scores on this trace")
		for _, s := range a.scores {
			cfg := langfuse.ScoreConfig{DataType: s.DataType}
			line := s.Name + "  " + cfg.Show(s.Value)
			by := strings.ToLower(s.Source)
			if by == "" {
				by = "unknown"
			}
			if !s.At.IsZero() {
				by += " · " + s.At.Local().Format("Jan 2 15:04")
			}
			head(line + "   (" + by + ")")
		}
	}
	return f
}

// refreshAnnotate rebuilds the rows where the window is on top.
func (m *Model) refreshAnnotate() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "annotate" {
		return
	}
	cur := top.Cursor
	f := m.annotateFrame()
	top.Items = f.Items
	if cur >= len(top.Selectable()) {
		cur = 0
	}
	top.Cursor = cur
}

// backToAnnotate closes the field or list that was opened from the window and shows the window again.
func (m *Model) backToAnnotate() {
	m.closeDialog()
	m.picker = "annotate"
	m.an.step = ""
	m.refreshAnnotate()
}

// annotateEnter is Enter on a row of the window.
func (m *Model) annotateEnter() tea.Cmd {
	top := m.dialogs.Top()
	a := &m.an
	if top == nil || top.Cursor < 0 || top.Cursor >= len(a.acts) {
		return nil
	}
	act := a.acts[top.Cursor]
	switch act.kind {
	case "again":
		a.loaded, a.problem = false, ""
		a.gen++
		m.refreshAnnotate()
		return m.annotateLoad()
	case "score":
		for _, c := range a.shownConfigs() {
			if c.Name == act.arg {
				return m.annotateValue(c)
			}
		}
	case "comment":
		return m.annotateInput("tracecomment", "Comment on the trace", "comment", "")
	case "queue":
		return m.annotateQueues()
	case "open":
		return m.annotateOpen()
	}
	return nil
}

// annotateOpen opens the trace's page the way links open elsewhere in creampi.
func (m *Model) annotateOpen() tea.Cmd {
	a := &m.an
	if a.trace == nil {
		return nil
	}
	if a.project == "" {
		return m.showToast("the server did not say which project this is, so the page's address is not known")
	}
	return m.openLink(a.cl.TraceURL(a.project, a.trace.ID))
}

// annotateInput opens a text field over the window.
func (m *Model) annotateInput(step, title, placeholder, text string) tea.Cmd {
	m.an.step = step
	m.picker = "aninput"
	m.OpenDialog(dialog.Frame{Title: title, Input: true, Text: text, Placeholder: placeholder, Help: "enter save · esc back"})
	return nil
}

// annotateValue asks for a score's value: a list for a category or yes and no, a text field for a number or text.
func (m *Model) annotateValue(c langfuse.ScoreConfig) tea.Cmd {
	m.an.cfg, m.an.comment = c, ""
	var opts []string
	switch c.DataType {
	case "CATEGORICAL":
		opts = c.Categories
	case "BOOLEAN":
		opts = []string{"yes", "no"}
	}
	if len(opts) == 0 {
		return m.annotateInput("value", c.Name+" ("+c.Kind()+")", "value", "")
	}
	m.picker = "anenum"
	f := dialog.Frame{Title: c.Name, Help: "enter choose · esc back"}
	for _, o := range opts {
		f.Items = append(f.Items, dialog.Item{Label: o})
	}
	m.OpenDialog(f)
	return nil
}

// annotateEnumChosen takes the category or the yes or no the user picked.
func (m *Model) annotateEnumChosen() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(top.Items) {
		return nil
	}
	choice := top.Items[top.Cursor].Label
	v, err := m.an.cfg.Parse(choice)
	if err != nil {
		return m.showToast(err.Error())
	}
	m.an.value = v
	m.closeDialog() // the list
	return m.annotateInput("comment", m.an.cfg.Name+" = "+m.an.cfg.Show(v)+": a comment (optional)", "comment", "")
}

// annotateInputDone is Enter in a text field.
func (m *Model) annotateInputDone() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	text := top.Text
	a := &m.an
	switch a.step {
	case "value":
		v, err := a.cfg.Parse(text)
		if err != nil {
			top.Foot = err.Error() // nothing was sent; what was typed stays
			return nil
		}
		a.value = v
		m.closeDialog()
		return m.annotateInput("comment", a.cfg.Name+" = "+a.cfg.Show(v)+": a comment (optional)", "comment", "")
	case "comment":
		a.comment = text
		return m.annotateSave()
	case "tracecomment":
		if strings.TrimSpace(text) == "" {
			top.Foot = "a comment needs some text"
			return nil
		}
		a.comment = text
		return m.annotateSendComment()
	}
	return nil
}

// annotator is the name the user's scores are saved under: the setting, or one made now from the login name and a random
// suffix and saved to creampi's config, so the next save has it.
func (m *Model) annotator() (name string, created bool) {
	if n := strings.TrimSpace(config.Load(m.cfgPath()).Trace.Annotator); n != "" {
		return n, false
	}
	login := os.Getenv("USER")
	if u, err := user.Current(); err == nil && u.Username != "" {
		login = u.Username
	}
	return langfuse.NewAnnotator(login), true
}

// annotateSave saves the score; the field stays where it is if that fails.
func (m *Model) annotateSave() tea.Cmd {
	a := &m.an
	if a.trace == nil {
		return nil
	}
	who, created := m.annotator()
	cl, trace, cfg, v, comment, gen := a.cl, a.trace.ID, a.cfg, a.value, a.comment, a.gen
	id := langfuse.ScoreID(trace, cfg.Name, who)
	save := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), langfuse.Timeout)
		defer cancel()
		err := cl.SaveScore(ctx, id, trace, cfg, v, comment)
		return annotateDoneMsg{gen: gen, what: "score", text: cfg.Name + " = " + cfg.Show(v) + " saved as " + who, err: err}
	}
	if created {
		return tea.Batch(m.saveConfig(func(f *config.File) { f.Trace.Annotator = who }), save)
	}
	return save
}

func (m *Model) annotateSendComment() tea.Cmd {
	a := &m.an
	if a.project == "" {
		return m.showToast("the server did not say which project this is, so a comment cannot be saved")
	}
	cl, project, trace, text, gen := a.cl, a.project, a.trace.ID, a.comment, a.gen
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), langfuse.Timeout)
		defer cancel()
		return annotateDoneMsg{gen: gen, what: "comment", text: "comment saved on trace " + trace[:min(8, len(trace))], err: cl.Comment(ctx, project, trace, text)}
	}
}

// annotateQueues lists the project's annotation queues.
func (m *Model) annotateQueues() tea.Cmd {
	m.picker = "anqueue"
	f := dialog.Frame{Title: "Add to an annotation queue", Help: "enter add · esc back"}
	for _, q := range m.an.queues {
		f.Items = append(f.Items, dialog.Item{Label: q.Name})
	}
	m.OpenDialog(f)
	return nil
}

func (m *Model) annotateQueueChosen() tea.Cmd {
	top := m.dialogs.Top()
	a := &m.an
	if top == nil || top.Cursor < 0 || top.Cursor >= len(a.queues) {
		return nil
	}
	q := a.queues[top.Cursor]
	cl, trace, gen := a.cl, a.trace.ID, a.gen
	m.backToAnnotate()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), langfuse.Timeout)
		defer cancel()
		return annotateDoneMsg{gen: gen, what: "queue", text: "added to the queue " + q.Name, err: cl.AddToQueue(ctx, q.ID, trace)}
	}
}

// annotateDone is the answer to a save: on success the window shows the new state; on failure the field the user typed in is
// still open, with what the server said.
func (m *Model) annotateDone(msg annotateDoneMsg) tea.Cmd {
	if msg.gen != m.an.gen {
		return nil
	}
	if msg.err != nil {
		if top := m.dialogs.Top(); top != nil && m.picker == "aninput" {
			top.Foot = msg.err.Error() + " — enter tries again"
			return nil
		}
		return m.showToast("not saved: " + msg.err.Error())
	}
	toast := m.showToast(msg.text)
	if m.picker == "aninput" {
		m.backToAnnotate()
	}
	if msg.what == "score" {
		a := &m.an
		a.loaded = false
		a.gen++
		m.refreshAnnotate()
		return tea.Batch(toast, m.annotateLoad())
	}
	return toast
}

// annotateKey is a letter in the window.
func (m *Model) annotateKey(k string) (tea.Cmd, bool) {
	switch k {
	case "o":
		return m.annotateOpen(), true
	case "r":
		a := &m.an
		a.loaded, a.problem = false, ""
		a.gen++
		m.refreshAnnotate()
		return m.annotateLoad(), true
	}
	return nil, false
}
