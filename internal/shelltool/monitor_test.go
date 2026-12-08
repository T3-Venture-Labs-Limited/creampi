package shelltool

import (
	"strings"
	"testing"
	"time"
)

func trig(id, lit, re string, cd int) map[string]any {
	t := map[string]any{"id": id}
	if lit != "" {
		t["literal"] = lit
	}
	if re != "" {
		t["regex"] = re
	}
	if cd > 0 {
		t["cooldownMs"] = cd
	}
	return t
}

func mon(triggers ...map[string]any) map[string]any {
	return map[string]any{"strategy": "stream", "triggers": triggers}
}

func (r *rig) noticesOf(kind string) []Notice {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Notice
	for _, n := range r.notices {
		if n.CustomType == kind {
			out = append(out, n)
		}
	}
	return out
}

func (r *rig) waitKind(kind string, n int) []Notice {
	r.t.Helper()
	end := time.Now().Add(10 * time.Second)
	for {
		if got := r.noticesOf(kind); len(got) >= n {
			return got
		}
		if time.Now().After(end) {
			r.t.Fatalf("waiting for %d %s notice(s); all: %+v", n, kind, r.notices)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMonitorNotifiesOnceOnAMatchAndNotForRepeatsInsideTheCooldown(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "monitor", "name": "dev",
		"command": "echo booting; sleep 0.4; echo 'server ready on 3000'; sleep 0.3; echo 'server ready on 3000'; sleep 0.3; echo 'ready again'; sleep 5",
		"monitor": mon(trig("up", "ready", "", 5000))})
	if res.IsError || res.Details["monitor"] != true {
		t.Fatalf("%+v", res)
	}
	evs := r.waitKind(TypeMonitorEvent, 1)
	time.Sleep(1500 * time.Millisecond) // the repeats come and go
	evs = r.noticesOf(TypeMonitorEvent)
	if len(evs) != 1 {
		t.Fatalf("one event expected, got %d: %+v", len(evs), evs)
	}
	if !strings.Contains(evs[0].Text, "server ready on 3000") || !strings.Contains(evs[0].Text, `trigger "up"`) {
		t.Fatalf("%s", evs[0].Text)
	}
	// the history has it
	id := r.sessionID(res)
	h := r.call(map[string]any{"monitorEvents": true, "sessionId": id})
	if !strings.Contains(h.Content[0].Text, "#1") || !strings.Contains(h.Content[0].Text, "[up]") {
		t.Fatalf("%s", h.Content[0].Text)
	}
	st := r.call(map[string]any{"monitorStatus": true, "monitorSessionId": id})
	if st.Details["state"] != "active" || st.Details["events"] != 1 {
		t.Fatalf("%+v", st.Details)
	}
	// an ordinary session read still works on the monitored session
	r.waitOutput(id, "ready again")
}

func TestMonitorRegexFlagsAndLiteralTriggersAndDedupe(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "monitor",
		"command": "echo ERROR one; echo ERROR one; echo error two; echo Warn x; sleep 3",
		"monitor": map[string]any{"triggers": []any{trig("err", "", "/^error/i", 0), trig("warn", "Warn", "", 0)}}})
	id := r.sessionID(res)
	r.waitKind(TypeMonitorEvent, 3)
	time.Sleep(300 * time.Millisecond)
	evs := r.noticesOf(TypeMonitorEvent)
	if len(evs) != 3 { // "ERROR one" once (the exact repeat is dropped), "error two", "Warn x"
		t.Fatalf("%d events: %+v", len(evs), evs)
	}
	h := r.call(map[string]any{"monitorEvents": true, "sessionId": id, "monitorTriggerId": "warn"})
	if !strings.Contains(h.Content[0].Text, "Warn x") || strings.Contains(h.Content[0].Text, "error") {
		t.Fatalf("filter by trigger: %s", h.Content[0].Text)
	}
	since := r.call(map[string]any{"monitorEvents": true, "sessionId": id, "monitorSinceEventId": 2})
	if strings.Contains(since.Content[0].Text, "#1") || strings.Contains(since.Content[0].Text, "#2") || !strings.Contains(since.Content[0].Text, "#3") {
		t.Fatalf("since: %s", since.Content[0].Text)
	}
	limited := r.call(map[string]any{"monitorEvents": true, "sessionId": id, "monitorEventLimit": 1})
	if strings.Count(limited.Content[0].Text, "#") != 1 || !strings.Contains(limited.Content[0].Text, "#3") {
		t.Fatalf("limit gives the newest: %s", limited.Content[0].Text)
	}
	skipped := r.call(map[string]any{"monitorEvents": true, "sessionId": id, "monitorEventOffset": 2})
	if strings.Count(skipped.Content[0].Text, "#") != 1 || !strings.Contains(skipped.Content[0].Text, "#1") {
		t.Fatalf("offset: %s", skipped.Content[0].Text)
	}
}

