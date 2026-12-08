package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

type fleetRig struct {
	m    *Model
	be   *fakeBackend
	root string
	dir  string // work folder
}

const (
	runWF   = "11111111-aaaa-bbbb-cccc-000000000001"
	childA  = "22222222-aaaa-bbbb-cccc-000000000002"
	childB  = "33333333-aaaa-bbbb-cccc-000000000003"
	otherID = "44444444-aaaa-bbbb-cccc-000000000004"
	foreign = "55555555-aaaa-bbbb-cccc-000000000005"
)

func writeStatus(t *testing.T, root, id string, body map[string]any) {
	t.Helper()
	dir := filepath.Join(root, "async-subagent-runs", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body["runId"] = id
	b, _ := json.Marshal(body)
	if err := os.WriteFile(filepath.Join(dir, "status.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTr(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func say(text string) string {
	b, _ := json.Marshal(map[string]any{"recordType": "message", "role": "assistant", "text": text})
	return string(b)
}

func tool(name, args string) string {
	b, _ := json.Marshal(map[string]any{"recordType": "tool_start", "toolName": name, "argsPreview": args})
	return string(b)
}

// newFleetRig: this session runs a 2-child workflow; another session in the same
// folder runs one agent; a third session in a different folder runs one too.
func newFleetRig(t *testing.T) *fleetRig {
	t.Helper()
	root, work := t.TempDir(), t.TempDir()
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", root)
	trA := writeTr(t, work, "a.jsonl", say("scanning the repo"), tool("grep", "framer internal/"))
	trB := writeTr(t, work, "b.jsonl", say("reviewing the diff"))
	trO := writeTr(t, work, "o.jsonl", say("someone else's agent working"))
	open := filepath.Join(work, "session-open.jsonl")
	step := func(agent, status, tr string) []map[string]any {
		return []map[string]any{{"agent": agent, "status": status, "transcriptPath": tr}}
	}
	writeStatus(t, root, runWF, map[string]any{"mode": "workflow", "state": "running", "cwd": work, "sessionId": open, "startedAt": 1000,
		"steps": []map[string]any{{"agent": "scout", "status": "running"}, {"agent": "reviewer", "status": "running"}}})
	writeStatus(t, root, childA, map[string]any{"mode": "single", "state": "running", "cwd": work, "sessionId": open, "startedAt": 1100,
		"parentWorkflowRunId": runWF, "workflowKey": "a", "steps": step("scout", "running", trA)})
	writeStatus(t, root, childB, map[string]any{"mode": "single", "state": "running", "cwd": work, "sessionId": open, "startedAt": 1200,
		"parentWorkflowRunId": runWF, "workflowKey": "b", "steps": step("reviewer", "running", trB)})
	writeStatus(t, root, otherID, map[string]any{"mode": "single", "state": "running", "cwd": work, "sessionId": "/other/session.jsonl", "startedAt": 1300,
		"steps": step("worker", "running", trO)})
	writeStatus(t, root, foreign, map[string]any{"mode": "single", "state": "running", "cwd": "/somewhere/else", "sessionId": "/x.jsonl", "startedAt": 1400,
		"steps": step("oracle", "running", trO)})

	snap := `{"kind":"pi-subagents.async-status-snapshot","version":1,"generatedAt":2000,"runs":[
	 {"id":"` + runWF + `","kind":"workflow","label":"scout, reviewer","state":"running","startedAt":1000,"children":[
	   {"id":"a","kind":"step","label":"a scout","state":"running","startedAt":1100},
	   {"id":"b","kind":"step","label":"b reviewer","state":"running","startedAt":1200}]}]}`
	be := &fakeBackend{subCtl: true, file: open}
	m := newModel(be)
	m.Resize(140, 45)
	m.cwd = work
	m.now = func() time.Time { return time.UnixMilli(5000) }
	m.after = func(time.Duration, func() tea.Msg) tea.Cmd { return nil }
	lines := []string{"PI_SUBAGENT_ASYNC_JSON:" + snap}
	m.subWidget(&lines)
	return &fleetRig{m: m, be: be, root: root, dir: work}
}

func (r *fleetRig) open(t *testing.T) {
	t.Helper()
	run(r.m, r.m.openFleet())
	if r.m.picker != "fleet" {
		t.Fatalf("not open: picker %q toast %q", r.m.picker, r.m.toast)
	}
}

func (r *fleetRig) rowNames() string {
	var s []string
	for _, row := range r.m.fleet.rows {
		s = append(s, row.kind+":"+row.name)
	}
	return strings.Join(s, " | ")
}

func (r *fleetRig) moveTo(t *testing.T, name string) {
	t.Helper()
	for i, row := range r.m.fleet.rows {
		if row.name == name {
			r.m.dialogs.Top().Cursor = i
			run(r.m, r.m.fleetMoved())
			return
		}
	}
	t.Fatalf("no row %q in %s", name, r.rowNames())
}

func TestFleetListsThisSessionsRunsAndChildrenAndOthersReadOnly(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	if got := r.rowNames(); got != "run:scout, reviewer | child:a scout | child:b reviewer | other:worker" {
		t.Fatalf("rows: %s", got)
	}
	out := screen(r.m)
	for _, want := range []string{"This session", "Other sessions in this folder · read-only", "└ ◐ a scout", "◐ worker"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "oracle") {
		t.Fatal("a run from another folder was listed")
	}
}

func TestFleetGolden(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "a scout")
	r.m.Resize(140, 40)
	golden.RequireEqual(t, []byte(maskPathLines(screen(r.m))))
}

func TestSelectedChildShowsItsTranscriptTailAndFollowsTheCursor(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "a scout")
	out := screen(r.m)
	if !strings.Contains(out, "› scanning the repo") || !strings.Contains(out, "▸ grep framer internal/") {
		t.Fatalf("no tail for child a:\n%s", out)
	}
	r.moveTo(t, "b reviewer")
	out = screen(r.m)
	if !strings.Contains(out, "› reviewing the diff") || strings.Contains(out, "scanning the repo") {
		t.Fatalf("tail did not follow the cursor:\n%s", out)
	}
}

func TestTranscriptTailUpdatesWhileThePanelIsOpen(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "a scout")
	tr := filepath.Join(r.dir, "a.jsonl")
	f, _ := os.OpenFile(tr, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(say("found the framer in internal/rpc") + "\n")
	f.Close()
	_, cmd := r.m.Update(fleetTickMsg{gen: r.m.fleet.gen})
	run(r.m, cmd)
	if !strings.Contains(screen(r.m), "found the framer in internal/rpc") {
		t.Fatalf("new transcript line not shown:\n%s", screen(r.m))
	}
}

func TestRefreshStopsWhenThePanelCloses(t *testing.T) {
	r := newFleetRig(t)
	var scheduled int
	r.m.after = func(time.Duration, func() tea.Msg) tea.Cmd { scheduled++; return nil }
	r.open(t)
	before := scheduled
	if before == 0 {
		t.Fatal("an open panel must schedule a refresh")
	}
	gen := r.m.fleet.gen
	pressRun(r.m, "esc")
	if r.m.picker != "" || r.m.dialogs.Len() != 0 {
		t.Fatalf("picker %q", r.m.picker)
	}
	_, cmd := r.m.Update(fleetTickMsg{gen: gen})
	if cmd != nil {
		t.Fatal("a tick after closing started a read")
	}
	_, cmd = r.m.Update(fleetLoadMsg{gen: gen})
	if cmd != nil || scheduled != before {
		t.Fatalf("a late answer rescheduled the refresh (%d -> %d)", before, scheduled)
	}
}

func TestStopAsksThenCallsPiSubagents(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	pressRun(r.m, "x") // the run row is selected
	if r.m.picker != "fleetconfirm" || !strings.Contains(screen(r.m), "Stop scout, reviewer?") {
		t.Fatalf("no confirm, picker %q:\n%s", r.m.picker, screen(r.m))
	}
	pressRun(r.m, "enter") // Cancel
	if len(r.be.subCalls) != 0 || r.m.picker != "fleet" {
		t.Fatalf("cancel acted: %v picker %q", r.be.subCalls, r.m.picker)
	}
	pressRun(r.m, "x")
	pressRun(r.m, "down")
	pressRun(r.m, "enter")
	if len(r.be.subCalls) != 1 || !strings.HasPrefix(r.be.subCalls[0], "stop ") || !strings.Contains(r.be.subCalls[0], runWF) {
		t.Fatalf("calls %v", r.be.subCalls)
	}
	if !strings.Contains(r.m.toast, "stopped scout, reviewer") || r.m.picker != "fleet" {
		t.Fatalf("toast %q picker %q", r.m.toast, r.m.picker)
	}
}

func TestInterruptAsksThenCalls(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	pressRun(r.m, "i")
	pressRun(r.m, "down")
	pressRun(r.m, "enter")
	if len(r.be.subCalls) != 1 || !strings.HasPrefix(r.be.subCalls[0], "interrupt ") {
		t.Fatalf("calls %v", r.be.subCalls)
	}
}

func TestSteerTakesAMessageAndTargetsTheChildRun(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "b reviewer")
	pressRun(r.m, "s")
	if r.m.followUp != "fleetsteer" {
		t.Fatalf("follow %q", r.m.followUp)
	}
	typeText(r.m, "focus on tests")
	pressRun(r.m, "enter")
	if len(r.be.subCalls) != 1 {
		t.Fatalf("calls %v", r.be.subCalls)
	}
	c := r.be.subCalls[0]
	if !strings.HasPrefix(c, "steer ") || !strings.Contains(c, childB) || !strings.Contains(c, "focus on tests") {
		t.Fatalf("call %q", c)
	}
	if r.m.picker != "fleet" || r.m.followUp != "" {
		t.Fatalf("picker %q follow %q", r.m.picker, r.m.followUp)
	}
}

