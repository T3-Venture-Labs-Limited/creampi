package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/title"
)

// titleRig is a model with a session file, a state folder and a fake title model.
type titleRig struct {
	m    *Model
	be   *fakeBackend
	made []string // "kind:text" for each title asked for
	name string   // what the fake model answers ("" = fail)
	opts []title.Options
}

func newTitleRig(t *testing.T) *titleRig {
	t.Helper()
	r := &titleRig{be: &fakeBackend{file: "/sessions/a.jsonl"}, name: "Fix the login redirect"}
	r.m = newModel(r.be)
	r.m.stateDir = t.TempDir()
	r.m.piPath = "/usr/bin/pi"
	r.m.modelRef = "xai/grok-4.7"
	r.m.titles.gen = func(_ context.Context, o title.Options, k title.Kind, text string) (string, error) {
		r.made = append(r.made, map[title.Kind]string{title.FirstPrompt: "first", title.Compaction: "compaction"}[k]+":"+text)
		r.opts = append(r.opts, o)
		if r.name == "" {
			return "", title.ErrNoTitle
		}
		return r.name, nil
	}
	return r
}

func (r *titleRig) renames() []string {
	r.be.mu.Lock()
	defer r.be.mu.Unlock()
	return append([]string(nil), r.be.renames...)
}

func TestTheFirstPromptNamesTheSessionAtOnceAndAModelTitleReplacesIt(t *testing.T) {
	r := newTitleRig(t)
	submitLine(r.m, "fix the login page redirect. It loops forever on CI")
	got := r.renames()
	if len(got) < 2 || got[0] != "Fix the login page redirect" {
		t.Fatalf("renames %v: the cleaned prompt first, at once", got)
	}
	if got[len(got)-1] != "Fix the login redirect" || r.m.sessionName != "Fix the login redirect" {
		t.Errorf("renames %v, name %q: the model's title replaces it", got, r.m.sessionName)
	}
	if len(r.made) != 1 || !strings.HasPrefix(r.made[0], "first:fix the login page redirect") {
		t.Errorf("made %v", r.made)
	}
	if r.opts[0].Model != "xai/grok-4.7" || r.opts[0].PiPath != "/usr/bin/pi" {
		t.Errorf("the session's own model writes the title: %+v", r.opts[0])
	}
	for _, n := range got {
		if ansi.StringWidth(n) > title.MaxLen {
			t.Errorf("%q does not fit a list row", n)
		}
	}
}

func TestAFailedModelLeavesTheCleanedPromptAsTheName(t *testing.T) {
	r := newTitleRig(t)
	r.name = ""
	submitLine(r.m, "add a scrollbar to the chat window")
	if got := r.renames(); len(got) != 1 || got[0] != "Add a scrollbar to the chat" {
		t.Errorf("renames %v", got)
	}
}

func TestOnlyTheFirstPromptOfASessionIsTitled(t *testing.T) {
	r := newTitleRig(t)
	submitLine(r.m, "first request")
	r.m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"first request"}]}}`))
	n := len(r.renames())
	submitLine(r.m, "and a second one")
	if len(r.renames()) != n || len(r.made) != 1 {
		t.Errorf("renames %v made %v: a second prompt leaves the name alone", r.renames(), r.made)
	}
}

func TestACommandAndAnEmptyPromptAreNotTitled(t *testing.T) {
	r := newTitleRig(t)
	submitLine(r.m, "/diff")
	submitLine(r.m, "   ")
	if len(r.renames()) != 0 || len(r.made) != 0 {
		t.Errorf("renames %v made %v", r.renames(), r.made)
	}
}

func TestANameYouTypedIsNeverReplaced(t *testing.T) {
	r := newTitleRig(t)
	r.m.sessionName = "My own name"
	submitLine(r.m, "fix the login page")
	if len(r.renames()) != 0 || len(r.made) != 0 {
		t.Fatalf("the first prompt must not rename a named session: %v %v", r.renames(), r.made)
	}
	// a compaction does not either
	r.m.Update(ev("compaction_end", `{"result":{"summary":"The user fixed the login.","tokensBefore":9000,"estimatedTokensAfter":900}}`))
	if len(r.renames()) != 0 || len(r.made) != 0 {
		t.Errorf("a compaction renamed it: %v %v", r.renames(), r.made)
	}
}

func TestEveryCompactionTitlesTheSessionFromItsSummaryAndKeepsTheOldNameIfTheModelFails(t *testing.T) {
	r := newTitleRig(t)
	submitLine(r.m, "fix the login page")
	r.m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"fix the login page"}]}}`))
	r.name = "Login fixed, now the signup form"
	_, cmd := r.m.Update(ev("compaction_end", `{"result":{"summary":"The login page now redirects correctly. Next: the signup form.","tokensBefore":9000,"estimatedTokensAfter":900}}`))
	run(r.m, cmd)
	if r.m.sessionName != "Login fixed, now the signup form" {
		t.Fatalf("name %q after a compaction", r.m.sessionName)
	}
	if last := r.made[len(r.made)-1]; !strings.HasPrefix(last, "compaction:The login page now redirects") {
		t.Errorf("made %v: the summary is what the title is made from", r.made)
	}
	before := r.m.sessionName
	r.name = ""
	_, cmd = r.m.Update(ev("compaction_end", `{"result":{"summary":"More work happened.","tokensBefore":9000,"estimatedTokensAfter":900}}`))
	run(r.m, cmd)
	if r.m.sessionName != before {
		t.Errorf("a failed title must keep the name: %q", r.m.sessionName)
	}
}

