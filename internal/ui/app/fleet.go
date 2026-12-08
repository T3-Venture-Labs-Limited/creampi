package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// fleetRow is one selectable row of the fleet panel.
type fleetRow struct {
	key        string // identifies the row across refreshes, for the history
	kind       string // run, child, other
	runID      string // the run (for a child: its parent run)
	target     string // the id controls go to
	index      int    // step index for controls, -1 when none
	name       string
	state      string
	readOnly   bool
	transcript string
	model      string // from the child's status file, when it has one
	tokens     int
	session    string // the child's own session file, when it has one
	started    time.Time
	active     time.Time
}

type fleetState struct {
	statuses []subagents.Status
	readAt   time.Time // when statuses were read
	hist     fleetHist
	rows     []fleetRow
	tail     []string
	tailFor  string
	gen      int
	act      struct {
		kind string
		row  fleetRow
	}
}

type fleetLoadMsg struct {
	gen      int
	statuses []subagents.Status
	tail     []string
	tailFor  string
}

type fleetTickMsg struct{ gen int }

type fleetActMsg struct {
	what string
	name string
	err  error
}

// fleetRefresh is how often an open panel re-reads state.
const fleetRefresh = time.Second

// tailLines is how much of a child's transcript the window reads; the pane shows what fits and scrolls.
const tailLines = 120

func stateMark(state string) string {
	switch state {
	case "queued":
		return "·"
	case "running":
		return "◐"
	case "attention":
		return "!"
	case "done":
		return "✓"
	case "failed":
		return "×"
	case "stopped":
		return "■"
	}
	return "?"
}

// fleetRows builds the panel's rows from the snapshot (this session's runs) and
// the status files (children's transcripts, and other sessions' runs in this
// folder, read-only).
func fleetRows(snap subagents.Snapshot, sts []subagents.Status, cwd, openFile string) []fleetRow {
	byRun := map[string]subagents.Status{}
	child := map[string]subagents.Status{} // parent run + "/" + key
	for _, s := range sts {
		byRun[s.RunID] = s
		if s.ParentWorkflow != "" {
			child[s.ParentWorkflow+"/"+s.WorkflowKey] = s
		}
	}
	var rows []fleetRow
	mine := map[string]bool{}
	for _, run := range snap.Runs {
		mine[run.ID] = true
		r := fleetRow{key: "run:" + run.ID, kind: "run", runID: run.ID, target: run.ID, index: -1, name: run.Label, state: run.State, started: run.Started, active: lastOf(run)}
		if st, ok := byRun[run.ID]; ok && len(st.Steps) > 0 && len(run.Children) == 0 {
			r.transcript = firstTranscript(st)
			r.model, r.tokens, r.session = st.Steps[0].Model, st.Steps[0].Tokens.Total, st.Steps[0].SessionFile
		}
		rows = append(rows, r)
		for i, c := range run.Children {
			cr := fleetRow{key: fmt.Sprintf("child:%s:%d", run.ID, i), kind: "child", runID: run.ID, target: run.ID, index: i, name: c.Label, state: c.State, started: c.Started, active: lastOf(c)}
			if st, ok := child[run.ID+"/"+c.ID]; ok {
				cr.target, cr.index = st.RunID, -1
				cr.transcript = firstTranscript(st)
				if len(st.Steps) > 0 {
					cr.model, cr.tokens, cr.session = st.Steps[0].Model, st.Steps[0].Tokens.Total, st.Steps[0].SessionFile
				}
			} else if st, ok := byRun[run.ID]; ok && i < len(st.Steps) {
				cr.transcript = st.Steps[i].TranscriptPath
				cr.model, cr.tokens, cr.session = st.Steps[i].Model, st.Steps[i].Tokens.Total, st.Steps[i].SessionFile
			}
			rows = append(rows, cr)
		}
	}
	canon := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	for _, s := range sts {
		if s.ParentWorkflow != "" || mine[s.RunID] || s.Cwd == "" || canon(s.Cwd) != canon(cwd) {
			continue
		}
		if openFile != "" && s.SessionFile == openFile {
			// this session's run that the snapshot no longer lists: pi-subagents drops a finished
			// run from it, but the run's folder is still there, so it is listed from its status file
			rows = append(rows, ownRunRows(s, sts)...)
			continue
		}
		name := s.Mode
		if len(s.Steps) > 0 {
			var ag []string
			for _, st := range s.Steps {
				ag = append(ag, st.Agent)
			}
			name = strings.Join(ag, ", ")
		}
		rows = append(rows, fleetRow{key: "other:" + s.RunID, kind: "other", runID: s.RunID, target: s.RunID, index: -1, name: name,
			state: subagents.NormState(s.State), readOnly: true, transcript: firstTranscript(s), started: s.Started, active: s.LastActivity})
	}
	return rows
}

