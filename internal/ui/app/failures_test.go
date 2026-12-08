package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// The real text pi-subagents 0.73.1 sends for a failed background run: no details field at all.
func realFailureText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../subagents/testdata/notices/background-failed.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const failedRunID = "eeee1111-0000-0000-0000-000000000000"

// liveCustom is a live custom message as Pi streams it, with the timestamp that identifies it.
func liveCustom(typ string, display bool, text string, ts int64) PiEvent {
	b, _ := json.Marshal(map[string]any{"message": map[string]any{"role": "custom", "customType": typ, "display": display, "content": text, "timestamp": ts}})
	return ev("message_start", string(b))
}

// failRig is a model that records desktop notifications, unfocused.
type failRig struct {
	m    *Model
	sent []string
}

func newFailRig() *failRig {
	r := &failRig{m: subModel()}
	r.m.notifyOn = true
	r.m.onNotify = func(title, body string) tea.Cmd { r.sent = append(r.sent, title+"|"+body); return nil }
	r.m.Update(tea.BlurMsg{})
	r.m.Update(ev("message_start", `{"message":{"role":"user","content":"go","timestamp":1}}`)) // past the start screen
	return r
}

func (r *failRig) send(e tea.Msg) { _, cmd := r.m.Update(e); run(r.m, cmd) }

func (r *failRig) entries(level string) []notification {
	var out []notification
	for _, n := range r.m.ntf.list {
		if n.level == level {
			out = append(out, n)
		}
	}
	return out
}

func TestTheRealFailureMessageIsMarkedAndAnnounced(t *testing.T) {
	r := newFailRig()
	toasts := r.m.toastID
	r.send(liveCustom("subagent-notify", true, realFailureText(t), 1))
	// the chat row is a failure row
	it, ok := r.m.list.Get("c:subagent-notify:1")
	if !ok {
		t.Fatal("no row")
	}
	if n, ok := it.(*chat.Notice); !ok || !n.IsErr() {
		t.Fatalf("the row is not marked as a failure")
	}
	es := r.entries("error")
	if len(es) != 1 || !strings.HasPrefix(es[0].text, "reviewer subagent failed: 400 ") || !strings.Contains(es[0].text, "client version sent to the provider is too old") {
		t.Fatalf("entries %+v", r.m.ntf.list)
	}
	if r.m.toastID != toasts+1 || r.m.toastKind != "error" {
		t.Fatalf("no error toast (%d → %d, %q)", toasts, r.m.toastID, r.m.toastKind)
	}
	if r.m.ntf.unread() != 1 || !strings.Contains(r.m.notificationsBadge(), "1") {
		t.Fatal("not counted in the badge")
	}
	if len(r.sent) != 1 || !strings.HasPrefix(r.sent[0], "creampi: subagent failed|reviewer subagent failed") {
		t.Fatalf("desktop %v", r.sent)
	}
}

func TestFocusedFailureHasNoDesktopNotificationButStillAToast(t *testing.T) {
	r := newFailRig()
	r.m.Update(tea.FocusMsg{})
	r.send(liveCustom("subagent-notify", true, realFailureText(t), 1))
	if len(r.sent) != 0 || len(r.entries("error")) != 1 || r.m.toast == "" {
		t.Fatalf("sent %v, entries %v, toast %q", r.sent, r.m.ntf.list, r.m.toast)
	}
}

func TestSnapshotThenMessageIsOneEntryAndOneToast(t *testing.T) {
	r := newFailRig()
	r.send(widgetEv(runJSON(failedRunID, "running", "")))
	toasts := r.m.toastID
	// the run fails; the snapshot also has its step child, which must not count again
	r.send(widgetEv(`{"id":"` + failedRunID + `","kind":"subagent","label":"reviewer","state":"failed","children":[{"id":"step:0","kind":"step","label":"reviewer","state":"failed"}]}`))
	if es := r.entries("error"); len(es) != 1 || es[0].text != "reviewer subagent failed" {
		t.Fatalf("after the snapshot: %+v", r.m.ntf.list)
	}
	r.send(liveCustom("subagent-notify", true, realFailureText(t), 1))
	es := r.entries("error")
	if len(es) != 1 || es[0].count != 1 || !strings.HasPrefix(es[0].text, "reviewer subagent failed: 400 ") {
		t.Fatalf("after the message: %+v", r.m.ntf.list)
	}
	if r.m.toastID != toasts+1 || len(r.sent) != 1 {
		t.Fatalf("toasts %d, desktop %v", r.m.toastID-toasts, r.sent)
	}
	// the same message again (a replay) adds nothing
	r.send(liveCustom("subagent-notify", true, realFailureText(t), 1))
	if es := r.entries("error"); len(es) != 1 || es[0].count != 1 {
		t.Fatalf("a replay counted: %+v", es)
	}
}

