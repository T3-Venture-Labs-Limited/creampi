package shelltool

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
)

type rig struct {
	t       *testing.T
	svc     *Service
	mgr     *shell.Manager
	mu      sync.Mutex
	notices []Notice
	opened  []string
}

func (r *rig) AgentOpened(id string) {
	r.mu.Lock()
	r.opened = append(r.opened, id)
	r.mu.Unlock()
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, mgr: shell.New(shell.Options{Grace: 400 * time.Millisecond})}
	t.Cleanup(r.mgr.Shutdown)
	r.svc = New(Config{
		Mgr: r.mgr, Cwd: func() string { return t.TempDir() }, UI: r,
		Agents: func() map[string]Agent {
			a := DefaultAgents()
			a["echoer"] = Agent{Command: "/bin/echo", Args: []string{"agent-says"}}
			return a
		},
		Notify: func(n Notice) { r.mu.Lock(); r.notices = append(r.notices, n); r.mu.Unlock() },
	})
	return r
}

func (r *rig) call(v any) Result {
	r.t.Helper()
	b, _ := json.Marshal(v)
	return r.svc.Call(b)
}

func (r *rig) noticeCount() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.notices) }

func (r *rig) waitNotice(n int) Notice {
	r.t.Helper()
	end := time.Now().Add(10 * time.Second)
	for r.noticeCount() < n {
		if time.Now().After(end) {
			r.t.Fatalf("no notice number %d", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.notices[n-1]
}

func (r *rig) sessionID(res Result) string {
	r.t.Helper()
	id, _ := res.Details["sessionId"].(string)
	if id == "" {
		r.t.Fatalf("no session id in %+v", res)
	}
	return id
}

func (r *rig) waitOutput(id, sub string) {
	r.t.Helper()
	end := time.Now().Add(10 * time.Second)
	for {
		res := r.call(map[string]any{"sessionId": id, "outputLines": 200})
		if strings.Contains(res.Content[0].Text, sub) {
			return
		}
		if time.Now().After(end) {
			r.t.Fatalf("%q never appeared: %s", sub, res.Content[0].Text)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestDispatchReturnsASessionIdAtOnceAndNotifiesWhenItEnds(t *testing.T) {
	r := newRig(t)
	t0 := time.Now()
	res := r.call(map[string]any{"mode": "dispatch", "command": "echo working; sleep 0.6; echo done-now; exit 4", "name": "job"})
	if res.IsError || time.Since(t0) > 500*time.Millisecond {
		t.Fatalf("dispatch should return at once: %v %+v", time.Since(t0), res)
	}
	id := r.sessionID(res)
	if res.Details["mode"] != "dispatch" || r.noticeCount() != 0 {
		t.Fatalf("%+v notices %d", res.Details, r.noticeCount())
	}
	n := r.waitNotice(1)
	if n.CustomType != TypeTransfer || n.SessionID != id {
		t.Fatalf("%+v", n)
	}
	for _, want := range []string{`"job"`, "exited with code 4", "done-now", "Last output:"} {
		if !strings.Contains(n.Text, want) {
			t.Errorf("notice lacks %q:\n%s", want, n.Text)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if r.noticeCount() != 1 {
		t.Fatalf("exactly one notice expected, got %d", r.noticeCount())
	}
}

func TestDispatchAutoClosesWhenQuietAndSaysSo(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "dispatch", "command": "echo started; sleep 60",
		"handsFree": map[string]any{"quietThreshold": 300, "gracePeriod": 300}})
	id := r.sessionID(res)
	n := r.waitNotice(1)
	if !strings.Contains(n.Text, "auto-close-quiet") || !strings.Contains(n.Text, "started") {
		t.Fatalf("%s", n.Text)
	}
	sess, _ := r.mgr.Get(id)
	<-sess.Done()
	if !sess.Killed() {
		t.Fatal("creampi should have ended it")
	}
}

func TestAutoExitCanBeSwitchedOff(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "dispatch", "command": "echo hi; sleep 3",
		"handsFree": map[string]any{"quietThreshold": 200, "gracePeriod": 200, "autoExitOnQuiet": false}})
	id := r.sessionID(res)
	time.Sleep(1200 * time.Millisecond)
	sess, _ := r.mgr.Get(id)
	if sess.State() == shell.Exited || r.noticeCount() != 0 {
		t.Fatal("must keep running when autoExitOnQuiet is false")
	}
}

func TestEveryUnsupportedOptionIsRejectedByNameAndStartsNothing(t *testing.T) {
	r := newRig(t)
	cases := []struct {
		args any
		name string
	}{
		{map[string]any{"command": "echo x", "semanticDecisions": true}, "semanticDecisions"},
		{map[string]any{"command": "echo x", "monitor": map[string]any{"strategy": "semantic"}}, "monitor.strategy"},
		{map[string]any{"mode": "monitor", "monitor": map[string]any{"strategy": "poll-diff"}}, "monitor.strategy"},
		{map[string]any{"mode": "monitor", "monitor": map[string]any{"semantic": map[string]any{"goal": "x"}}}, "monitor.semantic"},
		{map[string]any{"mode": "monitor", "monitor": map[string]any{"fileWatch": map[string]any{"path": "."}}}, "monitor.fileWatch"},
		{map[string]any{"mode": "monitor", "monitor": map[string]any{"detector": map[string]any{"detectorCommand": "x"}}}, "monitor.detector"},
		{map[string]any{"mode": "monitor", "command": "x", "monitor": map[string]any{"triggers": []any{map[string]any{"id": "a", "literal": "x", "threshold": map[string]any{"op": "gt"}}}}}, "monitor.triggers[0].threshold"},
		{map[string]any{"command": "echo x", "outputSelection": map[string]any{"enabled": true}}, "outputSelection"},
		{map[string]any{"sessionId": "a-b", "outputView": "raw"}, "outputView"},
		{map[string]any{"sessionId": "a-b", "sourceId": "s"}, "sourceId"},
		{map[string]any{"spawn": map[string]any{"agent": "pi", "mode": "fork"}}, "spawn.mode"},
		{map[string]any{"spawn": map[string]any{"agent": "pi", "worktree": true}}, "spawn.worktree"},
		{map[string]any{"command": "echo x", "totallyMadeUp": 1}, "totallyMadeUp"},
		{map[string]any{"command": "echo x", "handsFree": map[string]any{"nonsense": 1}}, "handsFree.nonsense"},
	}
	for _, c := range cases {
		res := r.call(c.args)
		msg := res.Content[0].Text
		if !res.IsError || !strings.Contains(msg, `"`+c.name+`"`) || !strings.Contains(msg, "Nothing was started") {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
	if len(r.mgr.List()) != 0 {
		t.Fatalf("a rejected call started a session: %+v", r.mgr.List())
	}
}

func TestReportingOnlyOptionsAreAcceptedAndIgnored(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "dispatch", "command": "echo ok",
		"handoffPreview": map[string]any{"enabled": true}, "handoffSnapshot": map[string]any{"lines": 5},
		"spawn": nil})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
}

func TestSpawnByAgentNameUsesTheTableAndThePromptIsTheLastArgument(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "dispatch", "spawn": map[string]any{"agent": "echoer", "prompt": "review the diff"}})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	id := r.sessionID(res)
	r.waitOutput(id, "agent-says review the diff")
	if info, _ := r.mgr.Get(id); info.Info().Command != "/bin/echo agent-says review the diff" {
		t.Fatalf("%q", info.Info().Command)
	}
	bad := r.call(map[string]any{"spawn": map[string]any{"agent": "nope"}})
	if !bad.IsError || !strings.Contains(bad.Content[0].Text, "known agents are") || !strings.Contains(bad.Content[0].Text, "claude") {
		t.Fatalf("%+v", bad)
	}
	both := r.call(map[string]any{"command": "x", "spawn": map[string]any{"agent": "pi"}})
	if !both.IsError {
		t.Fatal("command and spawn together must be refused")
	}
}

func TestDefaultAgentTable(t *testing.T) {
	d := DefaultAgents()
	for name, cmd := range map[string]string{"pi": "pi", "codex": "codex", "claude": "claude", "cursor": "cursor-agent"} {
		argv, err := ResolveAgent(d, name, "do it")
		if err != nil || argv[0] != cmd || argv[len(argv)-1] != "do it" {
			t.Errorf("%s: %v %v", name, argv, err)
		}
	}
	if argv, _ := ResolveAgent(d, "", ""); len(argv) != 1 || argv[0] != "pi" {
		t.Fatalf("the default agent is pi: %v", argv)
	}
}

func TestInteractiveIsTheDefaultModeAndOffersTheSessionToTheUser(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"command": "sleep 30", "reason": "log in"})
	id := r.sessionID(res)
	if res.Details["mode"] != "interactive" || !strings.Contains(res.Content[0].Text, "user now controls") {
		t.Fatalf("%+v", res)
	}
	r.mu.Lock()
	opened := append([]string(nil), r.opened...)
	r.mu.Unlock()
	if len(opened) != 1 || opened[0] != id {
		t.Fatalf("opened %v", opened)
	}
	// in the background nothing is opened
	bg := r.call(map[string]any{"command": "sleep 30", "background": true})
	r.mu.Lock()
	n := len(r.opened)
	r.mu.Unlock()
	if bg.IsError || n != 1 {
		t.Fatalf("background opened a view: %d", n)
	}
	// attach offers an existing session
	at := r.call(map[string]any{"attach": r.sessionID(bg)})
	r.mu.Lock()
	n = len(r.opened)
	r.mu.Unlock()
	if at.IsError || n != 2 {
		t.Fatalf("attach: %+v opened %d", at, n)
	}
	if bad := r.call(map[string]any{"attach": "no-such"}); !bad.IsError {
		t.Fatal("attach to an unknown session must fail")
	}
}

