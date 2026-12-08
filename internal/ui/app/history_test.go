package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// bigHistory makes n messages: user, assistant with a tool call, its result, a
// closing assistant text, repeated. Message i of kind user says "question i".
func bigHistory(n int) []json.RawMessage {
	var out []json.RawMessage
	add := func(s string) { out = append(out, json.RawMessage(s)) }
	for i := 0; len(out) < n; i++ {
		add(fmt.Sprintf(`{"role":"user","content":[{"type":"text","text":"question %d"}]}`, i))
		add(fmt.Sprintf(`{"role":"assistant","content":[{"type":"toolCall","id":"call%d","name":"bash","arguments":{"command":"echo %d"}}]}`, i, i))
		add(fmt.Sprintf(`{"role":"toolResult","toolCallId":"call%d","toolName":"bash","content":[{"type":"text","text":"%s"}],"isError":false,"durationMs":5}`, i, strings.Repeat("output line\\n", 30)))
		add(fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":"answer %d with **bold** text"}]}`, i))
	}
	return out[:n]
}

func historyBackend(raw []json.RawMessage) *fakeBackend {
	b, _ := json.Marshal(map[string]any{"messages": raw})
	return &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_messages" {
			return rpc.Response{Success: true, Data: b}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
}

func TestLargeHistoryShowsNewestFirstThenFillsInOlder(t *testing.T) {
	raw := bigHistory(2000)
	m := newModel(historyBackend(raw))
	cmd := m.Init()
	// run only the history fetch and its first apply, not the batch chain
	msg := m.loadHistory()()
	_, next := m.Update(msg)
	_ = cmd
	first := m.list.Len()
	if first == 0 || first > 3*historyTail {
		t.Fatalf("first paint should hold only the newest messages, got %d items", first)
	}
	if out := screen(m); !strings.Contains(out, "answer 499") && !strings.Contains(out, "answer 499") {
		// 2000 messages = 500 groups: newest answer is 499
		t.Fatalf("newest message not visible:\n%s", out)
	}
	// background batches fill in the rest, oldest last, with the view held still
	noBar := func(view string) string { // the scrollbar's thumb shrinks as history arrives: that is its job
		rows := strings.Split(view, "\n")
		for i, r := range rows {
			plain := ansi.Strip(r)
			rows[i] = ansi.Cut(plain, 0, ansi.StringWidth(plain)-chat.BarWidth)
		}
		return strings.Join(rows, "\n")
	}
	before := noBar(m.list.View())
	for next != nil {
		msg := next()
		if _, ok := msg.(histBatchMsg); !ok {
			break
		}
		_, next = m.Update(msg)
	}
	if noBar(m.list.View()) != before {
		t.Error("prepending older history moved what the user was looking at")
	}
	if m.list.Len() != 500*4-500 { // user + tool row + answer per group (the result folds into the row)
		t.Errorf("items after all batches: %d", m.list.Len())
	}
	if _, ok := m.list.Get("t:call0"); !ok {
		t.Error("oldest tool row missing")
	}
	// the tool result must be attached even across a batch boundary
	for i := 0; i < 500; i++ {
		it, ok := m.list.Get(fmt.Sprintf("t:call%d", i))
		if !ok {
			t.Fatalf("tool row %d missing", i)
		}
		if r := it.(interface{ Result() string }).Result(); !strings.Contains(r, "output line") {
			t.Fatalf("tool row %d lost its result across a batch boundary", i)
		}
	}
	// editor history has every question
	if got := len(m.ed.History()); got != 500 {
		t.Errorf("editor history: %d", got)
	}
}

func BenchmarkHistoryOpen(b *testing.B) {
	raw := bigHistory(2000)
	data, _ := json.Marshal(map[string]any{"messages": raw})
	var worst time.Duration
	for i := 0; i < b.N; i++ {
		m := newModel(historyBackend(raw))
		var d struct {
			Messages []json.RawMessage `json:"messages"`
		}
		start := time.Now()
		_ = json.Unmarshal(data, &d) // Pi's response
		m.Update(historyMsg{d.Messages})
		_ = m.Render() // the newest messages are on screen
		if el := time.Since(start); el > worst {
			worst = el
		}
	}
	b.ReportMetric(float64(worst.Milliseconds()), "ms-to-first-paint")
	if worst > time.Second {
		b.Fatalf("history open took %v, want under 1s", worst)
	}
}

func TestSwitchReplayShowsEachCustomMessageOnce(t *testing.T) {
	hist := []json.RawMessage{
		json.RawMessage(`{"role":"custom","customType":"subagent-notify","content":"done once","display":true,"timestamp":111}`),
		json.RawMessage(`{"role":"user","content":[{"type":"text","text":"hi"}]}`),
	}
	be := historyBackend(hist)
	m := newModel(be)
	run(m, m.Init())
	// the user re-opens the session: Pi replays the custom message as a live event
	// before the rebuilt history arrives, and again after
	run(m, func() tea.Msg { return switchedMsg{what: "re-open"} })
	m.Update(ev("message_start", `{"message":{"role":"custom","customType":"subagent-notify","content":"done once","display":true,"timestamp":111}}`))
	m.Update(ev("message_end", `{"message":{"role":"custom","customType":"subagent-notify","content":"done once","display":true,"timestamp":111}}`))
	run(m, m.loadHistory())
	m.Update(ev("message_start", `{"message":{"role":"custom","customType":"subagent-notify","content":"done once","display":true,"timestamp":111}}`))
	if n := strings.Count(screen(m), "done once"); n != 1 {
		t.Fatalf("custom message shown %d times:\n%s", n, screen(m))
	}
}

// ---- messages that start while the history is still loading -----------------

func userStart(ts int, text string) PiEvent {
	return ev("message_start", fmt.Sprintf(`{"type":"message_start","message":{"role":"user","content":[{"type":"text","text":%q}],"timestamp":%d}}`, text, ts))
}

func userMsg(ts int, text string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"role":"user","content":[{"type":"text","text":%q}],"timestamp":%d}`, text, ts))
}

func assistantEvents(ts int, text string) []PiEvent {
	msg := func(content string) string {
		return fmt.Sprintf(`"message":{"role":"assistant","content":[%s],"timestamp":%d}`, content, ts)
	}
	return []PiEvent{
		ev("message_start", `{"type":"message_start",`+msg("")+`}`),
		ev("message_update", fmt.Sprintf(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":%q},`+msg(fmt.Sprintf(`{"type":"text","text":%q}`, text))+`}`, text)),
		ev("message_end", `{"type":"message_end",`+msg(fmt.Sprintf(`{"type":"text","text":%q}`, text))+`}`),
	}
}