func TestARunFirstSeenFailedIsNotAnnounced(t *testing.T) {
	r := newFailRig()
	r.send(widgetEv(runJSON("old", "failed", "")))
	if len(r.m.ntf.list) != 0 {
		t.Fatalf("%+v", r.m.ntf.list)
	}
}

func TestTwoRunsWithTheSameErrorShareOneEntry(t *testing.T) {
	r := newFailRig()
	text := func(id string) string {
		return "Background task failed: **scout**\n\nscout:\nboom\n\nRetention-managed async directory: /x/" + id
	}
	r.send(liveCustom("subagent-notify", true, text("r1"), 1))
	r.send(liveCustom("subagent-notify", true, text("r2"), 2))
	if es := r.entries("error"); len(es) != 1 || es[0].count != 2 {
		t.Fatalf("%+v", es)
	}
	// a keyless failure reported twice is two failures
	r2 := newFailRig()
	k := "Workflow child failed: **repair**\nWorkflow run: w\nError: bad key\nStatus: workflow still running"
	r2.send(liveCustom("subagent-incremental-child-notify", true, k, 1))
	r2.send(liveCustom("subagent-incremental-child-notify", true, k, 2))
	if es := r2.entries("error"); len(es) != 1 || es[0].count != 2 || es[0].text != "repair subagent failed: bad key" {
		t.Fatalf("%+v", es)
	}
}

func TestRunsSharingAnEntryMoveOneByOne(t *testing.T) {
	r := newFailRig()
	r.send(widgetEv(runJSON("a", "running", "") + "," + runJSON("b", "running", "")))
	r.send(widgetEv(`{"id":"a","kind":"subagent","label":"reviewer","state":"failed"},{"id":"b","kind":"subagent","label":"reviewer","state":"failed"}`))
	if es := r.entries("error"); len(es) != 1 || es[0].count != 2 {
		t.Fatalf("%+v", es)
	}
	r.send(liveCustom("subagent-notify", true, "Background task failed: **reviewer**\n\nreviewer:\nerror X\n\nRetention-managed async directory: /x/a", 1))
	r.send(liveCustom("subagent-notify", true, "Background task failed: **reviewer**\n\nreviewer:\nerror Y\n\nRetention-managed async directory: /x/b", 2))
	got := map[string]int{}
	for _, e := range r.entries("error") {
		got[e.text] = e.count
	}
	if len(got) != 2 || got["reviewer subagent failed: error X"] != 1 || got["reviewer subagent failed: error Y"] != 1 {
		t.Fatalf("%v", got)
	}
}

func TestAHiddenCompletionWithAFailedChildIsAnnounced(t *testing.T) {
	r := newFailRig()
	r.send(liveCustom("subagent-notify", false, "Background tasks completed (1): **workflow**\n\n1. workflow\nDone.\nChild runs: scout=c1 (completed), review=c2 (failed)", 1))
	if es := r.entries("error"); len(es) != 1 || es[0].text != "review subagent failed" {
		t.Fatalf("%+v", r.m.ntf.list)
	}
}

func TestAForegroundChildThatFailedIsAnnounced(t *testing.T) {
	r := newFailRig()
	end := func(details string) PiEvent {
		return ev("tool_execution_end", `{"toolCallId":"c1","toolName":"subagent","result":{"content":[{"type":"text","text":"x"}],"details":`+details+`},"isError":false}`)
	}
	r.send(end(`{"mode":"single","runId":"f1","results":[{"index":0,"agent":"worker","exitCode":1,"error":"429 rate_limit_error","sessionFile":"/s/run-0/session.jsonl"}]}`))
	es := r.entries("error")
	if len(es) != 1 || es[0].text != "worker subagent failed: 429 rate_limit_error" {
		t.Fatalf("%+v", r.m.ntf.list)
	}
	// its later detached message (same session file) is the same run
	r.send(liveCustom("subagent-notify", true, "Detached foreground task failed: **worker**\n\n429 rate_limit_error\n\nSession file: /s/run-0/session.jsonl", 5))
	if es := r.entries("error"); len(es) != 1 || es[0].count != 1 {
		t.Fatalf("%+v", es)
	}
	// detached, stopped, a background launch and a management answer are not failures
	for _, d := range []string{
		`{"mode":"single","results":[{"index":0,"agent":"a","exitCode":-2,"detached":true}]}`,
		`{"mode":"single","results":[{"index":0,"agent":"a","exitCode":1,"stopped":true}]}`,
		`{"mode":"single","asyncId":"z","results":[{"index":0,"agent":"a","exitCode":1}]}`,
		`{"mode":"management","results":[{"index":0,"agent":"a","exitCode":1,"error":"x"}]}`,
	} {
		r.send(end(d))
	}
	if len(r.entries("error")) != 1 {
		t.Fatalf("%+v", r.m.ntf.list)
	}
}

