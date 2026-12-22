package app

import (
	"encoding/json"
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"image"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

func factsBackend() *fakeBackend {
	return &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		switch c["type"] {
		case "get_state":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"fake-1","name":"Fake One","provider":"fake"},"thinkingLevel":"high","sessionName":"auth refactor"}`)}, nil
		case "get_session_stats":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"cost":0.45,"contextUsage":{"tokens":60000,"contextWindow":200000,"percent":30}}`)}, nil
		case "get_commands":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"commands":[{"name":"skill:ponytail","source":"skill"},{"name":"skill:ponytail","source":"skill"},{"name":"fix","source":"prompt"}]}`)}, nil
		default:
			return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
		}
	}}
}

// inChat puts a message in the chat so the screen is a conversation, not the start screen
// (which has no sidebar).
func inChat(m *Model) *Model {
	m.list.Append(chat.NewUser("u-in-chat", "a message"))
	return m
}

func TestSidebarMatchesFakepiStats(t *testing.T) {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	run(m, m.Init())
	inChat(m)
	m.branch = "main"
	out := ansi.Strip(screen(m))
	rows := strings.Split(out, "\n")
	mode := rows[len(rows)-1] // the mode line says the folder, the branch, the model, the context use and the cost
	for _, want := range []string{"30%", "$0.45", "⎇ main", "Fake One"} {
		if !strings.Contains(mode, want) {
			t.Errorf("the mode line lacks %q: %q", want, mode)
		}
	}
	// and the sidebar, which says only what the mode line does not, repeats none of it
	side := sideText(m)
	if !strings.Contains(side, "auth refactor") {
		t.Errorf("the session's name is in the sidebar:\n%s", side)
	}
	for _, not := range []string{"Fake One", "high", "30%", "60k", "$0.45", "/home/u/creampi", "⎇", "folder", "model"} {
		if strings.Contains(side, not) {
			t.Errorf("the sidebar repeats %q from the mode line:\n%s", not, side)
		}
	}
	// skills have a section of their own, with the command for their full view
	for _, want := range []string{"Skills", "1 loaded", "ponytail", "/skills"} {
		if !strings.Contains(side, want) {
			t.Errorf("the sidebar lacks %q:\n%s", want, side)
		}
	}
	if strings.Contains(side, "Extensions") {
		t.Errorf("extensions are not listed in the sidebar:\n%s", side)
	}
}

func TestUnknownContextAfterCompactionShowsQuestionMark(t *testing.T) {
	m := newModel(&fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_session_stats" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"contextUsage":{"tokens":null,"percent":null,"contextWindow":200000}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"fake-1","provider":"fake"}}`)}, nil
	}})
	run(m, m.Init())
	inChat(m)
	if !strings.Contains(screen(m), "?%") {
		t.Fatalf("want ?%%:\n%s", screen(m))
	}
}