// The first prompt can reach Pi before the history snapshot is applied: its events
// arrive while the transcript is "rebuilding" and the snapshot does not hold it.
// It used to vanish from the transcript.
func TestAMessageThatBeginsBeforeTheHistoryArrivesIsNotLost(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.rebuilding = true // what Init does
	m.Update(userStart(2000, "FIRST-PROMPT-MARKER"))
	for _, e := range assistantEvents(2001, "FIRST-REPLY-MARKER") {
		m.Update(e)
	}
	m.Update(historyMsg{msgs: []json.RawMessage{userMsg(1000, "older question")}}) // a snapshot taken before the prompt
	out := screen(m)
	for _, want := range []string{"older question", "FIRST-PROMPT-MARKER", "FIRST-REPLY-MARKER"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
}

func TestAMessageTheSnapshotAlreadyHoldsIsNotShownTwice(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.rebuilding = true
	m.Update(userStart(2000, "ONLY-ONCE-MARKER"))
	m.Update(historyMsg{msgs: []json.RawMessage{userMsg(2000, "ONLY-ONCE-MARKER")}}) // the snapshot has it too
	n := 0
	for _, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, "│ ONLY-ONCE-MARKER") { // the transcript line; the sidebar repeats the first message as the title
			n++
		}
	}
	if n != 1 {
		t.Fatalf("shown %d times:\n%s", n, screen(m))
	}
}

func TestEventsBufferedDuringAFailedHistoryLoadAreStillShown(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.rebuilding = true
	m.Update(userStart(3000, "SURVIVES-A-FAILED-LOAD"))
	m.Update(errMsg{"load history", errors.New("boom")})
	if !strings.Contains(screen(m), "SURVIVES-A-FAILED-LOAD") {
		t.Fatalf("\n%s", screen(m))
	}
}

// ---- the closing rule under a reply --------------------