func TestInteractiveSessionEndNotifiesTheAgent(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"command": "echo bye; exit 0"})
	n := r.waitNotice(1)
	if !strings.Contains(n.Text, "bye") || !strings.Contains(n.Text, "exited with code 0") {
		t.Fatalf("%s", n.Text)
	}
}

func TestQueriesInputKillListAndDismiss(t *testing.T) {
	r := newRig(t)
	id := r.sessionID(r.call(map[string]any{"mode": "dispatch", "command": "cat -v", "name": "catty", "handsFree": map[string]any{"autoExitOnQuiet": false}}))
	time.Sleep(200 * time.Millisecond)
	res := r.call(map[string]any{"sessionId": id, "input": "hello", "submit": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, "hello") {
		t.Fatalf("%+v", res)
	}
	res = r.call(map[string]any{"sessionId": id, "inputKeys": []string{"up"}, "inputHex": []string{"0x09"}})
	if !strings.Contains(res.Content[0].Text, "^[[A") {
		t.Fatalf("%s", res.Content[0].Text)
	}
	if bad := r.call(map[string]any{"sessionId": id, "inputKeys": []string{"wat"}}); !bad.IsError {
		t.Fatal("an unknown key is an error")
	}
	// incremental twice
	r.call(map[string]any{"sessionId": id, "incremental": true})
	r.call(map[string]any{"sessionId": id, "input": "second", "submit": true})
	inc := r.call(map[string]any{"sessionId": id, "incremental": true})
	if strings.Contains(inc.Content[0].Text, "hello") || !strings.Contains(inc.Content[0].Text, "second") {
		t.Fatalf("incremental: %s", inc.Content[0].Text)
	}
	lst := r.call(map[string]any{"listBackground": true})
	if !strings.Contains(lst.Content[0].Text, "catty") || !strings.Contains(lst.Content[0].Text, id) {
		t.Fatalf("%s", lst.Content[0].Text)
	}
	// kill: the agent ended it, so there is no exit notice
	k := r.call(map[string]any{"sessionId": id, "kill": true})
	if k.IsError || !strings.Contains(k.Content[0].Text, "Ended session") || !strings.Contains(k.Content[0].Text, "exited") {
		t.Fatalf("%+v", k)
	}
	time.Sleep(400 * time.Millisecond)
	if r.noticeCount() != 0 {
		t.Fatalf("an agent kill must not notify the agent: %d", r.noticeCount())
	}
	d := r.call(map[string]any{"dismissBackground": id})
	if d.IsError || len(r.mgr.List()) != 0 {
		t.Fatalf("%+v %v", d, r.mgr.List())
	}
	if bad := r.call(map[string]any{"sessionId": id}); !bad.IsError {
		t.Fatal("a dismissed session is gone")
	}
	// dismiss everything
	r.call(map[string]any{"mode": "dispatch", "command": "sleep 20"})
	r.call(map[string]any{"mode": "dispatch", "command": "sleep 20"})
	if all := r.call(map[string]any{"dismissBackground": true}); !strings.Contains(all.Content[0].Text, "Dismissed 2") {
		t.Fatalf("%+v", all)
	}
}

func TestTimeoutEndsTheSessionAndSaysSo(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "dispatch", "command": "echo up; sleep 60", "timeout": 500, "handsFree": map[string]any{"autoExitOnQuiet": false}})
	n := r.waitNotice(1)
	if !strings.Contains(n.Text, "timeout") {
		t.Fatalf("%s", n.Text)
	}
}