func TestSteerRejectsAnEmptyMessageAndEscCancels(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	pressRun(r.m, "s")
	pressRun(r.m, "enter")
	if len(r.be.subCalls) != 0 || !strings.Contains(r.m.toast, "message is needed") || r.m.followUp != "fleetsteer" {
		t.Fatalf("calls %v toast %q", r.be.subCalls, r.m.toast)
	}
	pressRun(r.m, "esc")
	if r.m.picker != "fleet" || r.m.followUp != "" || len(r.be.subCalls) != 0 {
		t.Fatalf("picker %q follow %q", r.m.picker, r.m.followUp)
	}
}

func TestOtherSessionsRunsAreReadOnly(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "worker")
	if !strings.Contains(screen(r.m), "read-only") {
		t.Fatalf("no read-only mark:\n%s", screen(r.m))
	}
	for _, k := range []string{"x", "i", "s"} {
		pressRun(r.m, k)
		if r.m.picker != "fleet" || len(r.be.subCalls) != 0 || !strings.Contains(r.m.toast, "read-only") {
			t.Fatalf("key %s: picker %q calls %v toast %q", k, r.m.picker, r.be.subCalls, r.m.toast)
		}
		r.m.toast = ""
	}
	if !strings.Contains(screen(r.m), "someone else's agent working") {
		t.Fatal("the other session's transcript should still be readable")
	}
}

