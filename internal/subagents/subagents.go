// Package subagents reads pi-subagents' state for the fleet panel (design W2):
// the async status snapshot Pi sends as a widget, and the status.json files each
// background run keeps on disk. It only reads; controls go through the bridge.
package subagents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WidgetKey is the setWidget key pi-subagents uses for its snapshot.
const WidgetKey = "subagent-async"

const snapshotPrefix = "PI_SUBAGENT_ASYNC_JSON:"

// Node is a run or one of its children in the snapshot.
type Node struct {
	ID           string
	Kind         string // subagent, workflow, step
	Label        string
	State        string // queued, running, attention, done, failed, stopped
	Started      time.Time
	Updated      time.Time
	Ended        time.Time
	LastActivity time.Time
	Turns        int
	Children     []Node
}

// Active reports whether the node is still going.
func (n Node) Active() bool {
	return n.State == "queued" || n.State == "running" || n.State == "attention"
}

// Snapshot is one parsed widget.
type Snapshot struct {
	At   time.Time
	Runs []Node
}

// NormState maps pi-subagents' state words onto six: queued, running,
// attention, done, failed and stopped.
func NormState(s string) string {
	switch strings.ToLower(s) {
	case "queued", "pending", "waiting":
		return "queued"
	case "running", "started", "active", "in_progress":
		return "running"
	case "needs_attention", "needs-attention", "attention", "blocked":
		return "attention"
	case "complete", "completed", "done", "ok", "success", "succeeded":
		return "done"
	case "failed", "error", "errored", "timeout", "timed_out":
		return "failed"
	case "stopped", "cancelled", "canceled", "interrupted", "aborted":
		return "stopped"
	}
	return "running"
}

type rawNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	State     string `json:"state"`
	StartedAt int64  `json:"startedAt"`
	UpdatedAt int64  `json:"updatedAt"`
	EndedAt   int64  `json:"endedAt"`
	Activity  struct {
		State          string `json:"state"`
		LastActivityAt int64  `json:"lastActivityAt"`
		TurnCount      int    `json:"turnCount"`
	} `json:"activity"`
	Children []rawNode `json:"children"`
}