func TestBadFolderAndNoCommandAreErrors(t *testing.T) {
	r := newRig(t)
	if res := r.call(map[string]any{"command": "ls", "cwd": "/definitely/not/here"}); !res.IsError {
		t.Fatal("bad folder")
	}
	if res := r.call(map[string]any{"mode": "dispatch"}); !res.IsError {
		t.Fatal("nothing to run")
	}
	if res := r.call(map[string]any{"mode": "weird", "command": "ls"}); !res.IsError {
		t.Fatal("bad mode")
	}
	if len(r.mgr.List()) != 0 {
		t.Fatal("nothing should have started")
	}
}

func TestNotifierKeepsOrderAndHoldsNoticesWhileTheBridgeIsAway(t *testing.T) {
	var mu sync.Mutex
	away := true
	var got []string
	n := NewNotifier(func(x Notice) bool {
		mu.Lock()
		defer mu.Unlock()
		if away {
			return true
		}
		got = append(got, x.Text)
		return false
	})
	defer n.Close()
	n.Post(Notice{Text: "one"})
	n.Post(Notice{Text: "two"})
	time.Sleep(150 * time.Millisecond)
	if n.Pending() != 2 {
		t.Fatalf("pending %d", n.Pending())
	}
	mu.Lock()
	away = false
	mu.Unlock()
	n.Flush() // the bridge said hello
	end := time.Now().Add(3 * time.Second)
	for n.Pending() > 0 && time.Now().Before(end) {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("%v", got)
	}
}