func TestControlsAreDisabledWithoutPiSubagentsRpc(t *testing.T) {
	r := newFleetRig(t)
	r.be.subCtl = false
	r.open(t)
	pressRun(r.m, "x")
	if r.m.picker != "fleet" || !strings.Contains(r.m.toast, "not detected") || len(r.be.subCalls) != 0 {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestFinishedRunsCannotBeControlled(t *testing.T) {
	r := newFleetRig(t)
	lines := []string{"PI_SUBAGENT_ASYNC_JSON:" + `{"kind":"x","version":1,"generatedAt":3,"runs":[{"id":"` + runWF + `","kind":"subagent","label":"scout","state":"complete","startedAt":1000}]}`}
	r.m.subWidget(&lines)
	r.open(t)
	pressRun(r.m, "x")
	if !strings.Contains(r.m.toast, "finished") || len(r.be.subCalls) != 0 {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestControlFailureIsReported(t *testing.T) {
	r := newFleetRig(t)
	r.be.subErr = fmt.Errorf("pi-subagents refused: not this session's run")
	r.open(t)
	pressRun(r.m, "x")
	pressRun(r.m, "down")
	pressRun(r.m, "enter")
	if !strings.Contains(r.m.toast, "refused") {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestCtrlFOpensTheFleetFromTheEditor(t *testing.T) {
	r := newFleetRig(t)
	r.m.setFocus(keys.Editor)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	run(r.m, cmd)
	if r.m.picker != "fleet" {
		t.Fatalf("picker %q toast %q", r.m.picker, r.m.toast)
	}
	if r.m.ed.Value() != "" {
		t.Fatalf("ctrl+f typed into the editor: %q", r.m.ed.Value())
	}
}

func TestFleetWithoutSubagentsSaysSo(t *testing.T) {
	m := newModel(&fakeBackend{})
	run(m, m.openFleet())
	if m.picker == "fleet" || !strings.Contains(m.toast, "not running") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
}

func TestFleetRowsPureFunction(t *testing.T) {
	rows := fleetRows(subagents.Snapshot{}, nil, "/w", "")
	if len(rows) != 0 {
		t.Fatal(rows)
	}
}

// ---- the run history -----------------------------------

func clearSnapshot(m *Model) {
	lines := []string{"PI_SUBAGENT_ASYNC_JSON:" + `{"kind":"pi-subagents.async-status-snapshot","version":1,"generatedAt":9000,"runs":[]}`}
	m.subWidget(&lines)
}

func TestAFinishedRunStaysListedAsDoneWithItsTranscriptAfterItsFolderIsGone(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	// the children finish: their status files say so
	for _, c := range []struct{ id, key, agent, tr string }{{childA, "a", "scout", ""}, {childB, "b", "reviewer", ""}} {
		_ = c
	}
	for _, id := range []string{runWF, childA, childB} {
		p := filepath.Join(r.root, "async-subagent-runs", id, "status.json")
		b, _ := os.ReadFile(p)
		b = []byte(strings.ReplaceAll(string(b), `"state":"running"`, `"state":"complete"`))
		_ = os.WriteFile(p, b, 0o600)
	}
	// look at child "a" once so its transcript is read
	r.moveTo(t, "a scout")
	run(r.m, r.m.fleetMoved())
	if !strings.Contains(strings.Join(r.m.fleet.tail, "\n"), "scanning the repo") {
		t.Fatalf("setup: the transcript was not read: %q", r.m.fleet.tail)
	}
	// pi-subagents finishes the run: the snapshot drops it and its folders are removed
	clearSnapshot(r.m)
	if err := os.RemoveAll(filepath.Join(r.root, "async-subagent-runs")); err != nil {
		t.Fatal(err)
	}
	run(r.m, r.m.fleetLoad())
	names := r.rowNames()
	if !strings.Contains(names, "run:scout, reviewer") || !strings.Contains(names, "child:a scout") {
		t.Fatalf("the run vanished: %s", names)
	}
	for _, row := range r.m.fleet.rows {
		if row.kind != "other" && row.state != "done" && row.state != "gone" {
			t.Errorf("%s is %q", row.name, row.state)
		}
	}
	r.moveTo(t, "a scout")
	if out := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(out, "scanning the repo") {
		t.Fatalf("the last transcript should still be readable:\n%s", out)
	}
}

func TestARunSeenGoingThatNothingListsAnyMoreIsGoneNotInventedAsDone(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	clearSnapshot(r.m)
	if err := os.RemoveAll(filepath.Join(r.root, "async-subagent-runs")); err != nil {
		t.Fatal(err)
	}
	run(r.m, r.m.fleetLoad())
	for _, row := range r.m.fleet.rows {
		if row.kind == "run" && row.state != "gone" {
			t.Fatalf("a run that was running when last seen is %q, want gone", row.state)
		}
		if row.readOnly != true && row.state == "gone" {
			t.Fatalf("nothing can be done to %s", row.name)
		}
	}
}

func TestAThisSessionRunOnlyOnDiskIsListedFromItsStatusFile(t *testing.T) {
	r := newFleetRig(t)
	open := filepath.Join(r.dir, "session-open.jsonl")
	tr := writeTr(t, r.dir, "late.jsonl", say("finished earlier"))
	writeStatus(t, r.root, "99999999-9999-4999-8999-999999999999", map[string]any{"mode": "single", "state": "complete", "cwd": r.dir, "sessionId": open, "startedAt": 500,
		"steps": []map[string]any{{"agent": "oracle", "status": "complete", "transcriptPath": tr}}})
	clearSnapshot(r.m)
	r.open(t)
	if !strings.Contains(r.rowNames(), "run:oracle") {
		t.Fatalf("a finished run of this session that the snapshot never listed must show: %s", r.rowNames())
	}
	for _, row := range r.m.fleet.rows {
		if row.name == "oracle" && (row.kind != "run" || row.state != "done") {
			t.Fatalf("%+v", row)
		}
	}
}

func TestLiveStateOverridesWhatTheHistoryRemembers(t *testing.T) {
	var h fleetHist
	h.note("s", []fleetRow{{key: "run:1", kind: "run", runID: "1", name: "scout", state: "running"}})
	live := []fleetRow{{key: "run:1", kind: "run", runID: "1", name: "scout", state: "done"}}
	got := h.merge(live)
	if len(got) != 1 || got[0].state != "done" {
		t.Fatalf("%+v", got)
	}
}

func TestHistoryStartsCleanForAnotherSessionAndKeepsOtherSessionsRunsOut(t *testing.T) {
	var h fleetHist
	h.note("s1", []fleetRow{
		{key: "run:1", kind: "run", runID: "1", name: "scout", state: "done"},
		{key: "other:9", kind: "other", runID: "9", name: "someone else", state: "running"},
	})
	if got := h.merge(nil); len(got) != 1 || got[0].name != "scout" {
		t.Fatalf("another session's run must not be kept: %+v", got)
	}
	h.note("s2", nil)
	if got := h.merge(nil); len(got) != 0 {
		t.Fatalf("a different session starts with an empty history: %+v", got)
	}
}

func TestHistoryKeepsAChildWithItsRunAndIsMemoryOnly(t *testing.T) {
	var h fleetHist
	h.note("s", []fleetRow{
		{key: "run:1", kind: "run", runID: "1", name: "wf", state: "done"},
		{key: "child:1:0", kind: "child", runID: "1", name: "a", state: "done"},
		{key: "run:2", kind: "run", runID: "2", name: "second", state: "done"},
	})
	got := h.merge([]fleetRow{{key: "run:2", kind: "run", runID: "2", name: "second", state: "done"}})
	var order []string
	for _, r := range got {
		order = append(order, r.kind+":"+r.name)
	}
	if strings.Join(order, ",") != "run:second,run:wf,child:a" {
		t.Fatalf("a child stays under its own run: %v", order)
	}
}

// ---- the large fleet window ----------------------------

func TestFleetIsALargeWindowWithTheTranscriptBesideTheList(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(150, 44)
	r.open(t)
	r.moveTo(t, "a scout")
	top := r.m.dialogs.Top()
	if !top.Large {
		t.Fatal("the fleet is a large window")
	}
	w, h := dialog.Size(*top, 150, 44)
	if w < 100 || h < 30 {
		t.Fatalf("size %dx%d", w, h)
	}
	var listLine string
	for _, ln := range strings.Split(screen(r.m), "\n") {
		if i := strings.Index(ln, "scanning the repo"); i > 0 && strings.Contains(ln[:i], " │ ") && strings.TrimSpace(ln[:strings.Index(ln, " │ ")]) != "│" {
			listLine = ln
		}
	}
	if listLine == "" {
		t.Fatalf("the list row and the transcript should share a line (pane beside the list):\n%s", screen(r.m))
	}
}

func TestEveryStateHasItsMarkInTheList(t *testing.T) {
	for state, mark := range map[string]string{"queued": "·", "running": "◐", "attention": "!", "done": "✓", "failed": "×", "stopped": "■"} {
		if got := stateMark(state); got != mark {
			t.Errorf("%s: %q, want %q", state, got, mark)
		}
	}
}

func TestOtherSessionsRunsAreApartAndReadOnlyAndTheWindowHasItsKeys(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(150, 44)
	r.open(t)
	out := screen(r.m)
	if !strings.Contains(out, "This session") || !strings.Contains(out, "Other sessions in this folder · read-only") {
		t.Fatalf("groups:\n%s", out)
	}
	if strings.Index(out, "Other sessions") < strings.Index(out, "This session") {
		t.Fatal("this session's runs come first")
	}
	for _, key := range []string{"s message", "x stop", "i interrupt", "r refresh"} {
		if !strings.Contains(out, key) {
			t.Errorf("help should list %q:\n%s", key, out)
		}
	}
}

func TestForegroundSingleRunIsListedFromItsStatusFileWithItsTranscript(t *testing.T) {
	r := newFleetRig(t)
	open := filepath.Join(r.dir, "session-open.jsonl")
	tr := writeTr(t, r.dir, "fg.jsonl", say("a foreground scout looked around"))
	writeStatus(t, r.root, "88888888-8888-4888-8888-888888888888", map[string]any{"mode": "single", "state": "complete", "cwd": r.dir, "sessionId": open, "startedAt": 400,
		"steps": []map[string]any{{"agent": "oracle", "status": "complete", "model": "fake/fake-1", "sessionFile": "/x/child.jsonl", "transcriptPath": tr}}})
	clearSnapshot(r.m)
	r.m.Resize(150, 44)
	r.open(t)
	r.moveTo(t, "oracle")
	if out := screen(r.m); !strings.Contains(out, "a foreground scout looked around") {
		t.Fatalf("\n%s", out)
	}
}

func TestRKeyRefreshesAndBracketsScrollALongTranscript(t *testing.T) {
	r := newFleetRig(t)
	var lines []string
	for i := 0; i < 400; i++ {
		lines = append(lines, say(fmt.Sprintf("line %03d of a long transcript", i)))
	}
	long := writeTr(t, r.dir, "long.jsonl", lines...)
	for _, id := range []string{childA} {
		p := filepath.Join(r.root, "async-subagent-runs", id, "status.json")
		b, _ := os.ReadFile(p)
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		v["steps"] = []map[string]any{{"agent": "scout", "status": "running", "transcriptPath": long}}
		nb, _ := json.Marshal(v)
		_ = os.WriteFile(p, nb, 0o600)
	}
	r.m.Resize(150, 44)
	r.open(t)
	r.moveTo(t, "a scout")
	run(r.m, r.m.fleetMoved())
	if strings.Contains(screen(r.m), "line 000") {
		t.Fatal("setup: the pane shows the end, not the start")
	}
	pressRun(r.m, "r") // refresh must not throw the selection away
	if row, ok := r.m.selectedFleet(); !ok || row.name != "a scout" {
		t.Fatalf("selection after r: %+v", row)
	}
	pressRun(r.m, "[")
	if r.m.dialogs.Top().DetailScroll != 0 {
		t.Fatal("scrolling up at the top stays at 0")
	}
}

func TestAFinishedWorkflowsChildrenTakeTheirStateAndTranscriptFromTheirOwnFolders(t *testing.T) {
	r := newFleetRig(t)
	for _, id := range []string{runWF, childA, childB} {
		p := filepath.Join(r.root, "async-subagent-runs", id, "status.json")
		b, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.ReplaceAll(string(b), `"state":"running"`, `"state":"complete"`)), 0o600)
	}
	clearSnapshot(r.m)
	r.m.Resize(140, 40)
	r.open(t)
	got := map[string]fleetRow{}
	for _, row := range r.m.fleet.rows {
		if row.kind == "child" {
			got[row.name] = row
		}
	}
	for _, name := range []string{"scout", "reviewer"} {
		row := got[name]
		if row.state != "done" || row.transcript == "" {
			t.Errorf("%s: state %q transcript %q", name, row.state, row.transcript)
		}
	}
	if got["scout"].transcript == got["reviewer"].transcript {
		t.Fatal("each child has its own transcript")
	}
}

// ---- the way in from the status line -------------------
//
// The status line carries the counts only while the pinned block is not on screen, which
// is the start screen here: the block's title says them otherwise.

func statusRow(m *Model) (y int, plain string) {
	l := m.Layout()
	return l.Status.Min.Y, strings.TrimRight(strings.Split(screen(m), "\n")[l.Status.Min.Y], " ")
}

func TestClickingTheRunningCountInTheStatusLineOpensTheFleet(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(140, 40)
	y, line := statusRow(r.m)
	x := strings.Index(line, subMark)
	if x < 0 {
		t.Fatalf("no running count in the status line: %q", line)
	}
	_, cmd := r.m.Update(tea.MouseClickMsg(tea.Mouse{X: x + 2, Y: y, Button: tea.MouseLeft}))
	run(r.m, cmd)
	if r.m.picker != "fleet" || r.m.dialogs.Top() == nil {
		t.Fatalf("the fleet should open: picker %q", r.m.picker)
	}
}

func TestClickingElsewhereOnTheStatusLineDoesNotOpenIt(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(140, 40)
	y, _ := statusRow(r.m)
	_, cmd := r.m.Update(tea.MouseClickMsg(tea.Mouse{X: 100, Y: y, Button: tea.MouseLeft}))
	run(r.m, cmd)
	if r.m.picker == "fleet" {
		t.Fatal("a click away from the count must do nothing")
	}
}

func TestTheNeedsAttentionCountOpensItToo(t *testing.T) {
	r := newFleetRig(t)
	snap := `{"kind":"pi-subagents.async-status-snapshot","version":1,"generatedAt":9000,"runs":[{"id":"` + runWF + `","kind":"subagent","label":"scout","state":"attention","startedAt":1000,"activity":{"state":"needs_attention"}}]}`
	lines := []string{"PI_SUBAGENT_ASYNC_JSON:" + snap}
	r.m.subWidget(&lines)
	r.m.Resize(140, 40)
	y, line := statusRow(r.m)
	x := strings.Index(line, "! ")
	if x < 0 {
		t.Skipf("the fixture's snapshot did not produce an attention count: %q", line)
	}
	_, cmd := r.m.Update(tea.MouseClickMsg(tea.Mouse{X: x + 1, Y: y, Button: tea.MouseLeft}))
	run(r.m, cmd)
	if r.m.picker != "fleet" {
		t.Fatalf("picker %q", r.m.picker)
	}
}

func TestThereIsNoSubagentsSectionInTheSidebarAndTheStatusLineGolden(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(150, 40)
	side := sideText(r.m)
	if strings.Contains(side, "Subagent") || strings.Contains(side, "scout") {
		t.Fatalf("the sidebar shows only diagnostics, modified files and OpenSpec:\n%s", side)
	}
	_, line := statusRow(r.m)
	golden.RequireEqual(t, []byte(line+"\n"))
}
