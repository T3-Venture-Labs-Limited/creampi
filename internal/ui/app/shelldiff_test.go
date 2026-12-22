package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/snapshot"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

func snapRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sh(t, dir, "git init -q -b main && echo one > a.txt && echo one > b.txt && git add . && git -c user.name=a -c user.email=a@example.com commit -qm init")
	return dir
}

func sh(t *testing.T, dir, script string) {
	t.Helper()
	c := exec.Command("sh", "-ec", script)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
}

// pump delivers an event and runs the commands it gives, one level deep.
func pump(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	run(m, cmd)
}

func TestTheDiffOfAShellCommandShowsInTheChat(t *testing.T) {
	dir, other := snapRepo(t), snapRepo(t)
	m := newModel(&fakeBackend{})
	m.SetCwd(dir)
	m.SetSnapshots(snapshot.New())
	m.Resize(120, 60)
	m.Update(userStart(1000, "go"))
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	call := func(id, name, args string) string {
		return `{"assistantMessageEvent":{"type":"toolcall_end","contentIndex":0,"toolCall":{"type":"toolCall","id":"` + id + `","name":"` + name + `","arguments":` + args + `}}}`
	}
	// an edit and two commands in one message; the second command works in another repository
	m.Update(ev("message_update", call("e1", "edit", `{"path":"a.txt","edits":[{"oldText":"one","newText":"two"}]}`)))
	m.Update(ev("message_update", strings.Replace(call("b1", "bash", `{"command":"echo more >> b.txt"}`), `"contentIndex":0`, `"contentIndex":1`, 1)))
	m.Update(ev("message_update", strings.Replace(call("b2", "bash", `{"command":"cd `+other+` && echo x > new.txt"}`), `"contentIndex":0`, `"contentIndex":2`, 1)))
	<-m.snap.Watch() // the looks asked for are done: Pi takes at least this long to start the first call
	sh(t, dir, "echo two > a.txt")
	pump(m, ev("tool_execution_end", `{"toolCallId":"e1","toolName":"edit","result":{"content":[],"details":{"diff":"-1 one\n+1 two"}}}`))
	sh(t, dir, "echo more >> b.txt")
	pump(m, ev("tool_execution_end", `{"toolCallId":"b1","toolName":"bash","result":{"content":[]}}`))
	sh(t, other, "echo x > new.txt")
	pump(m, ev("tool_execution_end", `{"toolCallId":"b2","toolName":"bash","result":{"content":[]}}`))
	if got := len(m.shellFiles["b1"]); got != 1 || filepath.Base(m.shellFiles["b1"][0].Path) != "b.txt" {
		t.Fatalf("the edited file belongs to the edit's row: %+v", m.shellFiles["b1"])
	}
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"All done."}]}}`))
	m.Update(ev("agent_settled", `{"aborted":false}`))
	out := screen(m)
	for _, want := range []string{"Files changed 3 files", "M a.txt +1 −1", "M b.txt +1 −0", "+more", "new.txt +1 −0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	// what you change yourself between two prompts is not the agent's
	sh(t, dir, "echo mine >> b.txt")
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_update", call("b3", "bash", `{"command":"true"}`)))
	<-m.snap.Watch()
	pump(m, ev("tool_execution_end", `{"toolCallId":"b3","toolName":"bash","result":{"content":[]}}`))
	if len(m.shellFiles["b3"]) != 0 {
		t.Fatalf("%+v", m.shellFiles["b3"])
	}
	_ = os.Remove(filepath.Join(other, "new.txt"))
}

func TestAFolderReachedThroughALinkHasOneNamePerFile(t *testing.T) {
	dir := snapRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	m := newModel(&fakeBackend{})
	m.SetCwd(link)
	m.SetSnapshots(snapshot.New())
	m.Resize(120, 60)
	m.Update(userStart(1000, "go"))
	m.Update(ev("agent_start", `{}`))
	<-m.snap.Watch()
	m.Update(ev("tool_execution_start", `{"toolCallId":"e","toolName":"edit","args":{"path":"a.txt"}}`))
	sh(t, dir, "echo two > a.txt")
	pump(m, ev("tool_execution_end", `{"toolCallId":"e","toolName":"edit","result":{"content":[],"details":{"diff":"-1 one\n+1 two"}}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"b","toolName":"bash","args":{"command":"echo three >> a.txt"}}`))
	<-m.snap.Watch()
	sh(t, dir, "echo three >> a.txt")
	pump(m, ev("tool_execution_end", `{"toolCallId":"b","toolName":"bash","result":{"content":[]}}`))
	if got := m.shellFiles["b"]; len(got) != 1 || got[0].Path != filepath.Join(link, "a.txt") {
		t.Fatalf("%+v", got)
	}
	if got := chat.LastTurnEdits(m.list.Items()); len(got) != 1 {
		t.Fatalf("one file, listed %d times: %+v", len(got), got)
	}
}