func ms(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

func (r rawNode) node() Node {
	n := Node{
		ID: r.ID, Kind: r.Kind, Label: r.Label, State: NormState(r.State),
		Started: ms(r.StartedAt), Updated: ms(r.UpdatedAt), Ended: ms(r.EndedAt),
		LastActivity: ms(r.Activity.LastActivityAt), Turns: r.Activity.TurnCount,
	}
	// activity.state can say "needs attention" while the run state is still "running"
	if st := r.Activity.State; st != "" && NormState(st) == "attention" && n.Active() {
		n.State = "attention"
	}
	for _, c := range r.Children {
		n.Children = append(n.Children, c.node())
	}
	return n
}

// ParseWidget finds the snapshot line among a widget's lines. ok is false when
// the widget carries none (a cleared widget, or another extension's).
func ParseWidget(lines []string) (Snapshot, bool) {
	for _, ln := range lines {
		body, found := strings.CutPrefix(ln, snapshotPrefix)
		if !found {
			continue
		}
		var s struct {
			Kind        string    `json:"kind"`
			Version     int       `json:"version"`
			GeneratedAt int64     `json:"generatedAt"`
			Runs        []rawNode `json:"runs"`
		}
		if json.Unmarshal([]byte(body), &s) != nil || s.Version != 1 {
			return Snapshot{}, false
		}
		snap := Snapshot{At: ms(s.GeneratedAt)}
		for _, r := range s.Runs {
			snap.Runs = append(snap.Runs, r.node())
		}
		return snap, true
	}
	return Snapshot{}, false
}

// Counts returns how many top-level runs are going and how many need attention
// (a run needs attention when it or one of its children does).
func (s Snapshot) Counts() (running, attention int) {
	for _, r := range s.Runs {
		if !r.Active() {
			continue
		}
		if needsAttention(r) {
			attention++
		} else {
			running++
		}
	}
	return
}

func needsAttention(n Node) bool {
	if n.State == "attention" {
		return true
	}
	for _, c := range n.Children {
		if c.Active() && needsAttention(c) {
			return true
		}
	}
	return false
}

// TempRoot is where pi-subagents keeps its runtime state: $PI_SUBAGENTS_TEMP_ROOT,
// else <tmpdir>/pi-subagents-uid-<uid>, where tmpdir is $TMPDIR or /tmp. The
// child Pi inherits creampi's environment, so the values agree.
func TempRoot(getenv func(string) string, uid int) string {
	if r := strings.TrimSpace(getenv("PI_SUBAGENTS_TEMP_ROOT")); r != "" {
		abs, err := filepath.Abs(r)
		if err != nil {
			return r
		}
		return abs
	}
	tmp := getenv("TMPDIR")
	if tmp == "" {
		tmp = "/tmp"
	}
	return filepath.Join(strings.TrimRight(tmp, "/"), "pi-subagents-uid-"+strconv.Itoa(uid))
}

// Step is one agent in a background run.
type Step struct {
	Agent          string `json:"agent"`
	Status         string `json:"status"`
	Model          string `json:"model"`
	SessionFile    string `json:"sessionFile"`
	TranscriptPath string `json:"transcriptPath"`
	SessionName    string `json:"sessionName"`
	Description    string `json:"description"`
	StartedAt      int64  `json:"startedAt"`
	EndedAt        int64  `json:"endedAt"`
	TurnCount      int    `json:"turnCount"`
	ToolCount      int    `json:"toolCount"`
	ContextLimit   int    `json:"contextLimit"`
	RecentTools    []struct {
		Tool string `json:"tool"`
		Args string `json:"args"`
	} `json:"recentTools"`
	RecentOutput []string `json:"recentOutput"`
	Tokens       struct {
		Total  int `json:"total"`
		Window int `json:"window"` // what the child's context holds now
	} `json:"tokens"`
}

// Status is one run's status.json.
type Status struct {
	RunID          string
	SessionFile    string // the Pi session that launched it
	Mode           string
	State          string
	Cwd            string
	Started        time.Time
	LastActivity   time.Time
	Steps          []Step
	ParentWorkflow string // the workflow run this one is a child of
	WorkflowKey    string
	Dir            string
}

// Active reports whether the run is still going.
func (s Status) Active() bool {
	switch NormState(s.State) {
	case "queued", "running", "attention":
		return true
	}
	return false
}

type rawStatus struct {
	RunID          string `json:"runId"`
	SessionID      string `json:"sessionId"`
	Mode           string `json:"mode"`
	State          string `json:"state"`
	Cwd            string `json:"cwd"`
	StartedAt      int64  `json:"startedAt"`
	LastActivityAt int64  `json:"lastActivityAt"`
	Steps          []Step `json:"steps"`
	Parent         string `json:"parentWorkflowRunId"`
	WorkflowKey    string `json:"workflowKey"`
}

// ParseStatus reads one status.json.
func ParseStatus(b []byte) (Status, bool) {
	var r rawStatus
	if json.Unmarshal(b, &r) != nil || r.RunID == "" {
		return Status{}, false
	}
	return Status{
		RunID: r.RunID, SessionFile: r.SessionID, Mode: r.Mode, State: NormState(r.State), Cwd: r.Cwd,
		Started: ms(r.StartedAt), LastActivity: ms(r.LastActivityAt), Steps: r.Steps,
		ParentWorkflow: r.Parent, WorkflowKey: r.WorkflowKey,
	}, true
}

// ReadStatuses reads every run's status.json under root, newest first. A folder
// without a readable status.json is skipped (runs are cleaned up while we look).
func ReadStatuses(root string) []Status { return ReadStatusesSince(root, time.Time{}) }

// ReadStatusesSince is ReadStatuses for the runs whose status.json was written at or after since.
// A run folder is never removed by pi-subagents, so the folder holds every run there ever was; the
// pinned block asks once a second and wants only the runs that can still be going, which were all
// written after the oldest of them started.
func ReadStatusesSince(root string, since time.Time) []Status {
	dir := filepath.Join(root, "async-subagent-runs")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Status
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		file := filepath.Join(dir, e.Name(), "status.json")
		if !since.IsZero() {
			if fi, err := os.Stat(file); err != nil || fi.ModTime().Before(since) {
				continue
			}
		}
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if st, ok := ParseStatus(b); ok {
			st.Dir = filepath.Join(dir, e.Name())
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// Cards turns this session's active runs into the same child shape the inline
// row shows, so the pinned block and the row cannot drift apart. Foreground
// runs are skipped: their tool row already carries the detail. Nothing is read
// from disk here; the caller passes what it already loaded.
func (s Snapshot) Cards(statuses []Status, now time.Time) []Card {
	ix := indexStatuses(statuses)
	var out []Card
	for _, run := range s.Runs {
		if !run.Active() {
			continue
		}
		if len(run.Children) == 0 {
			out = append(out, cardOf(run, ix.step(run.ID, run.ID, -1), run.ID, run.ID, -1, now))
			continue
		}
		for i, c := range run.Children {
			if !c.Active() {
				continue
			}
			key := run.ID + "/" + c.ID
			out = append(out, cardOf(c, ix.step(run.ID, key, i), run.ID, key, i, now))
		}
	}
	return out
}

// statusIndex finds the status file that describes a child.
type statusIndex struct {
	byRun map[string]Status // a run's own file
	child map[string]Status // a workflow child's own file, by the parent run and the child's key
}

func indexStatuses(statuses []Status) statusIndex {
	ix := statusIndex{map[string]Status{}, map[string]Status{}}
	for _, st := range statuses {
		ix.byRun[st.RunID] = st
		if st.ParentWorkflow != "" && st.WorkflowKey != "" {
			ix.child[st.ParentWorkflow+"/"+st.WorkflowKey] = st
		}
	}
	return ix
}

// stepInfo is what a status file says about one child.
type stepInfo struct {
	step  *Step
	state string    // the child's own state, which a run that is still going may not share
	ended time.Time // zero when the file does not say
}

// step finds a child's step. A workflow child has a run folder of its own, keyed by the parent run and
// the child's key; any other child is step i of its run's file (a single run lists itself as "step:0").
func (ix statusIndex) step(runID, key string, i int) stepInfo {
	if st, ok := ix.child[key]; ok && len(st.Steps) > 0 {
		return stepInfo{&st.Steps[0], NormState(st.State), st.LastActivity}
	}
	st, ok := ix.byRun[runID]
	if !ok {
		return stepInfo{}
	}
	if i >= len(st.Steps) || (i < 0 && len(st.Steps) == 0) { // the file lists no such step: what it says of the run
		return stepInfo{state: NormState(st.State), ended: st.LastActivity}
	}
	if i < 0 {
		return stepInfo{&st.Steps[0], NormState(st.State), st.LastActivity}
	}
	step := &st.Steps[i]
	info := stepInfo{step: step, state: NormState(step.Status), ended: ms(step.EndedAt)}
	if step.Status == "" {
		info.state = NormState(st.State)
	}
	return info
}

// Final is how a card ended: the state the snapshot or its status file gives it once it is no longer
// going, and the card as that file last described it. ok is false while neither says it ended (the
// snapshot drops a finished run at once, and its status file is read a moment later).
func (s Snapshot) Final(c Card, statuses []Status, now time.Time) (Card, bool) {
	info := indexStatuses(statuses).step(c.RunID, c.Key, c.Step)
	state := ""
	for _, run := range s.Runs {
		if run.ID == c.Key && !run.Active() {
			state = run.State
		}
		for _, ch := range run.Children {
			if run.ID+"/"+ch.ID == c.Key && !ch.Active() {
				state = ch.State
			}
		}
	}
	if state == "" && info.state != "" && !(Node{State: info.state}).Active() {
		state = info.state
	}
	if state == "" {
		return c, false
	}
	out := c
	if info.step != nil {
		out = cardOf(Node{Label: c.Name, Started: c.Started}, info, c.RunID, c.Key, c.Step, now)
	}
	out.State, out.Ended = state, info.ended
	if out.Ended.IsZero() {
		out.Ended = c.Ended // what was noted when it was first seen to have ended
	}
	if out.Ended.IsZero() {
		out.Ended = now
	}
	return out, true
}

// Card is one child as the pinned block shows it.
type Card struct {
	Key   string // the run, or the run and the child's key: the same child keeps it between snapshots
	RunID string // the top-level run, which the fleet window lists it under
	Step  int    // its place among the run's children, -1 for a run without any
	Name  string // the child's label (a workflow key), or its agent
	Agent string // the agent it runs as

	State, Task, Tool, ToolArgs, Output, Model string
	Started, Ended                             time.Time
	Tokens, Tools, Turns                       int
	Window, ContextLimit                       int // tokens in the child's context, and how many fit
	Background                                 bool
}

// redacted is what pi-subagents writes for a background run's prompt.
const redacted = "[prompt redacted]"

func cardOf(n Node, info stepInfo, runID, key string, step int, now time.Time) Card {
	c := Card{Key: key, RunID: runID, Step: step, Name: n.Label, State: n.State, Started: n.Started, Background: true}
	if step0 := info.step; step0 != nil {
		c.Agent, c.Model = step0.Agent, step0.Model
		c.Tokens, c.Window, c.ContextLimit = step0.Tokens.Total, step0.Tokens.Window, step0.ContextLimit
		c.Tools, c.Turns = step0.ToolCount, step0.TurnCount
		if c.Name == "" {
			c.Name = step0.Agent
		}
		c.Task = oneLine(step0.Description, 200)
		if c.Task == "" || c.Task == redacted { // the session's name starts with the task: "reviewer: Review the …"
			c.Task = ""
			if _, rest, ok := strings.Cut(step0.SessionName, ": "); ok {
				c.Task = oneLine(rest, 200)
			}
		}
		if step0.StartedAt > 0 {
			c.Started = ms(step0.StartedAt)
		}
		if len(step0.RecentTools) > 0 {
			last := step0.RecentTools[len(step0.RecentTools)-1]
			c.Tool, c.ToolArgs = last.Tool, oneLine(last.Args, 120)
		}
		for i := len(step0.RecentOutput) - 1; i >= 0; i-- {
			if s := oneLine(step0.RecentOutput[i], 200); s != "" {
				c.Output = s
				break
			}
		}
	}
	if c.Started.IsZero() {
		c.Started = now
	}
	return c
}
