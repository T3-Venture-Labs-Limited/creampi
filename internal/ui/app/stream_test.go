package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func upd(typ, inner string) PiEvent {
	return ev("message_update", `{"assistantMessageEvent":{"type":"`+typ+`"`+inner+`}}`)
}

// A whole tool turn as Pi sends it: call streamed, executed, result, then text.
func TestToolTurnLiveRowsRunningThenDone(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	m.Update(upd("thinking_delta", `,"contentIndex":0,"delta":"let me look"`))
	if out := screen(m); !strings.Contains(out, "Thinking…") {
		t.Fatalf("no thinking label:\n%s", out)
	}
	m.Update(upd("thinking_end", `,"contentIndex":0,"content":"let me look at it"`))
	m.Update(upd("toolcall_start", `,"contentIndex":1,"id":"call1","toolName":"bash"`))
	m.Update(upd("toolcall_end", `,"contentIndex":1,"toolCall":{"type":"toolCall","id":"call1","name":"bash","arguments":{"command":"go test ./..."}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"thinking","thinking":"let me look at it"},{"type":"toolCall","id":"call1","name":"bash","arguments":{"command":"go test ./..."}}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"call1","toolName":"bash","args":{"command":"go test ./..."}}`))
	out := screen(m)
	if !strings.Contains(out, "$ go test ./...") || strings.Contains(out, "✓ $") || strings.Contains(out, "× $") {
		t.Fatalf("running row wrong:\n%s", out)
	}
	if !strings.Contains(out, "Thought for") {
		t.Fatalf("thinking not collapsed to its done label:\n%s", out)
	}
	m.Update(ev("tool_execution_update", `{"toolCallId":"call1","toolName":"bash","partialResult":{"content":[{"type":"text","text":"ok  pkg"}]}}`))
	if !strings.Contains(screen(m), "ok  pkg") {
		t.Fatal("partial output not shown")
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"call1","toolName":"bash","result":{"content":[{"type":"text","text":"FAIL pkg\nexit 1"}]},"isError":true,"durationMs":2400}`))
	out = screen(m)
	if !strings.Contains(out, "× $ go test ./...") || !strings.Contains(out, "2.4s") || !strings.Contains(out, "FAIL pkg") {
		t.Fatalf("failed row wrong:\n%s", out)
	}
	if n := strings.Count(out, "$ go test"); n != 1 {
		t.Fatalf("tool row duplicated (%d):\n%s", n, out)
	}
	m.Update(ev("agent_settled", `{}`))
	if len(m.openTools) != 0 {
		t.Fatal("open tools left after settle")
	}
}

func TestSettleClosesAbortedToolAndThinking(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	m.Update(upd("toolcall_start", `,"contentIndex":1,"id":"c9","toolName":"bash"`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"c9","toolName":"bash","args":{"command":"sleep 99"}}`))
	m.Update(ev("agent_settled", `{"aborted":true}`))
	if m.list.Animating() {
		t.Fatal("something still animates after the run ended")
	}
	if out := screen(m); !strings.Contains(out, "× $ sleep 99") {
		t.Fatalf("aborted tool should end as an error row:\n%s", out)
	}
}

func TestNestedToolCallIsIndented(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"p1","toolName":"codemode","args":{"code":"x"}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"p1/1","toolName":"read","args":{"path":"a.txt"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"p1/1","toolName":"read","result":{"content":[{"type":"text","text":"hi"}]},"isError":false,"durationMs":1}`))
	var parent, child string
	for _, l := range strings.Split(screen(m), "\n") {
		switch {
		case strings.Contains(l, "codemode"):
			parent = l
		case strings.Contains(l, "read a.txt"):
			child = l
		}
	}
	if parent == "" || child == "" {
		t.Fatalf("rows missing:\n%s", screen(m))
	}
	// both rows sit on the rail; the child is indented after it
	afterRail := func(l string) int {
		_, rest, _ := strings.Cut(l, "│ ")
		return len(rest) - len(strings.TrimLeft(rest, " "))
	}
	if afterRail(child) <= afterRail(parent) {
		t.Fatalf("nested row not indented:\nparent=%q\nchild=%q", parent, child)
	}
}

func TestCompactionAndHistorySummaries(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("compaction_end", `{"reason":"threshold","result":{"summary":"We fixed the build.","tokensBefore":150000,"estimatedTokensAfter":32000},"aborted":false}`))
	out := screen(m)
	if !strings.Contains(out, "◆ compaction 150k → ~32k tokens") || !strings.Contains(out, "We fixed the build.") {
		t.Fatalf("compaction row:\n%s", out)
	}
	m.Update(ev("compaction_end", `{"reason":"manual","aborted":false,"errorMessage":"model unavailable"}`))
	if !strings.Contains(screen(m), "model unavailable") {
		t.Fatal("compaction failure text not shown")
	}
}

func TestHiddenCustomMessageNeverShowsLiveOrInHistory(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("message_start", `{"message":{"role":"custom","customType":"subagent-notify","content":"visible text","display":true}}`))
	m.Update(ev("message_start", `{"message":{"role":"custom","customType":"secret","content":"hidden text","display":false}}`))
	out := screen(m)
	if !strings.Contains(out, "[subagent]") || !strings.Contains(out, "visible text") || strings.Contains(out, "hidden text") {
		t.Fatalf("custom messages:\n%s", out)
	}
}

// ---- the animation clock (design D11) ----

// scheduler records what the model asks to be woken for.
type scheduler struct{ pending []time.Duration }

func (s *scheduler) after(d time.Duration, f func() tea.Msg) tea.Cmd {
	s.pending = append(s.pending, d)
	return func() tea.Msg { return f() }
}

func clockModel() (*Model, *scheduler) {
	m := newModel(&fakeBackend{})
	s := &scheduler{}
	m.after = s.after
	return m, s
}

func TestIdleChatSchedulesNoFrames(t *testing.T) {
	m, s := clockModel()
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"hi"}]}}`))
	m.Update(ev("agent_settled", `{}`))
	for i := 0; i < 100; i++ { // "10 seconds" of other traffic
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	}
	if len(s.pending) != 0 || m.clockArmed || m.frames != 0 {
		t.Fatalf("idle chat armed the clock: pending=%v armed=%v frames=%d", s.pending, m.clockArmed, m.frames)
	}
}