func lastOf(n subagents.Node) time.Time {
	if !n.LastActivity.IsZero() {
		return n.LastActivity
	}
	if !n.Updated.IsZero() {
		return n.Updated
	}
	return n.Started
}

func firstTranscript(s subagents.Status) string {
	for _, st := range s.Steps {
		if st.TranscriptPath != "" {
			return st.TranscriptPath
		}
	}
	return ""
}

func (m *Model) fleetOpen() bool { return m.picker == "fleet" }

// openFleet shows the panel at once from what is known and starts refreshing.
func (m *Model) openFleet() tea.Cmd {
	if !m.subs.seen && m.be != nil && !m.be.CanControlSubagents() {
		return m.showToast("pi-subagents is not running in this session")
	}
	m.palette = false
	m.picker = "fleet"
	m.fleet.gen++
	m.fleet.tail, m.fleet.tailFor = nil, ""
	m.OpenDialog(m.fleetFrame())
	m.rebuildFleet(0)
	for i, r := range m.fleet.rows { // start on the one that is waiting for the user, when there is one
		if r.state == "attention" && r.kind != "other" {
			m.fleetSelect(i)
			break
		}
	}
	return m.fleetLoad()
}

// fleetSelect puts the cursor on row i and shows that row's side pane.
func (m *Model) fleetSelect(i int) {
	if top := m.dialogs.Top(); top != nil && m.fleetOpen() && i >= 0 && i < len(m.fleet.rows) {
		top.Cursor = i
		top.Preview = m.fleetPreview()
	}
}

// openFleetAt opens the fleet window on one child of the pinned block.
func (m *Model) openFleetAt(c subagents.Card) tea.Cmd {
	cmd := m.openFleet()
	if !m.fleetOpen() {
		return cmd
	}
	for i, r := range m.fleet.rows {
		if r.runID != c.RunID || r.kind == "other" {
			continue
		}
		if (r.kind == "run" && c.Key == c.RunID) || (r.kind == "child" && r.name == c.Name) {
			m.fleetSelect(i)
			return m.fleetLoad() // read this child's transcript, not the first row's
		}
	}
	return cmd
}

// fleetLoad reads the status files and the selected child's transcript tail off
// the UI goroutine.
func (m *Model) fleetLoad() tea.Cmd {
	root, gen := m.subTempRoot(), m.fleet.gen
	path := ""
	if sel, ok := m.selectedFleet(); ok {
		path = sel.transcript
	}
	return func() tea.Msg {
		msg := fleetLoadMsg{gen: gen, statuses: subagents.ReadStatuses(root), tailFor: path}
		if path != "" {
			msg.tail = subagents.Tail(path, tailLines)
		}
		return msg
	}
}

func (m *Model) fleetLoaded(msg fleetLoadMsg) tea.Cmd {
	if msg.gen != m.fleet.gen || !m.fleetOpen() {
		return nil // closed, or an older panel's answer
	}
	m.fleet.statuses, m.fleet.readAt = msg.statuses, time.Now()
	m.fleet.tail, m.fleet.tailFor = msg.tail, msg.tailFor
	m.fleet.hist.noteTail(msg.tailFor, msg.tail)
	top := m.dialogs.Top()
	if top != nil {
		m.rebuildFleet(top.Cursor)
	}
	gen := msg.gen
	return m.after(fleetRefresh, func() tea.Msg { return fleetTickMsg{gen: gen} })
}

func (m *Model) fleetTick(msg fleetTickMsg) tea.Cmd {
	if msg.gen != m.fleet.gen || !m.fleetOpen() {
		return nil
	}
	return m.fleetLoad()
}

func (m *Model) closeFleet() { m.fleet.gen++ }

func (m *Model) fleetFrame() dialog.Frame {
	running, attention := m.subCounts()
	title := "Subagent fleet"
	if running+attention > 0 {
		title += fmt.Sprintf(" · %d running", running+attention)
		if attention > 0 {
			title += fmt.Sprintf(", %d need attention", attention)
		}
	}
	return dialog.Frame{Title: title, Large: true, Help: "s message · x stop · i interrupt · a agents · r refresh · [ ] scroll · esc close"}
}