func assistantWith(stop, text string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"role":"assistant","model":"fake-1","provider":"fake","stopReason":%q,"content":[{"type":"text","text":%q}],"timestamp":2000}`, stop, text))
}

func TestHistoryAddsAClosingRuleOnlyToRepliesThatFinished(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.Update(historyMsg{msgs: []json.RawMessage{
		userMsg(1000, "q1"), assistantWith("toolUse", "CALLING-A-TOOL"),
		assistantWith("stop", "FINISHED-REPLY"), assistantWith("aborted", "CUT-SHORT"),
	}})
	out := ansi.Strip(screen(m))
	if n := strings.Count(out, "◇ fake-1 via fake"); n != 1 {
		t.Fatalf("%d rules, want exactly one (after the finished reply):\n%s", n, out)
	}
	if strings.Index(out, "FINISHED-REPLY") > strings.Index(out, "◇ fake-1") {
		t.Fatalf("the rule closes the reply, it does not come before it:\n%s", out)
	}
}

func TestALiveReplyEndsWithARuleThatSaysHowLongItTook(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	start := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	now = start.Add(4200 * time.Millisecond)
	for _, e := range assistantEvents(2001, "LIVE-REPLY") {
		m.Update(e)
	}
	// the stop reason arrives on message_end
	m.Update(ev("message_end", `{"type":"message_end","message":{"role":"assistant","model":"fake-1","provider":"fake","stopReason":"stop","content":[{"type":"text","text":"LIVE-REPLY"}],"timestamp":2001}}`))
	if !strings.Contains(ansi.Strip(screen(m)), "◇ fake-1 via fake in 4.2s") {
		t.Fatalf("\n%s", ansi.Strip(screen(m)))
	}
}

// ---- the working row -----------------------------------

func workingModel() *Model {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.rebuilding = false
	return m
}

func hasWorking(m *Model) bool { _, ok := m.list.Get(chat.WorkingID); return ok }

func TestWorkingRowShowsFromTheStartOfATurnUntilTheFirstWord(t *testing.T) {
	m := workingModel()
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	m.Update(userStart(1000, "do it"))
	if !hasWorking(m) || !strings.Contains(ansi.Strip(screen(m)), "Working…") {
		t.Fatalf("no working row after sending:\n%s", screen(m))
	}
	if !strings.Contains(m.ed.View(), "Working") {
		t.Log("placeholder is set at render time")
	}
	if !strings.Contains(ansi.Strip(screen(m)), "Working… enter steers") {
		t.Fatalf("the prompt placeholder should say the model is working:\n%s", screen(m))
	}
	items := m.list.Items()
	if items[len(items)-1].ID() != chat.WorkingID {
		t.Fatal("the row must stay the last item, under the user message")
	}
	// the first words arrive: the row goes
	m.Update(ev("message_start", `{"type":"message_start","message":{"role":"assistant","content":[],"timestamp":2001}}`))
	m.Update(ev("message_update", `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Hel"},"message":{"role":"assistant","content":[{"type":"text","text":"Hel"}],"timestamp":2001}}`))
	if hasWorking(m) {
		t.Fatalf("still shown while text streams:\n%s", screen(m))
	}
}

func TestWorkingRowGoesWhenTheTurnSettlesOrIsStopped(t *testing.T) {
	for _, aborted := range []string{"false", "true"} {
		m := workingModel()
		m.Update(ev("agent_start", `{"type":"agent_start"}`))
		m.Update(userStart(1000, "x"))
		if !hasWorking(m) {
			t.Fatal("setup")
		}
		m.Update(ev("agent_settled", `{"type":"agent_settled","aborted":`+aborted+`}`))
		if hasWorking(m) || strings.Contains(ansi.Strip(screen(m)), "Working…") {
			t.Fatalf("aborted=%s: still shown", aborted)
		}
		if strings.Contains(ansi.Strip(screen(m)), "Working… enter steers") {
			t.Fatal("the working placeholder should be gone")
		}
	}
}

