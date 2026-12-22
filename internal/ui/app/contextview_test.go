package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// ctxRig is a model whose Pi reports these figures, and whose companion reports these sizes.
type ctxRig struct {
	m  *Model
	be *fakeBackend
}

// pi's answers: the context in use (nil tokens: unknown) and the conversation, by characters per role
func (r *ctxRig) pi(tokens *int, window int, prompts, answers, results int) {
	r.be.respond = func(cmd map[string]any) (rpc.Response, error) {
		switch cmd["type"] {
		case "get_session_stats":
			tok := "null"
			if tokens != nil {
				tok = fmt.Sprint(*tokens)
			}
			return rpc.Response{Success: true, Data: json.RawMessage(fmt.Sprintf(`{"contextUsage":{"tokens":%s,"contextWindow":%d}}`, tok, window))}, nil
		case "get_messages":
			text := func(n int) string { return strings.Repeat("x", n) }
			msgs := []string{
				fmt.Sprintf(`{"role":"user","content":[{"type":"text","text":%q}]}`, text(prompts)),
				fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":%q}]}`, text(answers)),
				fmt.Sprintf(`{"role":"toolResult","content":[{"type":"text","text":%q}]}`, text(results)),
			}
			return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[` + strings.Join(msgs, ",") + `]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}
}

func newCtxRig(t *testing.T) *ctxRig {
	t.Helper()
	be := &fakeBackend{ctxSupport: ContextReady}
	m := newModel(be)
	m.Resize(120, 40)
	m.cwd, m.home, m.agentDir = fixedTemp(t), fixedTemp(t), fixedTemp(t)
	r := &ctxRig{m: m, be: be}
	k := 1000
	r.pi(&k, 200000, 4000, 8000, 12000)
	return r
}

func (r *ctxRig) open(t *testing.T) string {
	t.Helper()
	run(r.m, r.m.openContext())
	if r.m.picker != "context" {
		t.Fatalf("the window did not open (picker %q)", r.m.picker)
	}
	return ansi.Strip(screen(r.m))
}

func ints(n int) *int { return &n }

// sized makes n entries named by the pattern, each c characters
func sized(pattern string, n, c int) []Sized {
	var out []Sized
	for i := 1; i <= n; i++ {
		out = append(out, Sized{Name: fmt.Sprintf(pattern, i), Chars: c})
	}
	return out
}

func TestContextShowsTheMeasuredTotalAndEachPartWithAnEstimateAndABar(t *testing.T) {
	r := newCtxRig(t)
	r.pi(ints(46000), 200000, 4000, 8000, 12000)
	r.be.ctxSizes = ContextSizes{
		Seen: true, Shape: "chat-messages", System: 24000 + 3600 + 4800 + 2000,
		Files: []Sized{{Name: "/work/AGENTS.md", Chars: 3600}}, Skills: sized("skill-%02d", 12, 400), Tools: sized("tool-%02d", 20, 1200), Memory: 2000,
	}
	out := r.open(t)
	for _, want := range []string{"Pi measured 46k of 200k tokens in use (23%)", "System prompt", "AGENTS.md", "Skills list (12)", "Tool declarations (20)", "Memory", "Your prompts", "Answers", "Tool results", "░", "█", "~"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// the system prompt is what is left of it after the file, the skills and the memory
	if !strings.Contains(out, "~6.0k") { // 24000 chars
		t.Errorf("the system prompt's own size is ~6k:\n%s", out)
	}
}

func TestContextSaysHowMuchIsNotAccountedFor(t *testing.T) {
	r := newCtxRig(t)
	// the parts: 40k tokens of estimates, Pi measured 46k
	r.pi(ints(46000), 200000, 40000, 40000, 40000) // conversation: 30k tokens
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 40000, Tools: sized("t%d", 5, 8000)}
	out := r.open(t)
	row := ""
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "accounted for") || strings.Contains(ln, "over Pi's total") {
			row = ln
		}
	}
	// parts: system 10k - 0 skills/files + tools 10k + conversation 30k = 50k, which is over 46k
	if !strings.Contains(row, "over Pi's total") || !strings.Contains(row, "~4.0k") {
		t.Fatalf("row %q:\n%s", row, out)
	}

	r = newCtxRig(t)
	r.pi(ints(46000), 200000, 4000, 4000, 4000)
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 80000, Tools: sized("t%d", 2, 4000)}
	out = r.open(t)
	// 20k system + 2k tools + 3k conversation = 25k; 46k measured: 21k are not accounted for
	if !strings.Contains(out, "Not accounted for") || !strings.Contains(out, "~21k") {
		t.Fatalf("the row for what is not accounted for:\n%s", out)
	}
	// and no part's figure was changed to hide it
	if !strings.Contains(out, "~20k") {
		t.Fatalf("the system prompt's own figure must stay ~20k:\n%s", out)
	}
}