// rebuildFleet recomputes rows, items and preview, keeping the cursor on the
// same row when it still exists.
func (m *Model) rebuildFleet(cursor int) {
	top := m.dialogs.Top()
	if top == nil || !m.fleetOpen() {
		return
	}
	var keep *fleetRow
	if cursor >= 0 && cursor < len(m.fleet.rows) {
		r := m.fleet.rows[cursor]
		keep = &r
	}
	rows := fleetRows(m.subs.snap, m.subStatuses(), m.cwd, m.openFile()) // the block may already know a run the window has not read yet
	m.fleet.hist.note(m.openFile(), rows)
	rows = groupByRun(m.fleet.hist.merge(rows))
	m.fleet.rows = rows
	f := m.fleetFrame()
	var mineN, otherN int
	for _, r := range rows {
		if r.kind == "other" {
			otherN++
		} else {
			mineN++
		}
	}
	hdr := func(s string) { f.Items = append(f.Items, dialog.Item{Label: s, Header: true}) }
	if mineN == 0 {
		hdr("This session")
		f.Items = append(f.Items, dialog.Item{Label: "no background runs", Header: true})
	}
	section := ""
	for _, r := range rows {
		want := "This session"
		if r.kind == "other" {
			want = "Other sessions in this folder · read-only"
		}
		if want != section {
			section = want
			hdr(want)
		}
		label := stateMark(r.state) + " " + r.name
		if r.kind == "child" {
			label = "  └ " + stateMark(r.state) + " " + r.name
		}
		f.Items = append(f.Items, dialog.Item{Label: label, Hint: m.fleetHint(r)})
	}
	if mineN == 0 && otherN == 0 {
		f.Items = append(f.Items, dialog.Item{Label: "nothing running", Header: true})
	}
	top.Title, top.Help, top.Items = f.Title, f.Help, f.Items
	if keep != nil {
		for i, r := range rows {
			if r.runID == keep.runID && r.name == keep.name && r.kind == keep.kind {
				top.Cursor = i
			}
		}
	}
	if top.Cursor >= len(rows) {
		top.Cursor = max(len(rows)-1, 0)
	}
	top.Preview = m.fleetPreview()
}

func (m *Model) fleetHint(r fleetRow) string {
	h := r.state
	if t := r.active; !t.IsZero() && r.state != "done" && r.state != "failed" && r.state != "stopped" {
		h += " " + pi.Age(t, m.now())
	} else if !r.started.IsZero() {
		h += " " + pi.Age(r.started, m.now())
	}
	return h
}

func (m *Model) selectedFleet() (fleetRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.fleet.rows) {
		return fleetRow{}, false
	}
	return m.fleet.rows[top.Cursor], true
}

func (m *Model) fleetPreview() []string {
	r, ok := m.selectedFleet()
	if !ok {
		return nil
	}
	head := fmt.Sprintf("%s · %s", r.name, r.state)
	if !r.started.IsZero() {
		head += " · started " + pi.Age(r.started, m.now())
	}
	if r.readOnly {
		head += " · read-only"
	}
	out := []string{head}
	if r.transcript == "" {
		return append(out, "no transcript yet")
	}
	if m.fleet.tailFor == r.transcript && len(m.fleet.tail) > 0 {
		out = append(out, m.fleet.tail...)
	} else if old := m.fleet.hist.tailOf(r.transcript); len(old) > 0 {
		out = append(out, old...) // the file is gone or unreadable: the last text read
	} else {
		out = append(out, "reading transcript…")
	}
	return out
}

// fleetKey handles the panel's keys.
func (m *Model) fleetKey(k string) (tea.Cmd, bool) {
	if m.followUp == "fleetsteer" { // a message is being typed: these are letters
		return nil, false
	}
	switch k {
	case "a":
		return m.openSettings(setAgents), true
	case "s", "x", "i":
		return m.askFleet(map[string]string{"s": "steer", "x": "stop", "i": "interrupt"}[k]), true
	case "r":
		return m.fleetLoad(), true
	case "[", "]":
		if top := m.dialogs.Top(); top != nil {
			top.DetailScroll = max(top.DetailScroll+map[string]int{"]": 5, "[": -5}[k], 0)
		}
		return nil, true
	case "up", "down", "j", "k":
		return nil, false
	}
	return nil, false
}

// afterMove refreshes the preview for the new row and reads its transcript.
func (m *Model) fleetMoved() tea.Cmd {
	m.rebuildFleet(m.dialogs.Top().Cursor)
	return m.fleetLoad()
}

