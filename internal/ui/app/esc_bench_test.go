package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// partialSub is one streaming subagent update with two running children.
func partialSub(n int) PiEvent {
	body := fmt.Sprintf(`{"toolCallId":"call_sub","toolName":"subagent","partialResult":{"content":[{"type":"text","text":"(running)"}],"details":{"mode":"parallel","runId":"run-live","results":[{"agent":"reviewer","model":"fake-1","progress":{"status":"running","task":"review the module","recentTools":[{"tool":"read","args":"module.go"}],"recentOutput":["reading module.go line %d"],"toolCount":%d,"turnCount":1,"tokens":%d,"currentTool":"read","currentToolArgs":"module.go"}},{"agent":"tester","model":"fake-1","progress":{"status":"running","task":"run the tests","recentTools":[{"tool":"bash","args":"go test"}],"recentOutput":["running tests"],"toolCount":%d,"turnCount":1,"tokens":%d,"currentTool":"bash","currentToolArgs":"go test"}}]}}}`, n, n, n*1000, n, n*500)
	return ev("tool_execution_update", body)
}

// TestEscClosesFleetWhileStreaming is the regression test for the fleet window
// staying responsive (fleet-view spec, "Esc during streaming"): a burst of
// partial results queued ahead of Esc must not keep the window open.
func TestEscClosesFleetWhileStreaming(t *testing.T) {
	m := newModel(&fakeBackend{subCtl: true})
	m.Resize(100, 30)
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("toolcall_start", `,"contentIndex":0,"id":"call_sub","toolName":"subagent"`))
	m.Update(upd("toolcall_end", `,"contentIndex":0,"toolCall":{"type":"toolCall","id":"call_sub","name":"subagent","arguments":{"agent":"reviewer","task":"review the module"}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"toolCall","id":"call_sub","name":"subagent","arguments":{"agent":"reviewer","task":"review the module"}}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"call_sub","toolName":"subagent","args":{"agent":"reviewer","task":"review the module"}}`))

	for i := 0; i < 200; i++ {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("line%d", i), fmt.Sprintf("earlier line %d of a long transcript that keeps going so rows are wide", i)))
	}

	if cmd := m.openFleet(); cmd != nil {
		cmd()
	}
	if !m.fleetOpen() {
		t.Fatal("fleet did not open")
	}
	start := time.Now()
	for i := 1; i <= 100; i++ {
		m.Update(partialSub(i))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("esc took %s to close the fleet under streaming load", d)
	}
	if m.fleetOpen() {
		t.Fatal("esc did not close the fleet")
	}
}

// TestFleetKeysWhileStatusReadIsSlow is the "Slow disk" scenario: the status
// read runs in the command, off the UI goroutine, so a key pressed while it is
// in flight is handled at once and the late result is dropped.
func TestFleetKeysWhileStatusReadIsSlow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_SUBAGENTS_TEMP_ROOT", dir)
	runs := filepath.Join(dir, "async-subagent-runs", "run-1")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"runId":"run-1","state":"running","startedAt":1,"steps":[{"agent":"reviewer","state":"running"}]}`)
	if err := os.WriteFile(filepath.Join(runs, "status.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	m := newModel(&fakeBackend{subCtl: true})
	m.Resize(100, 30)
	cmd := m.openFleet()
	if cmd == nil || !m.fleetOpen() {
		t.Fatal("fleet did not open")
	}

	readDone := make(chan tea.Msg, 1)
	go func() { readDone <- cmd() }()

	esc := time.Now()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if d := time.Since(esc); d > 50*time.Millisecond {
		t.Fatalf("esc took %s while the status read was in flight", d)
	}
	if m.fleetOpen() {
		t.Fatal("esc did not close the fleet")
	}

	select {
	case msg := <-readDone:
		m.Update(msg) // the late result must not reopen or panic
	case <-time.After(2 * time.Second):
		t.Fatal("the status read never finished")
	}
	if m.fleetOpen() {
		t.Fatal("the late status read reopened the fleet")
	}
}

func TestMovingTheChatCursorSelectsNothingAndLeavingKeepsNoMark(t *testing.T) {
	m := newModel(&fakeBackend{})
	for i := 0; i < 6; i++ {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("m%d", i), fmt.Sprintf("message %d", i)))
	}
	m.Resize(100, 30)
	_ = m.Render()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.focus != keys.Chat {
		t.Fatal("tab did not focus the chat")
	}
	for i := 0; i < 5; i++ {
		m.Update(tea.KeyPressMsg{Code: 'k'})
	}
	if m.list.HasSelection() {
		t.Fatal("moving the cursor selected text")
	}
	if strings.Contains(screen(m), "▎") { // the old "selected message" bar: the frame is a bracket in the margin
		t.Fatalf("a message is marked:\n%s", screen(m))
	}
	m.Update(tea.KeyPressMsg{Code: 'J'})
	m.Update(tea.KeyPressMsg{Code: 'J'})
	if c, _ := m.list.Cursor(); c.Idx != 2 {
		t.Fatalf("five k took the cursor to the first message, two J then go to the third: cursor %+v", c)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.focus != keys.Editor {
		t.Fatal("esc did not return to the editor")
	}
	if strings.Contains(m.Render(), "\x1b[7m") || strings.Contains(screen(m), "▎") {
		t.Fatal("leaving the chat left the cursor or a mark drawn")
	}
}

func TestYAndSpaceWithNothingToActOnDoNothingAndSaySo(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	_ = m.Render()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: 'Y'})
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if m.list.HasSelection() || m.visual != visualNone {
		t.Fatal("nothing was selected")
	}
}