func TestMonitorDedupeCanBeSwitchedOff(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "monitor", "command": "echo same; echo same; echo same; sleep 3",
		"monitor": map[string]any{"triggers": []any{trig("s", "same", "", 0)}, "throttle": map[string]any{"dedupeExactLine": false}}})
	r.waitKind(TypeMonitorEvent, 3)
}

func TestMonitorStopAfterFirstEventAndMaxEventsStopTheMonitorNotTheSession(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "monitor", "command": "echo hit; sleep 0.3; echo hit2; sleep 3",
		"monitor": map[string]any{"triggers": []any{trig("h", "hit", "", 0)}, "persistence": map[string]any{"stopAfterFirstEvent": true}}})
	id := r.sessionID(res)
	r.waitKind(TypeMonitorLifecycle, 1)
	time.Sleep(600 * time.Millisecond)
	if len(r.noticesOf(TypeMonitorEvent)) != 1 {
		t.Fatalf("only the first event: %+v", r.noticesOf(TypeMonitorEvent))
	}
	life := r.noticesOf(TypeMonitorLifecycle)[0]
	if !strings.Contains(life.Text, "stopAfterFirstEvent") || !strings.Contains(life.Text, "keeps running") {
		t.Fatalf("%s", life.Text)
	}
	st := r.call(map[string]any{"monitorStatus": true, "sessionId": id})
	if st.Details["state"] != "stopped" || st.Details["sessionState"] == "exited" {
		t.Fatalf("%+v", st.Details)
	}
	// max events
	r2 := newRig(t)
	r2.call(map[string]any{"mode": "monitor", "command": "echo a1; echo a2; echo a3; echo a4; sleep 3",
		"monitor": map[string]any{"triggers": []any{trig("a", "a", "", 0)}, "persistence": map[string]any{"maxEvents": 2}}})
	r2.waitKind(TypeMonitorLifecycle, 1)
	time.Sleep(300 * time.Millisecond)
	if n := len(r2.noticesOf(TypeMonitorEvent)); n != 2 {
		t.Fatalf("maxEvents 2, got %d events", n)
	}
	if !strings.Contains(r2.noticesOf(TypeMonitorLifecycle)[0].Text, "maxEvents") {
		t.Fatalf("%s", r2.noticesOf(TypeMonitorLifecycle)[0].Text)
	}
}

func TestMonitorReportsTheEndOfTheSessionAndEndedByAgentIsSilent(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "monitor", "command": "echo hello; exit 3", "monitor": mon(trig("x", "never-matches", "", 0))})
	life := r.waitKind(TypeMonitorLifecycle, 1)[0]
	if !strings.Contains(life.Text, "exit code 3") || !strings.Contains(life.Text, "0 events") || !strings.Contains(life.Text, "hello") {
		t.Fatalf("%s", life.Text)
	}
	r2 := newRig(t)
	id := r2.sessionID(r2.call(map[string]any{"mode": "monitor", "command": "sleep 30", "monitor": mon(trig("x", "z", "", 0))}))
	r2.call(map[string]any{"sessionId": id, "kill": true})
	time.Sleep(500 * time.Millisecond)
	if r2.noticeCount() != 0 {
		t.Fatalf("killing the session yourself is not news: %+v", r2.notices)
	}
}

func TestMonitorConfigProblemsAreReportedBeforeAnythingStarts(t *testing.T) {
	r := newRig(t)
	cases := map[string]map[string]any{
		"no triggers":      {"mode": "monitor", "command": "ls"},
		"no matcher":       {"mode": "monitor", "command": "ls", "monitor": mon(trig("a", "", "", 0))},
		"both matchers":    {"mode": "monitor", "command": "ls", "monitor": mon(trig("a", "x", "y", 0))},
		"duplicate id":     {"mode": "monitor", "command": "ls", "monitor": mon(trig("a", "x", "", 0), trig("a", "y", "", 0))},
		"empty id":         {"mode": "monitor", "command": "ls", "monitor": mon(trig("", "x", "", 0))},
		"bad regex":        {"mode": "monitor", "command": "ls", "monitor": mon(trig("a", "", "([", 0))},
		"bad regex flag":   {"mode": "monitor", "command": "ls", "monitor": mon(trig("a", "", "/x/q", 0))},
		"monitor w/o mode": {"command": "ls", "monitor": mon(trig("a", "x", "", 0))},
	}
	for name, args := range cases {
		res := r.call(args)
		if !res.IsError {
			t.Errorf("%s: should be an error", name)
		}
	}
	if len(r.mgr.List()) != 0 {
		t.Fatalf("nothing should have started: %+v", r.mgr.List())
	}
	if res := r.call(map[string]any{"monitorStatus": true, "sessionId": "nope-nope"}); !res.IsError {
		t.Fatal("no such monitor")
	}
}

func TestMonitorSeesAPromptThatNeverEndsInANewline(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "monitor", "command": "printf 'Password: '; sleep 5", "monitor": mon(trig("pw", "Password:", "", 0))})
	ev := r.waitKind(TypeMonitorEvent, 1)[0]
	if !strings.Contains(ev.Text, "Password:") {
		t.Fatalf("%s", ev.Text)
	}
}