func TestWorkingRowReturnsBetweenToolCallsButNotWhileAToolRuns(t *testing.T) {
	m := workingModel()
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	m.Update(userStart(1000, "x"))
	m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"sleep 1"}}`))
	if hasWorking(m) {
		t.Fatal("a running tool row already shows progress")
	}
	m.Update(ev("tool_execution_end", `{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"content":[{"type":"text","text":"ok"}]},"isError":false}`))
	if !hasWorking(m) {
		t.Fatalf("after the tool ends the model is working again:\n%s", screen(m))
	}
}

func TestWorkingRowIsRemovedWithoutMovingTheViewOrSelection(t *testing.T) {
	m := workingModel()
	for i := 0; i < 30; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("message %d", i)))
	}
	m.list.Append(chat.NewWorking(m.clock, time.Now()))
	m.list.Remove(chat.WorkingID)
	if m.list.Len() != 30 || hasWorking(m) {
		t.Fatalf("len %d", m.list.Len())
	}
	if !strings.Contains(ansi.Strip(screen(m)), "message 29") {
		t.Fatal("the view lost the end of the chat")
	}
}

func TestWorkingRowGolden(t *testing.T) {
	m := workingModel()
	m.clock.Reduced = true // a still spinner: the frame is not part of the golden
	m.now = func() time.Time { return time.Date(2026, 10, 17, 12, 0, 3, 0, time.UTC) }
	m.runStart = time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m.clock.Now = m.now
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	m.runStart = time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m.Update(userStart(1000, "refactor the parser"))
	m.syncWorking()
	golden.RequireEqual(t, []byte(ansi.Strip(screen(m))))
}

// ---- busy while a tool runs ----------------------------

func statusLine(m *Model) string {
	l := m.Layout()
	if l.Status.Empty() {
		return ""
	}
	return strings.TrimRight(strings.Split(screen(m), "\n")[l.Status.Min.Y], " ")
}

func busyModel() (*Model, *time.Time) {
	m := workingModel()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.clock.Now = m.now
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	m.runStart = now
	return m, &now
}

// promptMarker is the glyph the prompt box's first row starts with, as drawn.
func promptMarker(m *Model) string {
	l := m.Layout()
	row := []rune(strings.Split(screen(m), "\n")[l.Editor.Min.Y+1])
	return string(row[2:3]) // after the border and one space
}

// promptRow is the first text row of the prompt box, trimmed.
func promptRow(m *Model) string {
	l := m.Layout()
	return strings.TrimRight(strings.Split(screen(m), "\n")[l.Editor.Min.Y+1], " ")
}

const spinnerGlyphs = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"

func TestPromptMarkerIsTheSpinnerWhileATurnRunsAndNoRowIsReservedAboveThePrompt(t *testing.T) {
	m, now := busyModel()
	idleRow := promptRow(workingModel()) // the prompt with nothing running
	m.Update(userStart(1000, "run it"))
	m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"sleep 20"}}`))
	*now = now.Add(20 * time.Second)
	m.syncWorking()
	if mk := promptMarker(m); !strings.Contains(spinnerGlyphs, mk) {
		t.Fatalf("the marker is %q, want a spinner glyph:\n%s", mk, screen(m))
	}
	if l := m.Layout(); !l.Status.Empty() {
		t.Fatalf("a busy turn alone reserves no status row, got %v", l.Status)
	}
	if out := screen(m); strings.Contains(out, "working 20s") || strings.Contains(out, "⠋ working") {
		t.Fatalf("the separate working indicator is back:\n%s", out)
	}
	if out := screen(m); !strings.Contains(out, "$ sleep 20") || !strings.Contains(out, "20s") {
		t.Fatalf("the tool row shows its own elapsed time:\n%s", out)
	}
	// the text after the marker is where it is when idle
	if i, j := strings.Index(idleRow, "Working"), strings.Index(promptRow(m), "Working"); j < 0 || i >= 0 && i != j {
		t.Fatalf("the placeholder moved: idle %d busy %d (%q)", i, j, promptRow(m))
	}
	if a, b := strings.Index(idleRow, "│"), strings.Index(promptRow(m), "│"); a != b {
		t.Fatalf("the box moved")
	}
}

func TestPromptMarkerAnimatesOnTheSharedClock(t *testing.T) {
	m, _ := busyModel()
	m.Update(userStart(1000, "x"))
	seen := map[string]bool{}
	for i := 0; i < 12; i++ {
		seen[promptMarker(m)] = true
		m.clock.Tick()
	}
	if len(seen) < 3 {
		t.Fatalf("the marker does not move: %v", seen)
	}
}

func TestPromptMarkerStaysWhenTheChatIsScrolledAwayFromTheTool(t *testing.T) {
	m, now := busyModel()
	for i := 0; i < 50; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("old%d", i), fmt.Sprintf("earlier message %d", i)))
	}
	m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"sleep 90"}}`))
	m.Render()
	m.list.ScrollToTop()
	*now = now.Add(65 * time.Second)
	if strings.Contains(screen(m), "$ sleep 90") {
		t.Fatal("setup: the tool row should be scrolled out of view")
	}
	if mk := promptMarker(m); !strings.Contains(spinnerGlyphs, mk) {
		t.Fatalf("the prompt must still say the turn is busy: %q", mk)
	}
}

func TestPromptMarkerIsTheArrowAgainWhenTheTurnSettlesOrIsStopped(t *testing.T) {
	for _, aborted := range []string{"false", "true"} {
		m, _ := busyModel()
		m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"x"}}`))
		if !strings.Contains(spinnerGlyphs, promptMarker(m)) {
			t.Fatal("setup")
		}
		m.Update(ev("agent_settled", `{"type":"agent_settled","aborted":`+aborted+`}`))
		if mk := promptMarker(m); mk != "❯" || m.busy() {
			t.Fatalf("aborted=%s: marker %q busy %v", aborted, mk, m.busy())
		}
	}
}