func TestContextRightAfterACompactionSaysTheTotalIsNotKnownAndStillListsTheParts(t *testing.T) {
	r := newCtxRig(t)
	r.pi(nil, 200000, 400, 400, 400)
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 4000, Tools: sized("t%d", 3, 400)}
	out := r.open(t)
	if !strings.Contains(out, "Pi has not measured the context yet") {
		t.Errorf("the total is not known yet:\n%s", out)
	}
	for _, want := range []string{"System prompt", "Tool declarations (3)", "Your prompts"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Not accounted for") {
		t.Errorf("without a measured total there is nothing to take the parts from:\n%s", out)
	}
}

func TestContextListsTheMostExpensiveToolFirst(t *testing.T) {
	r := newCtxRig(t)
	tools := append(sized("small-%d", 9, 800), Sized{Name: "big-tool", Chars: 3600}) // about 900 tokens
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 4000, Tools: tools}
	out := r.open(t)
	i := strings.Index(out, "Tools · 10 · largest first")
	if i < 0 {
		t.Fatalf("no tools list:\n%s", out)
	}
	first := strings.SplitN(out[i:], "\n", 3)[1]
	if !strings.Contains(first, "big-tool") || !strings.Contains(first, "~900") {
		t.Errorf("the first tool row is %q", first)
	}
}

func TestContextWithoutTheCompanionShowsTheTotalTheConversationAndTheSkillsAndSaysWhatIsMissing(t *testing.T) {
	r := skillsRig(t, ``, ``)
	r.be.ctxSupport = ContextNoBridge
	r.allLoaded()
	cr := &ctxRig{m: r.m, be: r.be}
	cr.pi(ints(9000), 200000, 400, 800, 1200)
	out := cr.open(t)
	for _, want := range []string{"Pi measured 9.0k of 200k tokens", "Your prompts", "Skills list (4)", "u1", "p1", "companion extension"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"System prompt  ", "Tool declarations"} {
		if strings.Contains(out, not) {
			t.Errorf("%q cannot be shown without the companion:\n%s", not, out)
		}
	}
}

func TestContextWithAnOlderCompanionSaysToUpdateIt(t *testing.T) {
	r := newCtxRig(t)
	r.be.ctxSupport = ContextOldBridge
	out := r.open(t)
	if !strings.Contains(out, "older than this creampi") || !strings.Contains(out, "quit creampi and start it again") {
		t.Errorf("the notice:\n%s", out)
	}
}

func TestContextWithARequestFormatItCannotMeasureShowsToolsAsUnknown(t *testing.T) {
	r := newCtxRig(t)
	r.pi(ints(30000), 200000, 4000, 4000, 4000)
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "unknown", System: 8000, Tools: nil}
	out := r.open(t)
	row := ""
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "Tool declarations") {
			row = ln
		}
	}
	if !strings.Contains(row, "unknown") {
		t.Errorf("the tools' row %q:\n%s", row, out)
	}
	if !strings.Contains(out, "request format cannot be measured") || !strings.Contains(out, "Not accounted for") {
		t.Errorf("the note and the difference:\n%s", out)
	}
	if strings.Contains(out, "Tools · ") {
		t.Errorf("there is no tools list to show:\n%s", out)
	}
}

func TestContextBeforeTheFirstRequestSaysSizesComeFromTheFirstRequestAndShowsTheSkills(t *testing.T) {
	r := skillsRig(t, ``, ``)
	r.allLoaded()
	r.be.ctxSupport, r.be.ctxSizes = ContextReady, ContextSizes{Seen: false}
	cr := &ctxRig{m: r.m, be: r.be}
	cr.pi(nil, 200000, 0, 0, 0)
	out := cr.open(t)
	if !strings.Contains(out, "measured from the first request") || !strings.Contains(out, "Skills list (4)") {
		t.Errorf("before the first request:\n%s", out)
	}
}

func TestContextShowsWhenTheCompanionDoesNotAnswer(t *testing.T) {
	r := newCtxRig(t)
	r.be.ctxErr = fmt.Errorf("creampi did not answer in time")
	out := r.open(t)
	if !strings.Contains(out, "did not answer") {
		t.Errorf("the notice:\n%s", out)
	}
}

func TestContextOpensAtOnceWithoutWaitingForTheNumbers(t *testing.T) {
	r := newCtxRig(t)
	r.m.openContext() // the command is not run: the window must already be there
	if r.m.picker != "context" {
		t.Fatalf("picker %q", r.m.picker)
	}
	if out := ansi.Strip(screen(r.m)); !strings.Contains(out, "measuring") {
		t.Errorf("the window says it is measuring:\n%s", out)
	}
}

