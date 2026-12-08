package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func TestQueuePillsFollowQueueUpdateAndClear(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("queue_update", `{"steering":["change course"],"followUp":["then summarize"]}`))
	out := screen(m)
	if !strings.Contains(out, "steer change course") || !strings.Contains(out, "follow-up then summarize") {
		t.Fatalf("pills:\n%s", out)
	}
	if m.queueRows != 2 {
		t.Fatalf("rows %d", m.queueRows)
	}
	m.Update(ev("queue_update", `{"steering":[],"followUp":[]}`))
	if strings.Contains(screen(m), "change course") || m.queueRows != 0 {
		t.Fatal("pills not cleared when Pi delivered the queue")
	}
	m.Update(ev("queue_update", `{"steering":["a","b","c","d","e"],"followUp":[]}`))
	if m.queueRows != 3 || !strings.Contains(screen(m), "more queued") {
		t.Fatalf("overflow rows=%d\n%s", m.queueRows, screen(m))
	}
}

func TestAbortTakesBackTheQueueFirstAndRestoresItsText(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "clear_queue" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"steering":["first follow"],"followUp":["second follow"]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("queue_update", `{"steering":["first follow"],"followUp":["second follow"]}`))
	pressRun(m, "esc")
	got := be.types()
	if len(got) != 2 || got[0] != "clear_queue" || got[1] != "abort" {
		t.Fatalf("order %v", got)
	}
	if m.ed.Value() != "first follow\nsecond follow" {
		t.Fatalf("editor %q", m.ed.Value())
	}
	if m.queueRows != 0 {
		t.Fatal("pills still shown after abort")
	}
}

func TestAbortKeepsADraftBelowTheRestoredText(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "clear_queue" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"steering":["queued"],"followUp":[]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := newModel(be)
	m.Update(ev("agent_start", `{}`))
	typeText(m, "my draft")
	pressRun(m, "esc")
	if m.ed.Value() != "queued\nmy draft" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func TestExtensionCommandWhileWorkingIsSentAsAPromptNotQueued(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	m.commands = []pi.Command{{Name: "sendcustom", Source: "extension"}}
	m.Update(ev("agent_start", `{}`))
	typeCmd(m, "/sendcustom now")
	pressRun(m, "enter")
	typeText(m, "plain text")
	pressRun(m, "enter")
	got := be.types()
	if len(got) != 2 || got[0] != "prompt" || got[1] != "steer" {
		t.Fatalf("calls %v", got)
	}
}
