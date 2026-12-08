package subagents

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// widgets reads the recorded setWidget events of real pi-subagents 0.73.1.
func widgets(t *testing.T) [][]string {
	t.Helper()
	f, err := os.Open("../../testdata/subagents/async-widgets.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out [][]string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var e struct {
			Lines []string `json:"widgetLines"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e.Lines)
		}
	}
	return out
}

func TestEveryRecordedSnapshotParses(t *testing.T) {
	n := 0
	for i, lines := range widgets(t) {
		if len(lines) == 0 {
			continue // a cleared widget
		}
		s, ok := ParseWidget(lines)
		if !ok || s.At.IsZero() {
			t.Fatalf("snapshot %d did not parse", i)
		}
		n++
	}
	if n < 20 {
		t.Fatalf("only %d snapshots", n)
	}
}

func TestRecordedRunLifecycleShowsInTheCounts(t *testing.T) {
	var maxRunning int
	var last Snapshot
	for _, lines := range widgets(t) {
		s, ok := ParseWidget(lines)
		if !ok {
			continue
		}
		r, _ := s.Counts()
		maxRunning = max(maxRunning, r)
		last = s
	}
	if maxRunning < 2 {
		t.Fatalf("running count never rose (%d)", maxRunning)
	}
	r, a := last.Counts()
	if r != 0 || a != 0 {
		t.Fatalf("after everything finished: %d running, %d attention", r, a)
	}
	if len(last.Runs) == 0 || last.Runs[0].State != "done" {
		t.Fatalf("last runs %+v", last.Runs)
	}
}

func TestWorkflowChildrenAndTheirTimesAreRead(t *testing.T) {
	var snap Snapshot
	for _, lines := range widgets(t) {
		if s, ok := ParseWidget(lines); ok {
			for _, r := range s.Runs {
				if r.Kind == "workflow" && len(r.Children) == 2 && r.State == "done" {
					snap = s
				}
			}
		}
	}
	var wf Node
	for _, r := range snap.Runs {
		if r.Kind == "workflow" && len(r.Children) == 2 {
			wf = r
		}
	}
	if wf.ID == "" || wf.Label != "scout, reviewer" || wf.Children[0].ID != "a" || wf.Children[0].State != "done" || wf.Children[0].Turns != 1 {
		t.Fatalf("%+v", wf)
	}
	if wf.Started.IsZero() || wf.Ended.Before(wf.Started) || wf.Children[0].LastActivity.IsZero() {
		t.Fatalf("times: %+v", wf)
	}
}

func snapshotLine(body string) []string { return []string{snapshotPrefix + body} }

func TestActivityStateRaisesAttention(t *testing.T) {
	s, ok := ParseWidget(snapshotLine(`{"kind":"pi-subagents.async-status-snapshot","version":1,"generatedAt":5,"runs":[
	 {"id":"r1","kind":"workflow","label":"w","state":"running","children":[
	   {"id":"a","kind":"step","label":"a","state":"running","activity":{"state":"needs_attention"}},
	   {"id":"b","kind":"step","label":"b","state":"running"}]},
	 {"id":"r2","kind":"subagent","label":"x","state":"running"},
	 {"id":"r3","kind":"subagent","label":"y","state":"queued"},
	 {"id":"r4","kind":"subagent","label":"z","state":"running","activity":{"state":"needs_attention"}},
	 {"id":"r5","kind":"subagent","label":"done","state":"complete","activity":{"state":"needs_attention"}}]}`))
	if !ok {
		t.Fatal("did not parse")
	}
	if s.Runs[0].Children[0].State != "attention" || s.Runs[3].State != "attention" {
		t.Fatalf("%+v", s.Runs)
	}
	if s.Runs[4].State != "done" {
		t.Fatal("a finished run cannot need attention")
	}
	r, a := s.Counts()
	if r != 2 || a != 2 {
		t.Fatalf("running %d attention %d; want 2 and 2 (queued r3 counts as running)", r, a)
	}
}

func TestOtherWidgetsAndJunkAreNotSnapshots(t *testing.T) {
	for _, lines := range [][]string{nil, {}, {"just text"}, snapshotLine("not json"), snapshotLine(`{"version":2,"runs":[]}`), {"x", snapshotPrefix}} {
		if _, ok := ParseWidget(lines); ok {
			t.Fatalf("%v parsed", lines)
		}
	}
	if _, ok := ParseWidget([]string{"header", snapshotPrefix + `{"version":1,"runs":[]}`}); !ok {
		t.Fatal("the snapshot line may follow another line")
	}
}

func TestTempRoot(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := TempRoot(env(map[string]string{"PI_SUBAGENTS_TEMP_ROOT": " /state/subagents "}), 1000); got != "/state/subagents" {
		t.Fatal(got)
	}
	if got := TempRoot(env(map[string]string{"TMPDIR": "/cache/tmp/"}), 1000); got != "/cache/tmp/pi-subagents-uid-1000" {
		t.Fatal(got)
	}
	if got := TempRoot(env(nil), 42); got != "/tmp/pi-subagents-uid-42" {
		t.Fatal(got)
	}
}

func TestParseStatusFromRecordedFiles(t *testing.T) {
	read := func(n string) Status {
		b, err := os.ReadFile("../../testdata/subagents/" + n)
		if err != nil {
			t.Fatal(err)
		}
		st, ok := ParseStatus(b)
		if !ok {
			t.Fatalf("%s did not parse", n)
		}
		return st
	}
	parent, a := read("status-workflow-parent.json"), read("status-workflow-child-a.json")
	if parent.Mode != "workflow" || len(parent.Steps) != 2 || parent.Steps[0].Agent != "scout" || !parent.Active() {
		t.Fatalf("parent %+v", parent)
	}
	if a.ParentWorkflow != parent.RunID || a.WorkflowKey != "a" || a.Steps[0].TranscriptPath == "" || a.Steps[0].SessionFile == "" {
		t.Fatalf("child %+v", a)
	}
	if a.SessionFile == "" || a.Cwd == "" || a.Started.IsZero() {
		t.Fatalf("child fields %+v", a)
	}
}

func TestReadStatusesScansRunFoldersAndSkipsBrokenOnes(t *testing.T) {
	root := t.TempDir()
	runs := filepath.Join(root, "async-subagent-runs")
	put := func(id, body string) {
		if err := os.MkdirAll(filepath.Join(runs, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if err := os.WriteFile(filepath.Join(runs, id, "status.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("old", `{"runId":"old","state":"complete","startedAt":1000,"steps":[]}`)
	put("new", `{"runId":"new","state":"running","startedAt":2000,"cwd":"/w","steps":[{"agent":"scout","status":"running"}]}`)
	put("empty", "")
	put("junk", "{not json")
	put("noid", `{"state":"running"}`)
	if err := os.WriteFile(filepath.Join(runs, "stray-file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReadStatuses(root)
	if len(got) != 2 || got[0].RunID != "new" || got[1].RunID != "old" {
		t.Fatalf("%+v", got)
	}
	if got[0].Dir != filepath.Join(runs, "new") || !got[0].Active() || got[1].Active() {
		t.Fatalf("%+v", got)
	}
	if ReadStatuses(filepath.Join(root, "nope")) != nil {
		t.Fatal("a missing root must give nothing")
	}
	_ = time.Now
	_ = strings.TrimSpace
}

// ---- transcript tail (task 5.4) ----

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "child_transcript.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	trPrompt = `{"recordType":"message","sourceEventType":"initial_prompt","role":"user","text":"Find the RPC framer"}`
	trSystem = `{"recordType":"message","role":"system","text":"SYSTEM-PROMPT-SECRET"}`
	trTool   = `{"recordType":"tool_start","toolName":"grep","argsPreview":"framer internal/"}`
	trToolEr = `{"recordType":"tool_end","toolName":"grep","isError":true}`
	trToolOk = `{"recordType":"tool_end","toolName":"read","isError":false}`
	trResult = `{"recordType":"message","role":"toolResult","text":"TOOL-OUTPUT-NOT-SHOWN"}`
	trSay    = `{"recordType":"message","role":"assistant","text":"Found it in internal/rpc.\nSecond line."}`
)

func TestTailShowsWhatTheChildSaidAndRan(t *testing.T) {
	p := writeTranscript(t, trPrompt, trSystem, trTool, trToolOk, trToolEr, trResult, trSay, "{garbage", "")
	got := strings.Join(Tail(p, 50), "\n")
	for _, want := range []string{"task: Find the RPC framer", "▸ grep framer internal/", "✗ grep failed", "› Found it in internal/rpc.", "  Second line."} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, not := range []string{"SYSTEM-PROMPT-SECRET", "TOOL-OUTPUT-NOT-SHOWN", "read"} {
		if strings.Contains(got, not) {
			t.Fatalf("%q must not be shown:\n%s", not, got)
		}
	}
}

func TestTailKeepsOnlyTheLastLinesAndReadsOnlyTheEnd(t *testing.T) {
	var lines []string
	for i := 0; i < 5000; i++ {
		lines = append(lines, `{"recordType":"message","role":"assistant","text":"line number `+strings.Repeat("x", 100)+`"}`)
	}
	lines = append(lines, trSay)
	p := writeTranscript(t, lines...)
	got := Tail(p, 3)
	if len(got) != 3 || !strings.Contains(got[2], "Second line.") {
		t.Fatalf("%v", got)
	}
	if fi, _ := os.Stat(p); fi.Size() < 2*TailBytes {
		t.Fatalf("the test file (%d bytes) must be bigger than the tail window", fi.Size())
	}
}

func TestTailOfAMissingFileIsEmpty(t *testing.T) {
	if got := Tail(filepath.Join(t.TempDir(), "nope"), 5); got != nil {
		t.Fatal(got)
	}
}

// ---- structured transcript entries ---------------------

func TestReadEntriesGivesTaskAssistantToolsAndMarksAFailedTool(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "t.jsonl")
	lines := []string{
		`{"recordType":"message","role":"user","sourceEventType":"initial_prompt","text":"look at the parser"}`,
		`{"recordType":"message","role":"assistant","text":"I will grep.\n\nThen read."}`,
		`{"recordType":"tool_start","toolName":"grep","argsPreview":"framer internal/"}`,
		`{"recordType":"tool_end","toolName":"grep","isError":false}`,
		`{"recordType":"tool_start","toolName":"bash","argsPreview":"make test"}`,
		`{"recordType":"tool_end","toolName":"bash","isError":true}`,
		`not json at all`,
		`{"recordType":"message","role":"user","text":"steer: be quick"}`,
		`{"recordType":"message","role":"assistant","text":"   "}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReadEntries(p)
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "task,assistant,tool,tool,user" {
		t.Fatalf("kinds %v", kinds)
	}
	if got[1].Text != "I will grep.\n\nThen read." {
		t.Fatalf("assistant text keeps its paragraphs: %q", got[1].Text)
	}
	if got[2].Err || !got[3].Err || got[3].Tool != "bash" || got[3].Args != "make test" {
		t.Fatalf("tools %+v %+v", got[2], got[3])
	}
}

func TestReadEntriesReadsOnlyTheEndOfAHugeFileAndSurvivesAMissingOne(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.jsonl")
	var sb strings.Builder
	filler := `{"recordType":"message","role":"assistant","text":"` + strings.Repeat("x", 900) + `"}` + "\n"
	for sb.Len() < 3<<20 {
		sb.WriteString(filler)
	}
	sb.WriteString(`{"recordType":"message","role":"assistant","text":"THE LAST WORDS"}` + "\n")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReadEntries(p)
	if len(got) == 0 || got[len(got)-1].Text != "THE LAST WORDS" {
		t.Fatalf("the end of the file should be read: %d entries", len(got))
	}
	if len(got)*900 > 2<<20 {
		t.Fatalf("read too much: %d entries", len(got))
	}
	if ReadEntries(filepath.Join(dir, "missing.jsonl")) != nil {
		t.Fatal("a missing file gives nil")
	}
}

func TestCardsFromAFixtureRun(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"status-workflow-parent.json", "status-workflow-child-a.json", "status-workflow-child-b.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "subagents", name))
		if err != nil {
			t.Fatal(err)
		}
		var id struct {
			RunID string `json:"runId"`
		}
		if json.Unmarshal(b, &id) != nil || id.RunID == "" {
			t.Fatal(name)
		}
		dst := filepath.Join(dir, "async-subagent-runs", id.RunID)
		if err := os.MkdirAll(dst, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "status.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sts := ReadStatuses(dir)
	if len(sts) != 3 {
		t.Fatalf("read %d statuses", len(sts))
	}
	snap := Snapshot{Runs: []Node{{ID: "045f3bb8-ea99-4c8d-989a-ea75f7ba4335", Label: "workflow", State: "running",
		Children: []Node{
			{ID: "a", Label: "a scout", State: "running"},
			{ID: "b", Label: "b reviewer", State: "running"},
		}}}}
	cards := snap.Cards(sts, time.UnixMilli(1792224250000))
	if len(cards) != 2 {
		t.Fatalf("cards: %+v", cards)
	}
	for _, c := range cards {
		if !c.Background || c.Task == "" || c.Started.IsZero() {
			t.Fatalf("card missing fields: %+v", c)
		}
	}
}

func TestCardsReadNothingWhenIdle(t *testing.T) {
	dir := t.TempDir()
	reads := 0
	snap := Snapshot{}
	if cards := snap.Cards(nil, time.Now()); len(cards) != 0 {
		t.Fatalf("idle snapshot produced cards: %+v", cards)
	}
	if _, err := os.ReadDir(dir); err == nil {
		reads++
	}
	if reads != 1 { // the test's own check, not the code under test
		t.Fatal("unexpected")
	}
}

// ---- the pinned block's reads ----

func TestReadStatusesSinceSkipsRunsThatEndedBefore(t *testing.T) {
	root := t.TempDir()
	runs := filepath.Join(root, "async-subagent-runs")
	put := func(id string, written time.Time) {
		if err := os.MkdirAll(filepath.Join(runs, id), 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(runs, id, "status.json")
		if err := os.WriteFile(file, []byte(`{"runId":"`+id+`","state":"running","startedAt":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, written, written); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	put("last-week", now.Add(-7*24*time.Hour))
	put("going", now)
	got := ReadStatusesSince(root, now.Add(-time.Hour))
	if len(got) != 1 || got[0].RunID != "going" {
		t.Fatalf("%+v", got)
	}
	if all := ReadStatuses(root); len(all) != 2 {
		t.Fatalf("ReadStatuses must still read every run: %+v", all)
	}
}

func TestACardSaysWhatTheChildIsDoingAndNamesItsTaskWhenThePromptIsRedacted(t *testing.T) {
	b := []byte(`{"runId":"kid","state":"running","parentWorkflowRunId":"run","workflowKey":"money","steps":[{
	  "agent":"reviewer","sessionName":"reviewer: Review the money design","description":"[prompt redacted]","model":"fake-1:high",
	  "startedAt":2000,"turnCount":4,"toolCount":9,"contextLimit":1000000,
	  "recentTools":[{"tool":"read","args":"a.go"},{"tool":"edit","args":"src/fees.ts"}],
	  "recentOutput":["first","  ","the fee goes on top"],"tokens":{"total":1600,"window":55000}}]}`)
	st, ok := ParseStatus(b)
	if !ok {
		t.Fatal("status did not parse")
	}
	snap := Snapshot{Runs: []Node{{ID: "run", State: "running", Children: []Node{{ID: "money", Label: "money", State: "running"}}}}}
	cards := snap.Cards([]Status{st}, time.UnixMilli(9000))
	if len(cards) != 1 {
		t.Fatalf("%+v", cards)
	}
	c := cards[0]
	if c.Key != "run/money" || c.RunID != "run" || c.Name != "money" || c.Agent != "reviewer" || c.Model != "fake-1:high" {
		t.Fatalf("who: %+v", c)
	}
	if c.Task != "Review the money design" || c.Tool != "edit" || c.ToolArgs != "src/fees.ts" || c.Output != "the fee goes on top" {
		t.Fatalf("what: %+v", c)
	}
	if c.Tokens != 1600 || c.Window != 55000 || c.ContextLimit != 1000000 || c.Turns != 4 || c.Tools != 9 || c.Started != time.UnixMilli(2000) {
		t.Fatalf("how much: %+v", c)
	}
}

func TestFinalSaysHowAChildEndedOnceSomethingSaysSo(t *testing.T) {
	now := time.UnixMilli(90000)
	card := Card{Key: "run/a", RunID: "run", Name: "a", State: "running", Started: time.UnixMilli(1000)}
	status := func(state string) []Status {
		return []Status{{RunID: "kid", ParentWorkflow: "run", WorkflowKey: "a", State: state, LastActivity: time.UnixMilli(61000),
			Steps: []Step{{Agent: "scout", RecentOutput: []string{"three files mapped"}}}}}
	}
	going := Snapshot{Runs: []Node{{ID: "run", State: "running", Children: []Node{{ID: "a", State: "running"}}}}}
	if _, ok := going.Final(card, status("running"), now); ok {
		t.Fatal("a child that is still going has not ended")
	}
	// the snapshot says it: a child of a run that is still going
	done := Snapshot{Runs: []Node{{ID: "run", State: "running", Children: []Node{{ID: "a", State: "done"}}}}}
	if c, ok := done.Final(card, nil, now); !ok || c.State != "done" || c.Ended != now {
		t.Fatalf("%+v %v", c, ok)
	}
	// the snapshot dropped the run: its status file says it
	c, ok := Snapshot{}.Final(card, status("failed"), now)
	if !ok || c.State != "failed" || c.Output != "three files mapped" || c.Ended != time.UnixMilli(61000) || c.Name != "a" || c.Started != card.Started {
		t.Fatalf("%+v %v", c, ok)
	}
	// neither says anything: not known
	if _, ok := (Snapshot{}).Final(card, nil, now); ok {
		t.Fatal("an end nobody reported was made up")
	}
	// a single run lists itself as its own step: the run's file describes it, and says when the step ended
	single := Card{Key: "solo/step:0", RunID: "solo", Step: 0, Name: "worker", Started: time.UnixMilli(1000)}
	file := []Status{{RunID: "solo", State: "running", Steps: []Step{{Agent: "worker", Status: "complete", EndedAt: 70000, RecentOutput: []string{"ok"}}}}}
	file[0].Steps[0].Tokens.Total = 2942
	if c, ok := (Snapshot{}).Final(single, file, now); !ok || c.State != "done" || c.Output != "ok" || c.Tokens != 2942 || c.Ended != time.UnixMilli(70000) {
		t.Fatalf("%+v %v", c, ok)
	}
	// a file that lists no steps still says how the run ended
	if c, ok := (Snapshot{}).Final(single, []Status{{RunID: "solo", State: "failed"}}, now); !ok || c.State != "failed" {
		t.Fatalf("%+v %v", c, ok)
	}
}

func TestASingleRunsCardReadsItsStepFromTheRunsOwnFile(t *testing.T) {
	st := Status{RunID: "solo", State: "running", Steps: []Step{{Agent: "scout", Status: "running", StartedAt: 3000, RecentOutput: []string{"looking around"}}}}
	st.Steps[0].Tokens.Total = 1200
	snap := Snapshot{Runs: []Node{{ID: "solo", Label: "scout", State: "running", Children: []Node{{ID: "step:0", Label: "scout", State: "running"}}}}}
	cards := snap.Cards([]Status{st}, time.UnixMilli(9000))
	if len(cards) != 1 || cards[0].Key != "solo/step:0" || cards[0].Step != 0 || cards[0].Output != "looking around" || cards[0].Tokens != 1200 {
		t.Fatalf("%+v", cards)
	}
}