func TestContextAnAnswerForAWindowThatWasClosedIsDropped(t *testing.T) {
	r := newCtxRig(t)
	cmd := r.m.openContext()
	r.m.picker = ""
	r.m.closeDialog()
	run(r.m, cmd) // must not panic or reopen anything
	if r.m.dialogs.Len() != 0 {
		t.Error("a dialog came back")
	}
}

func TestContextIsACommandAndAPaletteEntry(t *testing.T) {
	r := newCtxRig(t)
	for _, c := range commandTable() {
		if c.label == "Context" && c.action == "context" && len(c.slashes) == 1 && c.slashes[0] == "context" {
			run(r.m, r.m.runAction("context", "context", "Context"))
			if r.m.picker != "context" {
				t.Fatalf("picker %q", r.m.picker)
			}
			return
		}
	}
	t.Fatal("no Context command")
}

func TestContextSlashCommandOpensTheWindow(t *testing.T) {
	r := newCtxRig(t)
	submitLine(r.m, "/context")
	if r.m.picker != "context" {
		t.Fatalf("picker %q:\n%s", r.m.picker, screen(r.m))
	}
}

func TestEnterOnASkillOpensItsSwitchWithItHighlighted(t *testing.T) {
	r := skillsRig(t, ``, ``)
	r.allLoaded()
	cr := &ctxRig{m: r.m, be: r.be}
	cr.pi(ints(9000), 200000, 0, 0, 0)
	cr.be.ctxSupport = ContextReady
	cr.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 4000, Skills: []Sized{{Name: "u1", Chars: 600}, {Name: "p1", Chars: 900}}, Tools: nil}
	cr.open(t)
	top := r.m.dialogs.Top()
	for i, row := range r.m.ctx.rows {
		if row.kind == "skill" && row.name == "p1" {
			top.Cursor = i
		}
	}
	pressRun(r.m, "enter")
	if r.m.picker != "settings" || r.m.set.win.title != "Extensions" || r.m.set.tab != setSkills {
		t.Fatalf("picker %q window %q tab %d", r.m.picker, r.m.set.win.title, r.m.set.tab)
	}
	cur, ok := r.m.currentSkill()
	if !ok || cur.Name != "p1" {
		t.Fatalf("the highlighted skill is %+v, want p1:\n%s", cur, screen(r.m))
	}
	if r.m.set.pick != nil {
		t.Error("the pick should be used up")
	}
}

func TestEnterOnAToolOpensItsSwitchWithItHighlighted(t *testing.T) {
	r := toolsRig(t, ``, ``)
	r.m.picker, r.m.set.open = "", false
	r.m.closeDialog()
	cr := &ctxRig{m: r.m, be: r.be}
	cr.pi(ints(9000), 200000, 0, 0, 0)
	cr.be.ctxSupport = ContextReady
	cr.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 4000, Tools: []Sized{{Name: "read", Chars: 800}, {Name: "subagent", Chars: 3000}}}
	cr.open(t)
	top := r.m.dialogs.Top()
	for i, row := range r.m.ctx.rows {
		if row.kind == "tool" && row.name == "subagent" {
			top.Cursor = i
		}
	}
	pressRun(r.m, "enter")
	cur, ok := r.m.currentTool()
	if r.m.set.tab != setTools || !ok || cur.Name != "subagent" {
		t.Fatalf("tab %d, highlighted tool %+v:\n%s", r.m.set.tab, cur, screen(r.m))
	}
}

func TestEnterOnAPartDoesNothing(t *testing.T) {
	r := newCtxRig(t)
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 4000, Tools: sized("t%d", 2, 400)}
	r.open(t)
	pressRun(r.m, "enter")
	if r.m.picker != "context" {
		t.Errorf("picker %q: Enter on the system prompt has nowhere to go", r.m.picker)
	}
}

func TestContextGoldenAt100x30(t *testing.T) {
	r := skillsRig(t, ``, ``)
	r.m.Resize(100, 30)
	r.m.home = "/home/user"
	cr := &ctxRig{m: r.m, be: r.be}
	cr.pi(ints(46000), 200000, 20000, 48000, 60000)
	cr.be.ctxSupport = ContextReady
	cr.be.ctxSizes = ContextSizes{
		Seen: true, Shape: "chat-messages", System: 18000 + 3600 + 1280 + 2000,
		Files:  []Sized{{Name: "/home/user/work/AGENTS.md", Chars: 3600}},
		Skills: []Sized{{Name: "ponytail", Chars: 640}, {Name: "agentmail", Chars: 400}, {Name: "linear-cli", Chars: 240}},
		Tools:  []Sized{{Name: "subagent", Chars: 7600}, {Name: "bash", Chars: 1800}, {Name: "read", Chars: 900}, {Name: "edit", Chars: 880}},
		Memory: 2000,
	}
	cr.open(t)
	golden.RequireEqual(t, []byte(maskPathLines(screen(r.m))))
}