func (m *Model) askFleet(kind string) tea.Cmd {
	r, ok := m.selectedFleet()
	if !ok {
		return nil
	}
	if r.readOnly {
		return m.showToast("that run belongs to another session: read-only")
	}
	if m.be == nil || !m.be.CanControlSubagents() {
		return m.showToast("controls need pi-subagents (not detected)")
	}
	if r.state == "done" || r.state == "failed" || r.state == "stopped" {
		return m.showToast("that run has finished")
	}
	m.fleet.act.kind, m.fleet.act.row = kind, r
	if kind == "steer" {
		m.followUp = "fleetsteer"
		m.OpenDialog(dialog.Frame{Title: "Steer " + r.name, Input: true, Placeholder: "message for the agent", Help: "enter send · esc cancel"})
		return nil
	}
	m.picker = "fleetconfirm"
	verb := map[string]string{"stop": "Stop", "interrupt": "Interrupt"}[kind]
	m.OpenDialog(dialog.Frame{
		Title:   verb + " " + r.name + "?",
		Items:   []dialog.Item{{Label: "Cancel"}, {Label: verb}},
		Preview: []string{r.name + " · " + r.state},
		Help:    "enter choose · esc back",
	})
	return nil
}

func (m *Model) backToFleet() {
	m.closeDialog()
	m.picker, m.followUp = "fleet", ""
	m.rebuildFleet(m.dialogs.Top().Cursor)
}

func (m *Model) confirmFleet() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 {
		m.backToFleet()
		return nil
	}
	kind, row := m.fleet.act.kind, m.fleet.act.row
	m.backToFleet()
	return m.sendFleet(kind, row, "")
}

func (m *Model) steerFleet(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		return m.showToast("a message is needed")
	}
	row := m.fleet.act.row
	m.backToFleet()
	return m.sendFleet("steer", row, text)
}

func (m *Model) sendFleet(kind string, r fleetRow, message string) tea.Cmd {
	be := m.be
	params := map[string]any{"id": r.target}
	if r.index >= 0 {
		params["index"] = r.index
	}
	if kind == "steer" {
		params["message"] = message
	}
	return func() tea.Msg {
		_, err := be.Subagents(context.Background(), kind, params)
		return fleetActMsg{what: kind, name: r.name, err: err}
	}
}

func (m *Model) fleetActed(msg fleetActMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast(msg.what + " " + msg.name + ": " + msg.err.Error())
	}
	past := map[string]string{"steer": "steered", "stop": "stopped", "interrupt": "interrupted"}[msg.what]
	cmds := []tea.Cmd{m.showToast(past + " " + msg.name)}
	if m.fleetOpen() {
		cmds = append(cmds, m.fleetLoad())
	}
	return tea.Batch(cmds...)
}

// ownRunRows lists one of this session's runs from its status file: the run, and for a
// workflow its steps (each step's transcript comes from the step's own run folder).
func ownRunRows(s subagents.Status, all []subagents.Status) []fleetRow {
	name := s.Mode
	var ag []string
	for _, st := range s.Steps {
		ag = append(ag, st.Agent)
	}
	if len(ag) > 0 {
		name = strings.Join(ag, ", ")
	}
	run := fleetRow{key: "run:" + s.RunID, kind: "run", runID: s.RunID, target: s.RunID, index: -1, name: name,
		state: subagents.NormState(s.State), started: s.Started, active: s.LastActivity}
	if len(s.Steps) <= 1 {
		run.transcript = firstTranscript(s)
		if len(s.Steps) == 1 {
			run.model, run.tokens, run.session = s.Steps[0].Model, s.Steps[0].Tokens.Total, s.Steps[0].SessionFile
		}
		return []fleetRow{run}
	}
	rows := []fleetRow{run}
	var kids []subagents.Status // the children's own run folders, in the order they started
	for _, c := range all {
		if c.ParentWorkflow == s.RunID && len(c.Steps) > 0 {
			kids = append(kids, c)
		}
	}
	sort.SliceStable(kids, func(i, j int) bool { return kids[i].Started.Before(kids[j].Started) })
	used := map[string]bool{}
	for i, st := range s.Steps {
		cr := fleetRow{key: fmt.Sprintf("child:%s:%d", s.RunID, i), kind: "child", runID: s.RunID, target: s.RunID, index: i,
			name: st.Agent, state: subagents.NormState(st.Status), started: s.Started, active: s.LastActivity, transcript: st.TranscriptPath,
			model: st.Model, tokens: st.Tokens.Total, session: st.SessionFile}
		for _, k := range kids { // the child's own folder knows its real state, transcript and model
			if !used[k.RunID] && k.Steps[0].Agent == st.Agent {
				used[k.RunID] = true
				cr.target, cr.index = k.RunID, -1
				cr.state = subagents.NormState(k.State)
				cr.transcript = firstTranscript(k)
				cr.model, cr.tokens, cr.session = k.Steps[0].Model, k.Steps[0].Tokens.Total, k.Steps[0].SessionFile
				cr.started, cr.active = k.Started, k.LastActivity
				break
			}
		}
		rows = append(rows, cr)
	}
	return rows
}