func TestParseRegexForms(t *testing.T) {
	re, err := parseRegex("/ready (\\d+)/i")
	if err != nil || !re.MatchString("READY 3000") {
		t.Fatalf("%v", err)
	}
	re, _ = parseRegex("plain.*text")
	if !re.MatchString("a plain big text") {
		t.Fatal("plain pattern")
	}
	re, _ = parseRegex("a/b")
	if !re.MatchString("xa/by") {
		t.Fatal("a pattern containing a slash is not mistaken for /x/ form")
	}
}

// ---- hands-free ------------------------------------------------------------

func TestHandsFreeSendsAnUpdateWhenTheSessionGoesQuietWithinTheCharBudget(t *testing.T) {
	r := newRig(t)
	res := r.call(map[string]any{"mode": "hands-free", "name": "hf",
		"command":   "echo phase-one; sleep 1.2; echo phase-two; sleep 5",
		"handsFree": map[string]any{"quietThreshold": 400, "updateInterval": 60000, "updateMaxChars": 100}})
	if res.IsError || res.Details["mode"] != "hands-free" {
		t.Fatalf("%+v", res)
	}
	ups := r.waitKind(TypeUpdate, 2)
	if !strings.Contains(ups[0].Text, "phase-one") || strings.Contains(ups[0].Text, "phase-two") {
		t.Fatalf("first update: %s", ups[0].Text)
	}
	if !strings.Contains(ups[1].Text, "phase-two") || strings.Contains(ups[1].Text, "phase-one") {
		t.Fatalf("the second update has only the new output: %s", ups[1].Text)
	}
	time.Sleep(900 * time.Millisecond)
	if n := len(r.noticesOf(TypeUpdate)); n != 2 {
		t.Fatalf("no update without new output, got %d", n)
	}
}

func TestHandsFreeUpdateIsCutToTheLimitAndTheTotalBudgetRunsOut(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "hands-free",
		"command":   "echo " + strings.Repeat("a", 200) + "; sleep 0.9; echo " + strings.Repeat("b", 200) + "; sleep 0.9; echo third-chunk; sleep 5",
		"handsFree": map[string]any{"quietThreshold": 300, "updateMaxChars": 50, "maxTotalChars": 60}})
	ups := r.waitKind(TypeUpdate, 3)
	first := ups[0].Text[strings.Index(ups[0].Text, "\n")+1:]
	if len(first) > 50+len("…")+2 || !strings.HasSuffix(first, "a") {
		t.Fatalf("update 1 not cut to the tail: %q", first)
	}
	if strings.Contains(ups[2].Text, "third-chunk") || !strings.Contains(ups[2].Text, "budget used up") {
		t.Fatalf("budget exhausted should carry no content: %s", ups[2].Text)
	}
}

func TestHandsFreeIntervalModeSendsOnTheScheduleOnly(t *testing.T) {
	r := newRig(t)
	r.call(map[string]any{"mode": "hands-free",
		"command":   "i=0; while true; do echo tick-$i; i=$((i+1)); sleep 0.15; done",
		"handsFree": map[string]any{"updateMode": "interval", "updateInterval": 700, "quietThreshold": 100}})
	r.waitKind(TypeUpdate, 2)
	if !strings.Contains(r.noticesOf(TypeUpdate)[0].Text, "update interval passed") {
		t.Fatalf("%s", r.noticesOf(TypeUpdate)[0].Text)
	}
}

func TestHandsFreeSessionStillNotifiesWhenItEndsAndSettingsCanBeChanged(t *testing.T) {
	r := newRig(t)
	id := r.sessionID(r.call(map[string]any{"mode": "hands-free", "command": "echo working; sleep 1; echo fin; exit 0",
		"handsFree": map[string]any{"quietThreshold": 60000}}))
	if res := r.call(map[string]any{"sessionId": id, "settings": map[string]any{"quietThreshold": 200, "updateInterval": 5000}}); res.IsError {
		t.Fatalf("%+v", res)
	}
	end := r.waitKind(TypeTransfer, 1)[0]
	if !strings.Contains(end.Text, "exited with code 0") || !strings.Contains(end.Text, "fin") {
		t.Fatalf("%s", end.Text)
	}
}

func TestLineSplitterHandlesCRLFAndRewrittenLines(t *testing.T) {
	var l lineSplitter
	got := l.push([]byte("one\r\ntwo\r\nprogress 10%\rprogress 50%\rprogress 100%\r\nthr"))
	want := []string{"one", "two", "progress 100%"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q want %q", i, got[i], want[i])
		}
	}
	if more := l.push([]byte("ee\n")); len(more) != 1 || more[0] != "three" {
		t.Fatalf("%q", more)
	}
	if p, ok := l.flushPartial(); ok {
		t.Fatalf("nothing should be pending: %q", p)
	}
	l.push([]byte("Password: "))
	if p, ok := l.flushPartial(); !ok || p != "Password: " {
		t.Fatalf("%q %v", p, ok)
	}
}
