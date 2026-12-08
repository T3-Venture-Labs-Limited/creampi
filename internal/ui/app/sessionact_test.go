package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func TestResumeForkCloneRenameAndCancel(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_fork_messages" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[{"entryId":"e3","text":"third prompt"}]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)
	m.sessions = []pi.Summary{{File: "a.jsonl", Name: "auth"}}
	m.openSessions(m.sessions, nil)
	pressRun(m, "enter")
	if len(be.switches) != 1 || be.switches[0] != "a.jsonl" {
		t.Fatalf("switch %v", be.switches)
	}

	run(m, m.loadForks())
	if !strings.Contains(screen(m), "third prompt") {
		t.Fatalf("fork list:\n%s", screen(m))
	}
	pressRun(m, "enter")
	if len(be.forks) != 1 || be.forks[0] != "e3" || m.ed.Value() != "forked text" {
		t.Fatalf("forks %v editor %q", be.forks, m.ed.Value())
	}

	run(m, m.doClone())
	if be.clones != 1 {
		t.Fatal("clone not called")
	}
	run(m, m.doRename("auth refactor"))
	if len(be.renames) != 1 || be.renames[0] != "auth refactor" || m.sessionName != "auth refactor" {
		t.Fatalf("rename %v name %q", be.renames, m.sessionName)
	}

	be.switchErr = errors.New("an extension cancelled the change")
	run(m, m.doNew())
	if be.news != 1 || !strings.Contains(m.toast, "cancelled") {
		t.Fatalf("news %d toast %q", be.news, m.toast)
	}
}