func TestContextColourInSidebarAndHeader(t *testing.T) {
	m := newModel(&fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_session_stats" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"contextUsage":{"tokens":1,"percent":92}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}})
	m.Resize(160, 50)
	run(m, m.Init())
	inChat(m)
	errCol := colourOf(sidebar.PercentStyle(f64(92), &m.styles).Render("92%"))
	warnCol := colourOf(sidebar.PercentStyle(f64(75), &m.styles).Render("75%"))
	okCol := colourOf(sidebar.PercentStyle(f64(30), &m.styles).Render("30%"))
	if errCol == "" || errCol == warnCol || errCol == okCol || warnCol == okCol {
		t.Fatalf("colours not distinct err=%q warn=%q ok=%q", errCol, warnCol, okCol)
	}
	wide := m.Render()
	m.Resize(100, 40)
	compact := m.Render()
	if !strings.Contains(wide, errCol) || !strings.Contains(compact, errCol) {
		t.Fatal("92% is not drawn in the error colour in both the sidebar and the header")
	}
}

func f64(v float64) *float64 { return &v }

func colourOf(line string) string {
	i := strings.LastIndex(line, "\x1b[38;2;")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(line[i:], 'm')
	if j < 0 {
		return ""
	}
	return line[i : i+j]
}

func TestLiveRateThenFinalAverage(t *testing.T) {
	m := newModel(&fakeBackend{})
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	m.Update(ev("agent_start", `{}`))
	now = start.Add(2 * time.Second)
	m.Update(ev("message_update", `{"usage":{"output":100},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"x"}}`))
	if !m.rate.live || !strings.Contains(screen(m), "50 tok/s") {
		t.Fatalf("live rate: live=%v tps=%v\n%s", m.rate.live, m.rate.tps, screen(m))
	}
	now = start.Add(4 * time.Second)
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if m.rate.live || !strings.Contains(screen(m), "25 tok/s") {
		t.Fatalf("final average: live=%v tps=%v\n%s", m.rate.live, m.rate.tps, screen(m))
	}
}

func TestRateCountsOnlyTheTimeRepliesAreWritten(t *testing.T) {
	// A long run with tool calls between replies: the rate is each reply's tokens over its
	// own time, and the final rate leaves out the time the tools ran.
	m := newModel(&fakeBackend{})
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	m.Update(ev("agent_start", `{}`))
	reply := func(at time.Duration, out int, took time.Duration) {
		now = start.Add(at)
		m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
		now = start.Add(at + took)
		m.Update(ev("message_update", fmt.Sprintf(`{"usage":{"output":%d},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"x"}}`, out)))
		if !m.rate.live || m.rate.tps != float64(out)/took.Seconds() {
			t.Fatalf("live rate at %v: live=%v tps=%v", at, m.rate.live, m.rate.tps)
		}
		m.Update(ev("message_end", fmt.Sprintf(`{"message":{"role":"assistant","content":[],"usage":{"output":%d}}}`, out)))
	}
	reply(0, 100, 2*time.Second)
	reply(5*time.Minute, 300, 4*time.Second) // five minutes of tools before it: not a slow model
	now = start.Add(6 * time.Minute)
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if m.rate.live || m.rate.tps != 400.0/6 {
		t.Fatalf("final average: live=%v tps=%v", m.rate.live, m.rate.tps)
	}
}

func TestContextUseRefreshesAfterEachReplyNotOnlyAtTheEnd(t *testing.T) {
	pct := 0.0
	be := &fakeBackend{}
	be.respond = func(cmd map[string]any) (rpc.Response, error) {
		if cmd["type"] == "get_session_stats" {
			return rpc.Response{Success: true, Data: json.RawMessage(fmt.Sprintf(`{"cost":0.5,"contextUsage":{"tokens":1000,"contextWindow":10000,"percent":%v}}`, pct))}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}
	m := newModel(be)
	run(m, m.loadFacts())
	if m.percent == nil || *m.percent != 0 {
		t.Fatalf("start: %v", m.percent)
	}
	m.Update(ev("agent_start", `{}`))
	pct = 42
	_, cmd := m.Update(ev("message_end", `{"message":{"role":"assistant","content":[],"usage":{"output":5}}}`))
	run(m, cmd)
	if m.percent == nil || *m.percent != 42 || !strings.Contains(modeLineOf(m), "42%") {
		t.Fatalf("after a reply, while the run goes on: %v\n%s", m.percent, modeLineOf(m))
	}
}

func TestAnOlderStatsAnswerDoesNotReplaceANewerOne(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.statsSeq = 2
	m.applyStats(statsMsg{ok: true, percent: f64(50), seq: 2})
	m.applyStats(statsMsg{ok: true, percent: f64(10), seq: 1})
	m.applyStats(statsMsg{ok: false, seq: 3}) // a failed call keeps what is shown
	if *m.percent != 50 {
		t.Fatalf("percent=%v", *m.percent)
	}
}

func TestModifiedFilesDedupedFromHistoryAndLiveCalls(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"assistant","content":[{"type":"toolCall","id":"1","name":"edit","arguments":{"path":"a.go"}},{"type":"toolCall","id":"2","name":"edit","arguments":{"path":"a.go"}},{"type":"toolCall","id":"3","name":"write","arguments":{"path":"b.md"}}]}`),
	}
	got := filesFrom(raw)
	if len(got) != 2 || got[0] != "a.go" || got[1] != "b.md" {
		t.Fatalf("%v", got)
	}
	m := newModel(&fakeBackend{})
	m.Update(historyMsg{raw})
	m.Update(ev("tool_execution_start", `{"toolCallId":"4","toolName":"edit","args":{"path":"a.go"}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"5","toolName":"write","args":{"path":"c.txt"}}`))
	if len(m.files) != 3 || m.files[0] != "a.go" || m.files[2] != "c.txt" {
		t.Fatalf("files %v", m.files)
	}
	side := ansi.Strip(sidebar.Render(m.sideData(), 40, 30, &m.styles))
	for _, want := range []string{"a.go", "b.md", "c.txt"} {
		if strings.Count(side, want) != 1 {
			t.Fatalf("%s count in sidebar:\n%s", want, side)
		}
	}
}

func TestSidebarListsOnlyExtensionsThatFailedToLoadUnderProblems(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.exts = []pi.Extension{
		{Name: "pi-powerline-footer", Row: &pi.Row{Name: "pi-powerline-footer"}},
		{Name: "pi-memory"},
		{Name: "healthy-one"},
	}
	m.Update(ev("extension_error", `{"extensionPath":"/x/pi-memory/index.ts","event":"session_start","error":"boom"}`))
	inChat(m)
	side := sideText(m)
	if !strings.Contains(side, "Problems") || !strings.Contains(side, "pi-memory") || !strings.Contains(side, "load error") {
		t.Fatalf("the failed extension should be shown:\n%s", side)
	}
	for _, not := range []string{"healthy-one", "pi-powerline-foot", "UI replaced", "Extensions"} {
		if strings.Contains(side, not) {
			t.Errorf("%q should not be in the sidebar:\n%s", not, side)
		}
	}
	healthy := newModel(&fakeBackend{})
	healthy.exts = []pi.Extension{{Name: "pi-memory"}}
	inChat(healthy)
	if strings.Contains(sideText(healthy), "Problems") {
		t.Error("no problems, no section")
	}
}

func TestSidebarSelectionAndEnter(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.files = []string{"a.go", "b.md"}
	m.Resize(160, 50)
	inChat(m)
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.focus != keysSidebar() {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "j")
	pressRun(m, "j")
	pressRun(m, "enter")
	if !strings.Contains(m.ed.Value(), "@b.md") || m.focus != keys.Editor { // a changed file is put in the prompt, as a diagnostic is
		t.Fatalf("prompt %q focus %v", m.ed.Value(), m.focus)
	}
}

func keysSidebar() keys.Focus { return keys.Sidebar }

func TestCompactHeaderAndEscClosesDetails(t *testing.T) {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.branch = "main"
	m.files = []string{"a.go"}
	m.skills = []string{"ponytail"}
	m.list.Append(chat.NewUser("u1", "a message, so the landing screen is not shown"))
	m.Resize(100, 40)
	run(m, m.loadFacts())
	out := ansi.Strip(screen(m))
	if strings.Contains(out, "◆") {
		t.Fatal("compact layout should not show the sidebar logo")
	}
	head := ansi.Strip(strings.Split(screen(m), "\n")[0])
	for _, want := range []string{"default", "╱", "auth refactor", "ctrl+d open"} { // the profile, the session, the details key
		if !strings.Contains(head, want) {
			t.Errorf("header missing %q: %q", want, head)
		}
	}
	for _, not := range []string{"/home/u/creampi", "⎇", "30%", "•"} { // these are on the mode line
		if strings.Contains(head, not) {
			t.Errorf("the header repeats %q: %q", not, head)
		}
	}
	pressRun(m, "ctrl+d")
	panel := ansi.Strip(screen(m))
	for _, want := range []string{"auth refactor", "creampi v", "default", "Changes", "1 changed", "Skills", "1 loaded", "/diff", "/skills"} {
		if !strings.Contains(panel, want) {
			t.Errorf("details missing %q\n%s", want, panel)
		}
	}
	rows := strings.Split(panel, "\n")
	own := strings.Join(rows[:layout.DetailsRows], "\n")                                                          // the panel's rows: under them is the chat, and the mode line at the bottom
	for _, not := range []string{"/home/u/creampi", "⎇", "Fake One", "60k", "$0.45", "30%", "a.go", "Modified"} { // the mode line says these, and the panel has no entries
		if strings.Contains(own, not) {
			t.Errorf("the details repeat %q\n%s", not, own)
		}
	}
	if !strings.HasPrefix(rows[0], "╱╱╱╱") || !strings.HasSuffix(strings.TrimRight(rows[0], " "), "ctrl+d close") {
		t.Errorf("the panel takes the header's place: its upper band is the top row: %q", rows[0])
	}
	pressRun(m, "esc")
	if m.detailsOpen {
		t.Fatal("esc should close the details panel")
	}
}

func TestGitBranchFollowsFolder(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(branchMsg{cwd: "/a", branch: "old"})
	if m.branch != "" {
		t.Fatal("branch for another folder must be ignored")
	}
	m.SetCwd("/a")
	m.Update(branchMsg{cwd: "/a", branch: "main"})
	if m.branch != "main" || !strings.Contains(screen(m), "⎇ main") {
		t.Fatalf("branch %q\n%s", m.branch, screen(m))
	}
}

func TestExtensionStatusWidgetTitleAndHiddenKeys(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("extension_ui_request", `{"id":"1","method":"setStatus","statusKey":"lens","statusText":"2 errors"}`))
	if !strings.Contains(screen(m), "2 errors") {
		t.Fatalf("status missing:\n%s", screen(m))
	}
	m.Update(ev("extension_ui_request", `{"id":"2","method":"setStatus","statusKey":"token-speed","statusText":"hidden"}`))
	if strings.Contains(screen(m), "hidden") {
		t.Fatal("hidden status key was shown")
	}
	m.Update(ev("extension_ui_request", `{"id":"3","method":"setStatus","statusKey":"lens"}`))
	if strings.Contains(screen(m), "2 errors") {
		t.Fatal("status not cleared")
	}
	m.Update(ev("extension_ui_request", `{"id":"4","method":"setWidget","widgetKey":"mine","widgetLines":["above one","above two"],"widgetPlacement":"aboveEditor"}`))
	m.Update(ev("extension_ui_request", `{"id":"5","method":"setWidget","widgetKey":"powerline-top","widgetLines":["nope"]}`))
	if !strings.Contains(screen(m), "above one") || strings.Contains(screen(m), "nope") {
		t.Fatalf("widget:\n%s", screen(m))
	}
	m.Update(ev("extension_ui_request", `{"id":"6","method":"setWidget","widgetKey":"mine"}`))
	if strings.Contains(screen(m), "above one") {
		t.Fatal("widget not cleared")
	}
	m.Update(ev("extension_ui_request", `{"id":"7","method":"setWidget","widgetKey":"below","widgetLines":["under"],"widgetPlacement":"belowEditor"}`))
	if !strings.Contains(screen(m), "under") {
		t.Fatal("below widget missing")
	}
	m.Update(ev("extension_ui_request", `{"id":"8","method":"setTitle","title":"pi - my project"}`))
	if m.View().WindowTitle != "pi - my project" {
		t.Fatalf("title %q", m.View().WindowTitle)
	}
	m.Update(ev("extension_ui_request", `{"id":"9","method":"notify","message":"watch out","notifyType":"warning"}`))
	if !announced(m, "watch out") {
		t.Fatal("notify missing")
	}
	// warning colour differs from info
	m.toastKind = "info"
	info := m.toastStyle().Render("watch out")
	m.toastKind = "error"
	err := m.toastStyle().Render("watch out")
	if info == err {
		t.Fatal("notify levels share a style")
	}
	m.Update(ev("extension_ui_request", `{"id":"10","method":"set_editor_text","text":"prefilled"}`))
	if m.ed.Value() != "prefilled" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func TestDesktopNotifyRules(t *testing.T) {
	var got []string
	m := newModel(&fakeBackend{})
	m.onNotify = func(title, body string) tea.Cmd {
		got = append(got, title+"|"+body)
		return nil
	}
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	now := start
	m.now = func() time.Time { return now }
	m.sessionName = "auth refactor"
	m.Update(ev("agent_start", `{}`))
	now = start.Add(2 * time.Second)
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if len(got) != 0 {
		t.Fatalf("unknown focus, short run notified: %v", got)
	}
	now = start.Add(30 * time.Second)
	m.Update(ev("agent_start", `{}`))
	now = start.Add(42 * time.Second)
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if len(got) != 1 || got[0] != "creampi: done|auth refactor" {
		t.Fatalf("long unknown-focus run: %v", got)
	}
	m.Update(tea.FocusMsg{})
	m.Update(ev("agent_settled", `{"aborted":false}`))
	if len(got) != 1 {
		t.Fatalf("focused window notified: %v", got)
	}
	m.Update(tea.BlurMsg{})
	m.Update(ev("agent_settled", `{"aborted":true}`))
	if len(got) != 1 {
		t.Fatalf("aborted run notified: %v", got)
	}
	m.Update(ev("extension_ui_request", `{"id":"1","method":"confirm","title":"Save?"}`))
	if len(got) != 2 || !strings.Contains(got[1], "input needed") {
		t.Fatalf("dialog: %v", got)
	}
	m.Update(CrashMsg{Err: errBoom()})
	if len(got) != 3 || !strings.Contains(got[2], "Pi exited") {
		t.Fatalf("crash: %v", got)
	}
	m.notifyOn = false
	m.Update(CrashMsg{})
	if len(got) != 3 {
		t.Fatal("disabled setting still notified")
	}
}

func errBoom() error { return errStr("exit status 3") }

type errStr string

func (e errStr) Error() string { return string(e) }

var _ = sidebar.PercentText

func TestHeaderShortensALongSessionNameAndSaysOpenOrClose(t *testing.T) {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.SetProfile("pi-dev")
	m.list.Append(chat.NewUser("u1", "hi"))
	m.Resize(60, 30)
	run(m, m.loadFacts())
	m.sessionName = strings.Repeat("a long session name that has to be cut ", 4) // after the facts, which name it "auth refactor"
	head := ansi.Strip(strings.Split(screen(m), "\n")[0])
	if !strings.HasPrefix(head, "▀▀▀▀▀▀ pi-dev ╱╱╱╱ a long session name") || !strings.Contains(head, "…") || ansi.StringWidth(head) > 60 || !strings.Contains(head, "ctrl+d open") {
		t.Fatalf("header %q", head)
	}
	pressRun(m, "ctrl+d")
	if h := ansi.Strip(strings.Split(screen(m), "\n")[0]); !strings.Contains(h, "ctrl+d close") {
		t.Fatalf("header while open: %q", h)
	}
}

func TestDetailsPanelShowsTheTotalsBlocksAndNoEntries(t *testing.T) {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.list.Append(chat.NewUser("u1", "hi"))
	m.files = []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go", "g.go", "h.go", "i.go", "j.go", "k.go", "l.go"}
	m.exts = []pi.Extension{{Name: "pi-memory"}}
	m.Update(ev("extension_error", `{"extensionPath":"/x/pi-memory/index.ts","event":"session_start","error":"boom"}`))
	m.skills = []string{"ponytail"}
	m.Resize(100, 40)
	run(m, m.loadFacts())
	m.detailsOpen = true
	out := ansi.Strip(m.detailsRegion(image.Rect(0, 0, 100, 10)))
	for _, want := range []string{"Changes", "12 changed", "/diff", "Skills", "1 loaded", "/skills"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"a.go", "more", "ponytail", "Problems", "pi-memory"} {
		if strings.Contains(out, not) {
			t.Fatalf("the panel has only totals: %q is an entry:\n%s", not, out)
		}
	}
}

func TestTheHeaderNamesTheProfileAndFallsBackToTheFirstPrompt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 40)
	m.list.Append(chat.NewUser("u1", "a message"))
	m.SetProfile("pi-dev")
	header := func() string { return ansi.Strip(strings.Split(screen(m), "\n")[0]) }
	if h := header(); !strings.HasPrefix(h, "▀▀▀▀▀▀ pi-dev ╱╱╱╱ new session") {
		t.Errorf("a named profile and no session name yet: %q", h)
	}
	m.ed.SetHistory([]string{"fix the login bug"})
	if h := header(); !strings.Contains(h, "fix the login bug") {
		t.Errorf("the first prompt names an unnamed session: %q", h)
	}
	m.sessionName = "auth refactor"
	if h := header(); !strings.Contains(h, "auth refactor") || strings.Contains(h, "fix the login") {
		t.Errorf("the session's name wins: %q", h)
	}
	m.SetProfile("default")
	if h := header(); !strings.HasPrefix(h, "▀▀▀▀▀▀ default ╱╱╱╱") {
		t.Errorf("the default profile says so: %q", h)
	}
	m.sessionName = strings.Repeat("a very long session name ", 10)
	for _, w := range []int{100, 60} {
		m.Resize(w, 30)
		if h := header(); ansi.StringWidth(h) > w || !strings.HasSuffix(strings.TrimRight(h, " "), "ctrl+d open") {
			t.Errorf("%d wide: %q", w, h)
		}
	}
}