func TestACompactionThatFailedDoesNotRename(t *testing.T) {
	r := newTitleRig(t)
	_, cmd := r.m.Update(ev("compaction_end", `{"aborted":true,"errorMessage":"nope"}`))
	run(r.m, cmd)
	if len(r.made) != 0 || len(r.renames()) != 0 {
		t.Errorf("%v %v", r.made, r.renames())
	}
}

func TestATitleForAnotherSessionIsDropped(t *testing.T) {
	r := newTitleRig(t)
	r.m.sessionName = ""
	r.m.Update(titleMsg{file: "/sessions/other.jsonl", name: "Stale title"})
	if len(r.renames()) != 0 || r.m.sessionName != "" {
		t.Errorf("a late title for a session that is no longer open renamed this one: %v %q", r.renames(), r.m.sessionName)
	}
}

func TestWhatCreampiNamedIsRememberedSoALaterCompactionMayRenameItAfterARestart(t *testing.T) {
	r := newTitleRig(t)
	submitLine(r.m, "fix the login page")
	data, err := os.ReadFile(filepath.Join(r.m.stateDir, "session-titles.json"))
	if err != nil || !strings.Contains(string(data), "/sessions/a.jsonl") || !strings.Contains(string(data), "Fix the login redirect") {
		t.Fatalf("store %q %v", data, err)
	}
	if fi, _ := os.Stat(filepath.Join(r.m.stateDir, "session-titles.json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("the store is %v: it names sessions, so it is private", fi.Mode().Perm())
	}
	// a new run of creampi: it has the name from Pi, and the store from the state folder
	r2 := newTitleRig(t)
	r2.m.stateDir = r.m.stateDir
	r2.m.sessionName = "Fix the login redirect"
	r2.name = "Signup form next"
	_, cmd := r2.m.Update(ev("compaction_end", `{"result":{"summary":"Done with login.","tokensBefore":9000,"estimatedTokensAfter":900}}`))
	run(r2.m, cmd)
	if r2.m.sessionName != "Signup form next" {
		t.Errorf("name %q: a name creampi gave may be replaced after a restart", r2.m.sessionName)
	}
	// but a name you changed since is yours
	r3 := newTitleRig(t)
	r3.m.stateDir = r.m.stateDir
	r3.m.sessionName = "Renamed by hand"
	_, cmd = r3.m.Update(ev("compaction_end", `{"result":{"summary":"x","tokensBefore":1,"estimatedTokensAfter":1}}`))
	run(r3.m, cmd)
	if r3.m.sessionName != "Renamed by hand" || len(r3.made) != 0 {
		t.Errorf("name %q", r3.m.sessionName)
	}
}

func TestTitlesCanBeTurnedOffAndPointedAtAnotherModel(t *testing.T) {
	r := newTitleRig(t)
	r.m.titleCfg.Off = true
	submitLine(r.m, "fix the login page")
	if len(r.renames()) != 0 || len(r.made) != 0 {
		t.Errorf("off means off: %v %v", r.renames(), r.made)
	}
	r2 := newTitleRig(t)
	r2.m.titleCfg.Model = "opencode-go/deepseek-v4.1-flash"
	submitLine(r2.m, "fix the login page")
	if len(r2.opts) != 1 || r2.opts[0].Model != "opencode-go/deepseek-v4.1-flash" {
		t.Errorf("opts %+v", r2.opts)
	}
}

func TestAFailedRenameDoesNotLeaveAFalseName(t *testing.T) {
	r := newTitleRig(t)
	r.name = ""
	r.m.Update(titleSetMsg{file: "/sessions/a.jsonl", name: "Gone", err: context.Canceled})
	r.m.sessionName = "Gone"
	r.m.Update(titleSetMsg{file: "/sessions/a.jsonl", name: "Gone", err: context.Canceled})
	if r.m.sessionName != "" {
		t.Errorf("name %q", r.m.sessionName)
	}
}

func TestTitlesAskTheRunningPiAndKeepTheProfilesAgentFolderForTheFallback(t *testing.T) {
	r := newTitleRig(t)
	agent := t.TempDir()
	r.m.agentDir = agent
	var got bridge.ModelCall
	r.be.complete = func(_ context.Context, call bridge.ModelCall, _ func(string)) (string, error) {
		got = call
		return "Wallet research", nil
	}
	submitLine(r.m, "research the wallet")
	o := r.opts[0]
	if o.Ask == nil {
		t.Fatal("titles must ask the running Pi")
	}
	if text, err := o.Ask(context.Background(), "extfake/ext-1", "PROMPT"); err != nil || text != "Wallet research" {
		t.Fatalf("%q %v", text, err)
	}
	if got.Model != "extfake/ext-1" || got.Tools || len(got.Messages) != 1 || got.Messages[0].Text != "PROMPT" {
		t.Fatalf("call %+v", got)
	}
	if !strings.Contains(strings.Join(o.Env, "\n"), "PI_CODING_AGENT_DIR="+agent) {
		t.Error("the fallback must use this profile's sign-ins")
	}
	r.be.complete = nil // no companion: the title code starts a side Pi instead
	if _, err := o.Ask(context.Background(), "", "PROMPT"); !errors.Is(err, title.ErrAskUnavailable) {
		t.Fatalf("%v", err)
	}
}
