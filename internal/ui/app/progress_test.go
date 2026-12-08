package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

func TestTheTerminalsProgressSaysWorkingWaitingAndStopped(t *testing.T) {
	m := newModel(&fakeBackend{})
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	if m.View().ProgressBar != nil {
		t.Fatal("off by default: a terminal that does not know the sequence may show a notification")
	}
	m.termProgress = true
	if pb := m.View().ProgressBar; pb != nil {
		t.Fatalf("an idle session shows %+v", pb)
	}
	m.Update(ev("agent_start", `{}`))
	if pb := m.View().ProgressBar; pb == nil || pb.State != tea.ProgressBarIndeterminate {
		t.Fatalf("a running turn shows %+v", pb)
	}
	m.Update(ev("agent_settled", `{}`))
	if pb := m.View().ProgressBar; pb != nil {
		t.Fatalf("a finished turn still shows %+v", pb)
	}
	// a background subagent is work too, and one that needs the user is a warning
	m.Update(widgetEv(runJSON("a", "running", "")))
	if pb := m.View().ProgressBar; pb == nil || pb.State != tea.ProgressBarIndeterminate {
		t.Fatalf("a background subagent shows %+v", pb)
	}
	m.Update(widgetEv(runJSON("a", "running", `,"activity":{"state":"needs_attention"}`)))
	if pb := m.View().ProgressBar; pb == nil || pb.State != tea.ProgressBarWarning {
		t.Fatalf("a subagent that needs the user shows %+v", pb)
	}
	m.Update(widgetEv(runJSON("a", "complete", "")))
	if pb := m.View().ProgressBar; pb != nil {
		t.Fatalf("nothing going shows %+v", pb)
	}
	m.crash = &CrashInfo{}
	if pb := m.View().ProgressBar; pb == nil || pb.State != tea.ProgressBarError {
		t.Fatalf("Pi exited shows %+v", pb)
	}
}

func TestTheProgressStateIsSaidAgainBeforeTheTerminalForgetsIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	m.termProgress = true
	var waits []time.Duration
	m.after = func(d time.Duration, f func() tea.Msg) tea.Cmd {
		if _, ok := f().(progressTickMsg); ok {
			waits = append(waits, d)
		}
		return nil
	}
	m.Update(tea.FocusMsg{})
	if len(waits) != 0 {
		t.Fatal("an idle session keeps a timer going")
	}
	m.crash = &CrashInfo{} // nothing on the screen changes from here on
	m.Update(tea.FocusMsg{})
	m.Update(tea.FocusMsg{})
	if len(waits) != 1 || waits[0] != progressKeepAlive || progressKeepAlive >= 15*time.Second {
		t.Fatalf("keep-alive timers: %v", waits)
	}
	first := *m.View().ProgressBar
	now = now.Add(progressKeepAlive)
	m.Update(progressTickMsg{})
	if second := *m.View().ProgressBar; second == first || second.State != first.State {
		t.Fatalf("the state must be written again, which needs another value: %+v then %+v", first, second)
	}
	if len(waits) != 2 {
		t.Fatalf("the tick did not ask for the next one: %v", waits)
	}
}

func TestProgressIsOnOnlyWhereTheTerminalDrawsItUnlessTheFileSays(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	var f config.File
	for name, tc := range map[string]struct {
		env  map[string]string
		want bool
	}{
		"ghostty":          {map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		"ghostty by TERM":  {map[string]string{"TERM": "xterm-ghostty"}, true},
		"wezterm":          {map[string]string{"TERM_PROGRAM": "WezTerm"}, true},
		"windows terminal": {map[string]string{"WT_SESSION": "x"}, true},
		"tmux in ghostty":  {map[string]string{"TERM_PROGRAM": "ghostty", "TMUX": "/tmp/tmux-1/default,1,0"}, false},
		"kitty":            {map[string]string{"TERM": "xterm-kitty"}, false},
		"unknown":          {nil, false},
	} {
		if got := f.ProgressOn(env(tc.env)); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	on, off := true, false
	if !(config.File{TerminalProgress: &on}).ProgressOn(env(nil)) || (config.File{TerminalProgress: &off}).ProgressOn(env(map[string]string{"TERM_PROGRAM": "ghostty"})) {
		t.Fatal("the file's choice must win")
	}
}