func TestOneTickDrivesThreeSpinnersAndStopsWhenTheyEnd(t *testing.T) {
	m, s := clockModel()
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	for _, id := range []string{"a", "b"} {
		m.Update(ev("tool_execution_start", `{"toolCallId":"`+id+`","toolName":"bash","args":{"command":"sleep"}}`))
	}
	if len(s.pending) != 1 {
		t.Fatalf("want exactly one scheduled frame for three spinners, got %d", len(s.pending))
	}
	gen := m.clockGen
	for i := 0; i < 5; i++ {
		m.Update(frameMsg{gen})
		gen = m.clockGen
	}
	if m.frames != 5 || len(s.pending) != 6 {
		t.Fatalf("frames=%d scheduled=%d", m.frames, len(s.pending))
	}
	// stale generations are dropped
	m.Update(frameMsg{gen - 3})
	if m.frames != 5 {
		t.Fatal("stale frame processed")
	}
	// the three items show the same spinner glyph
	var glyphs []string
	for _, l := range strings.Split(screen(m), "\n") {
		if r := []rune(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "│"))); len(r) > 0 && strings.ContainsRune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", r[0]) {
			glyphs = append(glyphs, string(r[0]))
		}
	}
	if len(glyphs) != 3 || glyphs[0] != glyphs[1] || glyphs[1] != glyphs[2] {
		t.Fatalf("spinners out of step: %v", glyphs)
	}
	m.Update(ev("agent_settled", `{}`))
	before := len(s.pending)
	m.Update(frameMsg{m.clockGen})
	if len(s.pending) != before {
		t.Fatal("clock kept running after everything finished")
	}
}

func TestScrolledOutSpinnerDoesNotKeepTheClockRunning(t *testing.T) {
	m, s := clockModel()
	m.Update(ev("tool_execution_start", `{"toolCallId":"old","toolName":"bash","args":{"command":"sleep"}}`))
	for i := 0; i < 80; i++ {
		m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"filler line"}]}}`))
	}
	m.list.ScrollToBottom()
	m.Update(frameMsg{m.clockGen}) // let any armed tick pass
	n := len(s.pending)
	m.Update(frameMsg{m.clockGen})
	if len(s.pending) != n {
		t.Fatalf("clock still running for an item that is out of view (%d -> %d)", n, len(s.pending))
	}
}

func TestHistoryBranchAndCompactionSummariesAndErrors(t *testing.T) {
	m := newModel(&fakeBackend{})
	items := itemsFromHistory([]json.RawMessage{
		json.RawMessage(`{"role":"compactionSummary","summary":"Earlier work summarised.","tokensBefore":120000}`),
		json.RawMessage(`{"role":"branchSummary","summary":"Tried approach A.","fromId":"x"}`),
		json.RawMessage(`{"role":"assistant","content":[],"stopReason":"error","errorMessage":"529 overloaded"}`),
	}, 0, m.factory())
	m.list.Reset(items)
	out := screen(m)
	for _, want := range []string{"◆ compaction 120k tokens summarised", "Earlier work summarised.", "◆ branch summary", "Tried approach A.", "529 overloaded"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// While a reply streams the caret needs the clock; when it ends the clock stops
// and an idle chat schedules nothing again.
func TestTheStreamingCaretRunsTheClockAndItStopsWhenTheReplyEnds(t *testing.T) {
	m, s := clockModel()
	m.Resize(120, 40)
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("text_start", `,"contentIndex":0`))
	m.Update(upd("text_delta", `,"contentIndex":0,"delta":"Hello wor"`))
	if !m.clockArmed || len(s.pending) == 0 {
		t.Fatal("streaming text should run the clock for its caret")
	}
	if out := screen(m); !strings.Contains(out, "Hello wor▍") {
		t.Fatalf("no caret at the end of the streaming text:\n%s", out)
	}
	m.Update(upd("text_end", `,"contentIndex":0,"content":"Hello world"`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"text","text":"Hello world"}]}}`))
	m.Update(ev("agent_settled", `{}`))
	if out := screen(m); strings.Contains(out, "▍") || !strings.Contains(out, "Hello world") {
		t.Fatalf("the caret is gone with the stream:\n%s", out)
	}
	m.Update(frameMsg{m.clockGen}) // a frame that was already scheduled
	before := len(s.pending)
	for i := 0; i < 100; i++ {
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	}
	if len(s.pending) != before || m.clockArmed {
		t.Fatalf("an idle chat must not keep the clock: pending %d (was %d) armed %v", len(s.pending), before, m.clockArmed)
	}
}
