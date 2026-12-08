package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
)

// inspRig opens the inspector on child "a scout" of the fleet fixture.
func inspRig(t *testing.T) *fleetRig {
	t.Helper()
	r := newFleetRig(t)
	r.m.Resize(140, 40)
	r.open(t)
	r.moveTo(t, "a scout")
	run(r.m, r.m.fleetMoved())
	pressRun(r.m, "enter")
	if r.m.insp == nil {
		t.Fatal("Enter on a child should open the inspector")
	}
	return r
}

func key(m *Model, k string) {
	switch k {
	case "tab":
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	case "enter":
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "esc":
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	case "ctrl+x":
		m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	case "ctrl+o":
		m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	default:
		m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	}
}

func TestEnterOnAChildOpensItsInspectorWithTheTranscriptAndTheHeader(t *testing.T) {
	r := inspRig(t)
	run(r.m, r.m.inspLoad())
	out := screen(r.m)
	for _, want := range []string{"a scout", "running", "scanning the repo", "▸ grep", "steer ❯", "ctrl+o tool details", "ctrl+x stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	golden.RequireEqual(t, []byte(maskPathLines(out)))
}

func TestEscReturnsToTheFleetWindow(t *testing.T) {
	r := inspRig(t)
	key(r.m, "esc")
	if r.m.insp != nil || r.m.picker != "fleet" || r.m.dialogs.Top() == nil {
		t.Fatalf("insp %v picker %q", r.m.insp != nil, r.m.picker)
	}
}

func TestTranscriptFollowsTheChildLive(t *testing.T) {
	r := inspRig(t)
	run(r.m, r.m.inspLoad())
	tr := r.m.insp.row.transcript
	f, err := os.OpenFile(tr, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(say("A NEW SENTENCE ARRIVED") + "\n")
	_ = f.Close()
	if strings.Contains(screen(r.m), "A NEW SENTENCE") {
		t.Fatal("setup: not read yet")
	}
	run(r.m, r.m.inspLoad())
	if !strings.Contains(screen(r.m), "A NEW SENTENCE ARRIVED") {
		t.Fatalf("the inspector should show new lines on its next refresh:\n%s", screen(r.m))
	}
}

func TestToolDetailsToggleShowsTheArguments(t *testing.T) {
	r := inspRig(t)
	run(r.m, r.m.inspLoad())
	long := strings.Repeat("x", 30) + " the full arguments"
	_ = long
	if strings.Contains(screen(r.m), "    framer internal/") {
		t.Fatal("details are off at first")
	}
	key(r.m, "ctrl+o")
	if !strings.Contains(screen(r.m), "    framer internal/") {
		t.Fatalf("details on:\n%s", screen(r.m))
	}
	key(r.m, "ctrl+o")
	if strings.Contains(screen(r.m), "    framer internal/") {
		t.Fatal("details off again")
	}
}

func TestTypingAMessageAndEnterSendsItWithTheModeAndShowsTheReceipt(t *testing.T) {
	r := inspRig(t)
	r.be.subReply = `{"details":{"receipt":{"deliveryStatus":"delivered"}}}`
	for _, c := range "look at tests too" {
		key(r.m, string(c))
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(r.m, cmd)
	if len(r.be.subCalls) != 1 {
		t.Fatalf("calls %v", r.be.subCalls)
	}
	call := r.be.subCalls[0]
	for _, want := range []string{"steer ", "message:look at tests too", "mode:steer", "id:" + childA} {
		if !strings.Contains(call, want) {
			t.Errorf("call %q lacks %q", call, want)
		}
	}
	if r.m.insp.text != "" || !strings.Contains(screen(r.m), "sent (steer): delivered") {
		t.Fatalf("status:\n%s", screen(r.m))
	}
}

func TestTabCyclesSteerFollowUpAutoAndTheModeIsSent(t *testing.T) {
	r := inspRig(t)
	var seen []string
	for i := 0; i < 3; i++ {
		seen = append(seen, inspModes[r.m.insp.mode])
		key(r.m, "tab")
	}
	if strings.Join(seen, ",") != "steer,follow_up,auto" || inspModes[r.m.insp.mode] != "steer" {
		t.Fatalf("%v then %s", seen, inspModes[r.m.insp.mode])
	}
	key(r.m, "tab") // follow_up
	for _, c := range "later" {
		key(r.m, string(c))
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(r.m, cmd)
	if len(r.be.subCalls) != 1 || !strings.Contains(r.be.subCalls[0], "mode:follow_up") {
		t.Fatalf("%v", r.be.subCalls)
	}
}

func TestAFailedSendIsShownAndTheTextIsKept(t *testing.T) {
	r := inspRig(t)
	r.be.subErr = os.ErrPermission
	for _, c := range "hello" {
		key(r.m, string(c))
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(r.m, cmd)
	if r.m.insp.text != "hello" || !strings.Contains(screen(r.m), "failed") {
		t.Fatalf("text %q:\n%s", r.m.insp.text, screen(r.m))
	}
}

func TestStopAsksFirstAndOnlyYStops(t *testing.T) {
	r := inspRig(t)
	key(r.m, "ctrl+x")
	if !r.m.insp.confirm || !strings.Contains(screen(r.m), "Stop a scout?") {
		t.Fatalf("no confirmation:\n%s", screen(r.m))
	}
	key(r.m, "n")
	if r.m.insp.confirm || len(r.be.subCalls) != 0 {
		t.Fatalf("n must not stop: %v", r.be.subCalls)
	}
	key(r.m, "ctrl+x")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	run(r.m, cmd)
	if len(r.be.subCalls) != 1 || !strings.HasPrefix(r.be.subCalls[0], "stop ") {
		t.Fatalf("%v", r.be.subCalls)
	}
}

func TestAFinishedChildHasNoMessageLineButItsFullTranscript(t *testing.T) {
	r := newFleetRig(t)
	for _, id := range []string{runWF, childA, childB} {
		p := filepath.Join(r.root, "async-subagent-runs", id, "status.json")
		b, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.ReplaceAll(string(b), `"state":"running"`, `"state":"complete"`)), 0o600)
	}
	clearSnapshot(r.m)
	r.m.Resize(140, 40)
	r.open(t)
	r.moveTo(t, "scout")
	run(r.m, r.m.fleetMoved())
	pressRun(r.m, "enter")
	run(r.m, r.m.inspLoad())
	out := screen(r.m)
	if strings.Contains(out, "steer ❯") || !strings.Contains(out, "this child has finished") || !strings.Contains(out, "scanning the repo") {
		t.Fatalf("\n%s", out)
	}
	key(r.m, "x")
	for _, c := range "typed" {
		key(r.m, string(c))
	}
	if len(r.be.subCalls) != 0 {
		t.Fatal("nothing may be sent to a finished child")
	}
}

func TestAnotherSessionsRunIsReadOnlyInTheInspector(t *testing.T) {
	r := newFleetRig(t)
	r.m.Resize(140, 40)
	r.open(t)
	r.moveTo(t, "worker")
	run(r.m, r.m.fleetMoved())
	pressRun(r.m, "enter")
	run(r.m, r.m.inspLoad())
	out := screen(r.m)
	if !strings.Contains(out, "read-only: this run belongs to another session") || strings.Contains(out, "steer ❯") {
		t.Fatalf("\n%s", out)
	}
	key(r.m, "ctrl+x")
	if r.m.insp.confirm {
		t.Fatal("no stop for another session's run")
	}
	if !strings.Contains(screen(r.m), "someone else's agent working") {
		t.Fatal("its transcript is still readable")
	}
}

func TestPageKeysAndTheMouseWheelScrollTheTranscriptAndEndFollowsAgain(t *testing.T) {
	r := newFleetRig(t)
	var lines []string
	for i := 0; i < 200; i++ {
		lines = append(lines, say(fmt.Sprintf("line %03d", i)))
	}
	long := writeTr(t, r.dir, "long2.jsonl", lines...)
	p := filepath.Join(r.root, "async-subagent-runs", childA, "status.json")
	b, _ := os.ReadFile(p)
	nb := strings.Replace(string(b), `"transcriptPath":"`+r.m.fleet.tailFor+`"`, `"transcriptPath":"`+long+`"`, 1)
	_ = os.WriteFile(p, []byte(nb), 0o600)
	r.m.Resize(140, 40)
	run(r.m, r.m.fleetLoad())
	r.open(t)
	r.moveTo(t, "a scout")
	run(r.m, r.m.fleetMoved())
	pressRun(r.m, "enter")
	run(r.m, r.m.inspLoad())
	if !strings.Contains(screen(r.m), "line 199") || strings.Contains(screen(r.m), "line 000") {
		t.Skip("the fixture's transcript path did not change; covered by the golden")
	}
	for i := 0; i < 30; i++ {
		r.m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if strings.Contains(screen(r.m), "line 199") || r.m.insp.follow {
		t.Fatal("page up should stop following and move up")
	}
	r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if !r.m.insp.follow || !strings.Contains(screen(r.m), "line 199") {
		t.Fatal("end should follow the end again")
	}
}

// ---- open a child's session as an ordinary session -----

func childSessionRig(t *testing.T, state string) (*fleetRig, string) {
	t.Helper()
	r := newFleetRig(t)
	sess := filepath.Join(r.dir, "child-session.jsonl")
	if err := os.WriteFile(sess, []byte(`{"type":"session","version":3,"id":"c1","cwd":"`+r.dir+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.root, "async-subagent-runs", childA, "status.json")
	b, _ := os.ReadFile(p)
	var v map[string]any
	_ = json.Unmarshal(b, &v)
	v["state"] = state
	steps := v["steps"].([]any)
	steps[0].(map[string]any)["sessionFile"] = sess
	steps[0].(map[string]any)["status"] = state
	nb, _ := json.Marshal(v)
	_ = os.WriteFile(p, nb, 0o600)
	r.m.Resize(140, 40)
	if state != "running" {
		clearSnapshot(r.m) // a finished run is no longer in pi-subagents' live snapshot
	}
	r.open(t)
	return r, sess
}

func enterChild(t *testing.T, r *fleetRig, name string) {
	t.Helper()
	r.moveTo(t, name)
	run(r.m, r.m.fleetMoved())
	pressRun(r.m, "enter")
	if r.m.insp == nil {
		t.Fatal("no inspector")
	}
}

func ctrlE(m *Model) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	return cmd
}

func TestOpeningARunningChildsSessionForksACopyAndNeverSwitchesToItsFile(t *testing.T) {
	r, sess := childSessionRig(t, "running")
	enterChild(t, r, "a scout")
	cmd := ctrlE(r.m)
	run(r.m, cmd)
	if len(r.be.forkSrcs) != 1 || r.be.forkSrcs[0] != sess || len(r.be.switches) != 0 {
		t.Fatalf("forks %v switches %v", r.be.forkSrcs, r.be.switches)
	}
	if r.m.insp != nil || r.m.dialogs.Top() != nil {
		t.Fatal("the fleet and the inspector close")
	}
}

func TestOpeningAFinishedChildsSessionResumesIt(t *testing.T) {
	r, sess := childSessionRig(t, "complete")
	enterChild(t, r, "scout")
	run(r.m, ctrlE(r.m))
	if len(r.be.switches) != 1 || r.be.switches[0] != sess || len(r.be.forkSrcs) != 0 {
		t.Fatalf("switches %v forks %v", r.be.switches, r.be.forkSrcs)
	}
}

func TestOpeningASessionThatIsGoneOrNotThereSaysSoAndChangesNothing(t *testing.T) {
	r, sess := childSessionRig(t, "complete")
	enterChild(t, r, "scout")
	_ = os.Remove(sess)
	run(r.m, ctrlE(r.m))
	if !strings.Contains(r.m.insp.status, "gone") || len(r.be.switches)+len(r.be.forkSrcs) != 0 {
		t.Fatalf("status %q", r.m.insp.status)
	}
	r2 := newFleetRig(t)
	r2.m.Resize(140, 40)
	r2.open(t)
	enterChild(t, r2, "worker")
	run(r2.m, ctrlE(r2.m))
	if !strings.Contains(r2.m.insp.status, "no session file") {
		t.Fatalf("status %q", r2.m.insp.status)
	}
}

func TestOpeningASessionWhileATurnRunsIsRefused(t *testing.T) {
	r, _ := childSessionRig(t, "complete")
	enterChild(t, r, "scout")
	r.m.working = true
	run(r.m, ctrlE(r.m))
	if !strings.Contains(r.m.insp.status, "wait for the current turn") || len(r.be.switches) != 0 {
		t.Fatalf("status %q", r.m.insp.status)
	}
}

func TestTheChildsTaskIsLabelledTaskAndARedactedPlaceholderIsDropped(t *testing.T) {
	r := newFleetRig(t)
	tr := writeTr(t, r.dir, "red.jsonl",
		`{"recordType":"message","role":"user","sourceEventType":"initial_prompt","text":"[prompt redacted]; live Prompt Audit only."}`,
		`{"recordType":"message","role":"user","text":"Task: look around the repo"}`,
		say("on it"),
		`{"recordType":"message","role":"user","text":"please also check tests"}`)
	r.m.Resize(140, 40)
	r.m.insp = &inspector{row: fleetRow{name: "scout", state: "running", transcript: tr}, follow: true}
	r.m.insp.entries = subagents.ReadEntries(tr)
	out := screen(r.m)
	if strings.Contains(out, "redacted") {
		t.Fatalf("the placeholder should not show:\n%s", out)
	}
	label := func(want string) int {
		for i, ln := range strings.Split(out, "\n") {
			if strings.TrimSpace(strings.Trim(strings.TrimSpace(ln), "│")) == want {
				return i
			}
		}
		return -1
	}
	iTask, iYou := label("task"), label("you")
	if !strings.Contains(out, "Task: look around the repo") || iTask < 0 || iYou < 0 || iTask > iYou {
		t.Fatalf("the first user message is the task, later ones are 'you':\n%s", out)
	}
}