func TestPromptMarkerIsThereBetweenToolCallsToo(t *testing.T) {
	m, _ := busyModel()
	m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"x"}}`))
	m.Update(ev("tool_execution_end", `{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"content":[{"type":"text","text":"ok"}]},"isError":false}`))
	if mk := promptMarker(m); !strings.Contains(spinnerGlyphs, mk) {
		t.Fatalf("between tools the turn is still busy: %q", mk)
	}
}

func TestClockRunsWhileBusyEvenWithNothingAnimatingInView(t *testing.T) {
	m, _ := busyModel()
	m.list.Remove(chat.WorkingID) // the chat holds nothing that moves, as with a tool row scrolled away
	for i := 0; i < 50; i++ {
		m.list.Append(chat.NewUser(fmt.Sprintf("old%d", i), "x"))
	}
	m.Render()
	if m.list.Animating() {
		t.Fatal("setup: nothing in view animates")
	}
	// Update has already armed it (the test fed events through Update): that is the point
	if !m.clockArmed {
		t.Fatal("the clock must be armed while the turn runs, or the indicator freezes")
	}
	m.working = false
	m.clockArmed = false
	if cmd := m.armClock(); cmd != nil {
		t.Fatal("an idle chat must cost nothing: no clock")
	}
}

func TestReducedMotionKeepsAStillMarkerButTheTurnStillTicksForItsTimer(t *testing.T) {
	m, _ := busyModel()
	m.SetReducedMotion(true)
	m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"x"}}`))
	first := promptMarker(m)
	for i := 0; i < 12; i++ {
		m.clock.Tick()
	}
	if second := promptMarker(m); first != "●" || second != first {
		t.Fatalf("the marker must be a still busy glyph: %q then %q", first, second)
	}
	if !m.clockArmed {
		t.Fatal("reduced motion still needs a slow tick to move the timer")
	}
	m.clockArmed = false
	m.working = false
	if cmd := m.armClock(); cmd != nil {
		t.Fatal("no tick once the turn is over")
	}
	if mk := promptMarker(m); mk != "❯" {
		t.Fatalf("idle marker %q", mk)
	}
}

// busyGolden is the whole screen at a size, with the turn idle or running. The spinner is
// still (reduced motion) so the frame is not part of the golden.
func busyGolden(t *testing.T, w, h int, busy bool) {
	t.Helper()
	m := workingModel()
	m.Resize(w, h)
	m.clock.Reduced = true
	m.now = func() time.Time { return time.Date(2026, 10, 17, 12, 0, 3, 0, time.UTC) }
	m.clock.Now = m.now
	m.list.Append(chat.NewUser("u1", "refactor the parser"))
	if busy {
		m.Update(ev("agent_start", `{"type":"agent_start"}`))
		m.runStart = time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
		m.Update(ev("tool_execution_start", `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"go test ./..."}}`))
	}
	out := ansi.Strip(m.Render())
	if rows := strings.Count(out, "\n") + 1; rows != h {
		t.Fatalf("%dx%d: %d rows", w, h, rows)
	}
	for _, ln := range strings.Split(out, "\n") {
		if ansi.StringWidth(ln) > w {
			t.Fatalf("%dx%d: row wider than the screen: %q", w, h, ln)
		}
	}
	golden.RequireEqual(t, []byte(out))
}

func TestPromptMarkerGoldens(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		for _, busy := range []bool{false, true} {
			name := fmt.Sprintf("%dx%d-idle", sz[0], sz[1])
			if busy {
				name = fmt.Sprintf("%dx%d-busy", sz[0], sz[1])
			}
			t.Run(name, func(t *testing.T) { busyGolden(t, sz[0], sz[1], busy) })
		}
	}
}

func TestToastAndCompactingStillGetTheirRowWhileBusy(t *testing.T) {
	m, _ := busyModel()
	m.Update(userStart(1000, "x"))
	m.compacting = true
	if l := m.Layout(); l.Status.Empty() {
		t.Fatal("compacting needs its row")
	}
	if got := ansi.Strip(m.statusRegion(m.Layout().Status)); !strings.Contains(got, "compacting…") || strings.Contains(got, "working") {
		t.Fatalf("status %q", got)
	}
	m.compacting = false
	m.showToast("copied")
	if got := ansi.Strip(m.statusRegion(m.Layout().Status)); !strings.Contains(got, "copied") {
		t.Fatalf("status %q", got)
	}
}
