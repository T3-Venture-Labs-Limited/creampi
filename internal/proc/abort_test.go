package proc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Steer while the model is streaming, then do what Esc does: clear_queue
// first, abort second. Pi hands back the queued text and ends the run.
func TestSteerThenAbortInSlowMode(t *testing.T) {
	e := harness.New(t)
	e.Fake.SlowDelay = 400 * time.Millisecond
	r, err := Start(context.Background(), spec(t, e, pi.Target{New: true, ID: pi.NewID()}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	call := func(cmd map[string]any) json.RawMessage {
		t.Helper()
		resp, err := r.Client().Call(context.Background(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	call(map[string]any{"type": "prompt", "message": "SLOW please"})
	waitEvent(t, r, "message_update")
	call(map[string]any{"type": "steer", "message": "change course"})
	call(map[string]any{"type": "follow_up", "message": "then summarize"})

	var q struct {
		Steering []string `json:"steering"`
		FollowUp []string `json:"followUp"`
	}
	if err := json.Unmarshal(call(map[string]any{"type": "clear_queue"}), &q); err != nil {
		t.Fatal(err)
	}
	if strings.Join(q.Steering, "|") != "change course" || strings.Join(q.FollowUp, "|") != "then summarize" {
		t.Fatalf("clear_queue returned %+v", q)
	}
	call(map[string]any{"type": "abort"})
	waitEvent(t, r, "agent_settled")
	if got := string(call(map[string]any{"type": "get_state"})); !strings.Contains(got, `"isStreaming":false`) {
		t.Fatalf("still streaming after abort: %s", got)
	}
	if after := string(call(map[string]any{"type": "get_messages"})); strings.Contains(after, "change course") || strings.Contains(after, "then summarize") {
		t.Fatalf("queued messages were delivered even though they were taken back: %s", after)
	}
}

func waitEvent(t *testing.T, r *Runner, typ string) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case rec, ok := <-r.Client().Events():
			if !ok {
				t.Fatal("pi exited")
			}
			if rec.Type == typ {
				return
			}
		case <-deadline:
			t.Fatalf("timeout waiting for %s", typ)
		}
	}
}