func TestFailuresInHistoryAreMarkedButNotAnnounced(t *testing.T) {
	m := subModel()
	b, _ := json.Marshal(map[string]any{"role": "custom", "customType": "subagent-notify", "display": true, "content": realFailureText(t), "timestamp": 7})
	m.Update(historyMsg{msgs: []json.RawMessage{b}})
	if len(m.ntf.list) != 0 {
		t.Fatalf("history announced: %+v", m.ntf.list)
	}
	if !strings.Contains(screen(m), "reviewer subagent failed") && !strings.Contains(screen(m), "Background task failed") {
		t.Fatalf("the row is missing:\n%s", screen(m))
	}
}

// ---- model errors ----

func assistantEnd(stop, errText string) PiEvent {
	b, _ := json.Marshal(map[string]any{"message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": stop, "errorMessage": errText, "provider": "anthropic", "model": "m"}})
	return ev("message_end", string(b))
}

func TestModelErrorFlow(t *testing.T) {
	const r429 = `429 {"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`
	cases := []struct {
		name   string
		events []PiEvent
		want   string // the entry's start, "" for none
		title  string // the desktop title at settle
	}{
		{"retried then ok", []PiEvent{assistantEnd("error", r429), ev("auto_retry_start", `{"attempt":1}`), assistantEnd("stop", ""), ev("auto_retry_end", `{"success":true}`), ev("agent_settled", `{}`)}, "", "creampi: done"},
		{"overflow recovered without retry events", []PiEvent{assistantEnd("error", "prompt is too long"), assistantEnd("stop", ""), ev("agent_settled", `{}`)}, "", "creampi: done"},
		{"retries ran out", []PiEvent{assistantEnd("error", r429), ev("auto_retry_start", `{}`), assistantEnd("error", r429), ev("auto_retry_end", `{"success":false,"finalError":"`+strings.ReplaceAll(r429, `"`, `\"`)+`"}`), ev("agent_settled", `{}`)}, "model error (rate limit) anthropic: 429 ", "creampi: stopped on an error"},
		{"aborted while waiting to retry", []PiEvent{assistantEnd("error", "529 overloaded"), ev("auto_retry_start", `{}`), ev("auto_retry_end", `{"success":false,"finalError":"aborted"}`), ev("agent_settled", `{"aborted":true}`)}, "", ""},
		{"no retry", []PiEvent{assistantEnd("error", "opencode-go API error (402): needs a plan"), ev("agent_settled", `{}`)}, "model error (quota/billing) anthropic: opencode-go API error (402)", "creampi: stopped on an error"},
		{"expired login", []PiEvent{assistantEnd("error", "OAuth refresh failed for anthropic: Anthropic token refresh request failed. invalid_grant: Refresh token expired"), ev("agent_settled", `{}`)}, "model error (auth) anthropic: OAuth refresh failed", "creampi: stopped on an error"},
		{"aborted message", []PiEvent{assistantEnd("aborted", "Operation aborted"), ev("agent_settled", `{}`)}, "", "creampi: done"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newFailRig()
			r.send(ev("agent_start", `{}`))
			for _, e := range c.events {
				r.send(e)
			}
			es := r.entries("error")
			if c.want == "" {
				if len(es) != 0 {
					t.Fatalf("announced %+v", es)
				}
			} else if len(es) != 1 || !strings.HasPrefix(es[0].text, c.want) {
				t.Fatalf("want %q, got %+v", c.want, es)
			}
			var titles []string
			for _, s := range r.sent {
				titles = append(titles, strings.SplitN(s, "|", 2)[0])
			}
			if c.title == "" && len(titles) != 0 || c.title != "" && (len(titles) != 1 || titles[0] != c.title) {
				t.Fatalf("desktop %v", r.sent)
			}
		})
	}
	// the auth entry says how to fix it
	r := newFailRig()
	r.send(assistantEnd("error", "OAuth refresh failed for anthropic: invalid_grant"))
	r.send(ev("agent_settled", `{}`))
	if es := r.entries("error"); len(es) != 1 || !strings.Contains(es[0].text, "log in again: /login") {
		t.Fatalf("%+v", es)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]string{
		`400 {"type":"error","error":{"details":{"error_code":"claude_code_version_too_old"}}}`:     "version too old",
		`429 {"type":"error","error":{"type":"rate_limit_error"}}`:                                  "rate limit",
		`429: {"error":"Too many requests"}`:                                                        "rate limit",
		`opencode-go API error (402): {"error":"payment required"}`:                                 "quota/billing",
		`Codex error: The usage limit has been reached`:                                             "quota/billing",
		`OAuth refresh failed for anthropic: Anthropic token refresh request failed. invalid_grant`: "auth",
		`OAuth refresh failed for openai-codex: OpenAI Codex token refresh failed (401): {}`:        "auth",
		`403 {"type":"error","error":{"type":"permission_error"}}`:                                  "auth",
		`OpenAI API error (503): {}`:                                                                "overloaded",
		`529 {"type":"error","error":{"type":"overloaded_error"}}`:                                  "overloaded",
		`Codex error: Our servers are currently overloaded. Please try again later.`:                "overloaded",
		`WebSocket closed 1006 Connection ended`:                                                    "other",
		`terminated`:                                                                                "other",
	}
	for text, want := range cases {
		if got, _ := classify(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	if p := errProvider("OAuth refresh failed for openai-codex: x", "anthropic"); p != "openai-codex" {
		t.Error(p)
	}
}

// ---- extension errors and secrets ----

func TestAnExtensionErrorIsAnnouncedOncePerSession(t *testing.T) {
	r := newFailRig()
	e := func(path string) PiEvent {
		return ev("extension_error", `{"extensionPath":"`+path+`","event":"tool_call","error":"bad tools value\nstack"}`)
	}
	r.send(e("/x/node_modules/pi-subagents/src/index.ts"))
	r.send(e("/x/node_modules/pi-subagents/src/index.ts"))
	r.send(e("/x/ext/other.ts"))
	ws := r.entries("warning")
	if len(ws) != 2 || ws[0].text != "extension pi-subagents failed (tool_call): bad tools value" || ws[1].count != 1 || !strings.Contains(ws[1].text, "other.ts") {
		t.Fatalf("%+v", ws)
	}
	if r.m.extErr["/x/ext/other.ts"] == "" {
		t.Fatal("no longer recorded for /problems")
	}
	r.send(switchedMsg{})
	r.send(e("/x/node_modules/pi-subagents/src/index.ts"))
	if ws := r.entries("warning"); len(ws) != 2 || ws[0].count != 2 && ws[1].count != 2 {
		t.Fatalf("a new session should warn again: %+v", ws)
	}
}

func TestExtName(t *testing.T) {
	m := subModel()
	for path, want := range map[string]string{
		"/x/pi-memory/index.ts":                    "pi-memory",
		"/x/node_modules/pi-lens/dist/index.js":    "pi-lens",
		"/home/u/.pi/agent/extensions/my-thing.ts": "my-thing.ts",
	} {
		if got := m.extName(path); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
}

func TestProfileFindingsReadTheProfile(t *testing.T) {
	agent := t.TempDir()
	auth := filepath.Join(agent, "npm", "node_modules", "pi-example-auth")
	if err := os.MkdirAll(auth, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(auth, "package.json"), []byte(`{"name":"pi-example-auth","version":"1.0.0"}`), 0o600)
	_ = os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{
		"packages": ["npm:pi-example-auth", "../../gone/pi-thing"],
		"subagents": {"defaultExtensions": ["/elsewhere/index.ts"]}
	}`), 0o600)
	fs, info := profileFindings(settings.Load(agent, t.TempDir()), false)
	var ids []string
	for _, f := range fs {
		ids = append(ids, f.ID)
	}
	if len(fs) != 2 || !strings.Contains(strings.Join(ids, " "), "pkg.missing.../../gone/pi-thing") || !strings.Contains(strings.Join(ids, " "), "subagents.login.pi-example-auth") {
		t.Fatalf("%v", ids)
	}
	if len(info) != 1 || !strings.Contains(info[0], "tracing is not installed") {
		t.Fatalf("%v", info)
	}
	if _, info := profileFindings(settings.Load(agent, t.TempDir()), true); len(info) != 0 {
		t.Fatalf("tracing reported on: %v", info)
	}
}