func TestContextFitsA40By10Terminal(t *testing.T) {
	r := newCtxRig(t)
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 18000, Skills: sized("skill-%02d", 6, 400), Tools: sized("tool-%02d", 9, 900), Memory: 2000}
	r.open(t)
	r.m.Resize(40, 10)
	rows := strings.Split(screen(r.m), "\n")
	if len(rows) != 10 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, row := range rows {
		if w := ansi.StringWidth(row); w > 40 {
			t.Errorf("row %d is %d wide", i, w)
		}
	}
	if !strings.Contains(ansi.Strip(screen(r.m)), "esc close") {
		t.Errorf("the way out must show:\n%s", screen(r.m))
	}
}

func TestContextCountsTheConversationByWhoWroteIt(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"user","content":"abcd"}`),
		json.RawMessage(`{"role":"user","content":[{"type":"text","text":"efgh"},{"type":"image","data":"zzzzzzzz"}]}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"hmmm"},{"type":"text","text":"12345678"},{"type":"toolCall","name":"read","arguments":{"path":"a"}}]}`),
		json.RawMessage(`{"role":"toolResult","content":[{"type":"text","text":"out"}]}`),
		json.RawMessage(`{"role":"custom","content":"note"}`),
		json.RawMessage(`not json`),
	}
	got := conversationSize(raw)
	want := ctxConv{Prompts: 4 + 4 + 4, Answers: 8 + len(`{"path":"a"}`), Results: 3}
	if got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestContextEstimatesAreCharactersOverFourAndShownWithATilde(t *testing.T) {
	for chars, want := range map[int]string{0: "~0", 400: "~100", 3400: "~850", 4000: "~1.0k", 18000: "~4.5k", 46000: "~12k", 400000: "~100k"} {
		if got := ctxFmt(ctxTokens(chars)); got != want {
			t.Errorf("%d characters: %q, want %q", chars, got, want)
		}
	}
}

func TestContextBarsNeverShowAPartAsNothingOrOverTheWindow(t *testing.T) {
	if got := ctxBar(1, 200000); !strings.HasPrefix(got, "█░") || !strings.HasSuffix(got, "<1%") {
		t.Errorf("a tiny part still shows: %q", got)
	}
	if got := ctxBar(500000, 200000); strings.Count(got, "█") != ctxBarWidth {
		t.Errorf("over the window: %q", got)
	}
	if got := ctxBar(5, 0); !strings.Contains(got, "░") {
		t.Errorf("no window: %q", got)
	}
}

func TestContextShowsThePercentageTheModeLineShows(t *testing.T) {
	r := newCtxRig(t)
	// 3,600 of 200,000 tokens is 1.8%: the mode line rounds it to 2%, and so does the window
	r.be.respond = func(cmd map[string]any) (rpc.Response, error) {
		if cmd["type"] == "get_session_stats" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"contextUsage":{"tokens":3600,"contextWindow":200000,"percent":1.8}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[]}`)}, nil
	}
	r.be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 400, Tools: nil}
	if out := r.open(t); !strings.Contains(out, "Pi measured 3.6k of 200k tokens in use (2%)") {
		t.Errorf("the line under the title:\n%s", out)
	}
}

func TestContextFileLabelsKeepTheFilesOwnName(t *testing.T) {
	for _, c := range []struct{ path, cwd, home, want string }{
		{"/work/proj/AGENTS.md", "/work/proj", "/home/u", "AGENTS.md"},
		{"/work/proj/docs/CLAUDE.md", "/work/proj", "/home/u", "docs/CLAUDE.md"},
		{"/home/u/.pi/agent/AGENTS.md", "/work/proj", "/home/u", "~/.pi/agent/AGENTS.md"},
		{"/work/proj-other/AGENTS.md", "/work/proj", "/home/u", "/work/proj-other/AGENTS.md"}, // not inside the folder
		{"/very/long/" + strings.Repeat("dir/", 20) + "AGENTS.md", "/work", "/home/u", "…" + strings.Repeat("dir/", 20)[len(strings.Repeat("dir/", 20))-(43-len("AGENTS.md")):] + "AGENTS.md"},
	} {
		if got := fileLabel(c.path, c.cwd, c.home); got != c.want {
			t.Errorf("%q: %q, want %q", c.path, got, c.want)
		}
	}
}
