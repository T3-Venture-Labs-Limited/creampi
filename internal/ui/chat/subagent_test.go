package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
)

// recorded reads a fixture of real pi-subagents events (testdata/subagents).
func recorded(t *testing.T, name string) []map[string]any {
	t.Helper()
	f, err := os.Open(filepath.Join("../../../testdata/subagents", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func resultText(r map[string]any) string {
	var sb strings.Builder
	if cs, ok := r["content"].([]any); ok {
		for _, c := range cs {
			if cm, ok := c.(map[string]any); ok {
				if s, ok := cm["text"].(string); ok {
					sb.WriteString(s)
				}
			}
		}
	}
	return sb.String()
}

// replay feeds the recorded events to a row, returning it after `upTo` updates
// (all of them when upTo < 0) and, if end is true, the end event too.
func replay(t *testing.T, e *env, name string, upTo int, end bool) *ToolRow {
	t.Helper()
	evs := recorded(t, name)
	var row *ToolRow
	n := 0
	for _, ev := range evs {
		switch ev["type"] {
		case "tool_execution_start":
			row = NewToolRow(ev["toolCallId"].(string), "subagent", e.clock, e.hl)
			row.SetArgs(raw(ev["args"]))
			row.Start()
		case "tool_execution_update":
			if upTo >= 0 && n >= upTo {
				continue
			}
			n++
			pr := ev["partialResult"].(map[string]any)
			row.Partial(resultText(pr))
			row.PartialDetails(raw(pr["details"]))
		case "tool_execution_end":
			if end {
				res := ev["result"].(map[string]any)
				row.End(resultText(res), false, 250, raw(res["details"]))
			}
		}
	}
	return row
}

func renderRow(e *env, r *ToolRow, expanded bool) string {
	return string(plain(r.Render(100, &e.st, expanded)))
}

func TestSingleSubagentRunningThenDone(t *testing.T) {
	e := newEnv()
	running := renderRow(e, replay(t, e, "single.jsonl", 2, false), false)
	if !strings.Contains(running, "subagent scout: say hi") || !strings.Contains(running, "scout") || strings.Contains(running, "✓ subagent") {
		t.Fatalf("running:\n%s", running)
	}
	done := replay(t, e, "single.jsonl", -1, true)
	collapsed := renderRow(e, done, false)
	if !strings.Contains(collapsed, "✓ subagent scout: say hi") || !strings.Contains(collapsed, "✓ scout · fake/fake-1") {
		t.Fatalf("collapsed:\n%s", collapsed)
	}
	expanded := renderRow(e, done, true)
	if !strings.Contains(expanded, "ok") {
		t.Fatalf("expanded has no result:\n%s", expanded)
	}
	golden.RequireEqual(t, []byte(running+"\n"+collapsed+"\n"+expanded))
}

func TestForegroundWorkflowShowsThreeChildrenWhoseStatesUpdate(t *testing.T) {
	e := newEnv()
	first := renderRow(e, replay(t, e, "workflow-foreground.jsonl", 1, false), false)
	if !strings.Contains(first, "workflow · 1 child") && !strings.Contains(first, "workflow") {
		t.Fatalf("first partial:\n%s", first)
	}
	mid := replay(t, e, "workflow-foreground.jsonl", 3, false)
	last := replay(t, e, "workflow-foreground.jsonl", -1, false)
	final := replay(t, e, "workflow-foreground.jsonl", -1, true)
	midOut, lastOut, finalOut := renderRow(e, mid, false), renderRow(e, last, false), renderRow(e, final, false)
	for _, want := range []string{"a scout", "b reviewer", "c worker"} {
		if !strings.Contains(lastOut, want) {
			t.Fatalf("missing child %q:\n%s", want, lastOut)
		}
	}
	if strings.Count(lastOut, "✓ ") < 3 {
		t.Fatalf("the three children should show done in the last partial:\n%s", lastOut)
	}
	if midOut == lastOut {
		t.Fatal("the row did not change between partials")
	}
	if !strings.Contains(finalOut, "3 children · 3 done") {
		t.Fatalf("no summary when finished:\n%s", finalOut)
	}
	golden.RequireEqual(t, []byte(strings.Join([]string{first, midOut, lastOut, finalOut}, "\n")))
}

func TestBackgroundLaunchShowsTheRunId(t *testing.T) {
	e := newEnv()
	r := replay(t, e, "workflow-background-launch.jsonl", -1, true)
	out := renderRow(e, r, false)
	if !strings.Contains(out, "background 82160fe3") || !strings.Contains(out, "running in the background · 82160fe3") {
		t.Fatalf("\n%s", out)
	}
	golden.RequireEqual(t, []byte(out))
}

func TestParseSubCoversStatesToolsAndTokens(t *testing.T) {
	details := map[string]any{"mode": "workflow", "workflowChildren": map[string]any{"children": []any{
		map[string]any{"childId": "a", "state": "running", "agent": "scout", "model": "claude-x",
			"progress": map[string]any{"status": "running", "turnCount": 3.0, "tokens": 12400.0, "recentTools": []any{"read", map[string]any{"tool": "grep"}}}},
		map[string]any{"childId": "b", "state": "needs_attention", "agent": "reviewer"},
		map[string]any{"childId": "c", "state": "queued"},
		map[string]any{"childId": "d", "state": "failed", "agent": "worker"},
		map[string]any{"childId": "e", "state": "stopped", "agent": "worker"},
	}}}
	v := ParseSub(details, nil, "")
	var lines []string
	for _, c := range v.Children {
		lines = append(lines, childLine(c))
	}
	want := []string{
		"◐ a scout · claude-x · grep · 3 turns · 12.4k tok",
		"! b reviewer · needs attention",
		"· c · queued",
		"× d worker · failed",
		"■ e worker · stopped",
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line %d:\n got %q\nwant %q", i, lines[i], want[i])
		}
	}
}

func TestParseSubSurvivesJunk(t *testing.T) {
	for _, d := range []map[string]any{nil, {}, {"results": "nope"}, {"workflowChildren": 5.0}, {"results": []any{1.0, "x", nil}}} {
		_ = ParseSub(d, map[string]any{"agent": "scout"}, "garbage")
	}
	v := ParseSub(nil, map[string]any{"agent": "scout"}, "")
	if len(v.Children) != 1 || v.Children[0].Agent != "scout" || v.Children[0].State != "running" {
		t.Fatalf("%+v", v)
	}
}

func TestCollapsedRowIsShortAndRunningRowsListEveryChild(t *testing.T) {
	e := newEnv()
	final := replay(t, e, "workflow-foreground.jsonl", -1, true)
	lines := strings.Split(strings.TrimRight(renderRow(e, final, false), "\n"), "\n")
	if len(lines) > 7 {
		t.Fatalf("collapsed row is %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

func TestParseSubReadsTheProgressFields(t *testing.T) {
	details := map[string]any{"results": []any{map[string]any{
		"agent": "reviewer", "model": "fake-1", "cost": 0.45,
		"progress": map[string]any{
			"status": "running", "task": "review the\nmodule",
			"recentTools":  []any{map[string]any{"tool": "read", "args": "module.go"}},
			"recentOutput": []any{"", map[string]any{"text": "here's my export list"}},
			"currentTool":  "read", "currentToolArgs": "module.go",
			"currentToolStartedAt": 1700000000000.0, "startedAt": 1699999000000.0,
			"toolCount": 6.0, "turnCount": 2.0, "tokens": 34000.0,
			"activityState": "working",
		},
	}}}
	c := ParseSub(details, nil, "").Children[0]
	if c.Task != "review the module" || c.Output != "here's my export list" || c.Tool != "read" || c.ToolArgs != "module.go" {
		t.Fatalf("text fields: %+v", c)
	}
	if c.ToolSince != 1700000000000 || c.Started != 1699999000000 || c.Tools != 6 || c.Turns != 2 || c.Tokens != 34000 || c.Cost != 0.45 || c.Activity != "working" {
		t.Fatalf("numbers: %+v", c)
	}
}

func TestParseSubKeepsWorkingWhenFieldsAreMissingOrWrong(t *testing.T) {
	missing := ParseSub(map[string]any{"results": []any{map[string]any{"agent": "reviewer", "progress": map[string]any{"status": "running"}}}}, nil, "")
	c := missing.Children[0]
	if c.Task != "" || c.Output != "" || c.Tool != "" || c.ToolArgs != "" || c.Started != 0 || c.Tools != 0 || c.Cost != 0 {
		t.Fatalf("missing fields invented values: %+v", c)
	}
	wrong := ParseSub(map[string]any{"results": []any{map[string]any{"progress": map[string]any{
		"status": "running", "task": 5.0, "recentOutput": "nope", "toolCount": "six",
		"currentToolStartedAt": "soon", "startedAt": -3.0, "cost": "free",
	}}}}, nil, "")
	w := wrong.Children[0]
	if w.Task != "" || w.Output != "" || w.Tools != 0 || w.ToolSince != 0 || w.Started != 0 || w.Cost != 0 || w.State != "running" {
		t.Fatalf("wrong types leaked through: %+v", w)
	}
}

func TestChildStartFallsBackToFirstSight(t *testing.T) {
	e := newEnv()
	row := NewToolRow("c", "subagent", e.clock, e.hl)
	row.Start()
	row.PartialDetails(raw(map[string]any{"results": []any{map[string]any{"agent": "reviewer", "progress": map[string]any{"status": "running"}}}}))
	first := row.subView().Children[0].Started
	if first <= 0 {
		t.Fatal("no start time")
	}
	e.now = e.now.Add(5 * time.Second)
	row.PartialDetails(raw(map[string]any{"results": []any{map[string]any{"agent": "reviewer", "progress": map[string]any{"status": "running"}}}}))
	if got := row.subView().Children[0].Started; got != first {
		t.Fatalf("start moved from %d to %d", first, got)
	}
	if d := e.clock.Now().UnixMilli() - first; d < 4000 || d > 6000 {
		t.Fatalf("elapsed %dms, want about 5000", d)
	}
}

func cardFixture(state string) SubChild {
	return SubChild{Key: "a", Agent: "reviewer", Model: "fake-1", State: state, Task: "review the module",
		Tool: "read", ToolArgs: "module.go", ToolSince: 1000, Output: "here's my export list",
		Tokens: 34000, Tools: 6, Turns: 2, Started: 1000, Cost: 0.45, DurationMs: 84000}
}

func TestChildCardLayouts(t *testing.T) {
	now := time.UnixMilli(85000)
	var b strings.Builder
	for _, width := range []int{96, 56} {
		fmt.Fprintf(&b, "-- %d --\n", width)
		for _, c := range []SubChild{
			cardFixture("running"),
			cardFixture("done"),
			{Agent: "reviewer", State: "running"},
			cardFixture("failed"),
		} {
			for _, ln := range ChildCard(c, width, now, false) {
				b.WriteString(ln + "\n")
			}
			b.WriteString("\n")
		}
		b.WriteString("-- compact --\n")
		for i := 0; i < 5; i++ {
			c := cardFixture("running")
			c.Key = fmt.Sprint(i + 1)
			for _, ln := range ChildCard(c, width, now, true) {
				b.WriteString(ln + "\n")
			}
		}
	}
	golden.RequireEqual(t, []byte(b.String()))
}

func TestFinishedRowShowsTheTotalAndTheFullResult(t *testing.T) {
	e := newEnv()
	row := NewToolRow("c", "subagent", e.clock, e.hl)
	row.SetArgs(raw(map[string]any{"agent": "reviewer", "task": "review the module"}))
	row.Start()
	row.End("both children finished\nall checks passed", false, 84000, raw(map[string]any{
		"mode": "parallel", "totalCost": 0.72,
		"results": []any{
			map[string]any{"agent": "reviewer", "model": "fake-1", "cost": 0.27, "durationMs": 84000.0,
				"progress": map[string]any{"status": "completed", "tokens": 34000.0, "recentOutput": []any{"here's my export list"}}},
			map[string]any{"agent": "tester", "model": "fake-1", "cost": 0.45, "durationMs": 84000.0,
				"progress": map[string]any{"status": "completed", "tokens": 40000.0, "recentOutput": []any{"tests passed"}}},
		},
	}))
	collapsed := renderRow(e, row, false)
	if !strings.Contains(collapsed, "2 children · 2 done") || !strings.Contains(collapsed, "$0.72") {
		t.Fatalf("total line missing:\n%s", collapsed)
	}
	if strings.Contains(collapsed, "waiting for") {
		t.Fatal("a finished row still says it is waiting")
	}
	expanded := renderRow(e, row, true)
	if !strings.Contains(expanded, "all checks passed") {
		t.Fatalf("expanded result missing:\n%s", expanded)
	}
	golden.RequireEqual(t, []byte(collapsed+"\n"+expanded))
}

func TestElapsedTimeTicksWithoutANewEvent(t *testing.T) {
	e := newEnv()
	row := NewToolRow("c", "subagent", e.clock, e.hl)
	row.Start()
	row.PartialDetails(raw(map[string]any{"results": []any{map[string]any{"agent": "reviewer",
		"progress": map[string]any{"status": "running", "startedAt": float64(e.now.Add(-2 * time.Second).UnixMilli())}}}}))
	first := renderRow(e, row, false)
	e.now = e.now.Add(5 * time.Second)
	second := renderRow(e, row, false)
	if first == second {
		t.Fatalf("elapsed time did not advance:\n%s", first)
	}
	if !strings.Contains(second, "7s") {
		t.Fatalf("want 7s:\n%s", second)
	}
	row.End("done", false, 7000, raw(map[string]any{"results": []any{map[string]any{"agent": "reviewer",
		"progress": map[string]any{"status": "completed"}}}}))
	done := renderRow(e, row, false)
	e.now = e.now.Add(time.Minute)
	if again := renderRow(e, row, false); again != done {
		t.Fatal("a finished row redrew after the clock moved")
	}
}

func TestIdenticalPartialsDoNotRedraw(t *testing.T) {
	cardCache = map[cardKey][]string{}
	cardHits = 0
	c := cardFixture("running")
	now := time.UnixMilli(85000)
	ChildCard(c, 96, now, false)
	for i := 0; i < 100; i++ {
		ChildCard(c, 96, now, false)
	}
	if cardHits != 100 {
		t.Fatalf("100 identical partials redrew %d times", 100-cardHits)
	}
	c.Output = "something new"
	ChildCard(c, 96, now, false)
	if cardHits != 100 {
		t.Fatal("a changed child was served from the cache")
	}
	later := now.Add(time.Second)
	ChildCard(c, 96, later, false)
	if cardHits != 100 {
		t.Fatal("a new displayed second was served from the cache")
	}
}
