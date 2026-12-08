package rpc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

// These tests pin the Pi 1.3.0 RPC behaviour creampi relies on. They run real
// Pi against the fake model under the hermetic harness.

func call(t *testing.T, c *Client, cmd map[string]any) Response {
	t.Helper()
	r, err := c.Call(context.Background(), cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd["type"], err)
	}
	return r
}

func waitFor(t *testing.T, c *Client, d time.Duration, pred func(Record) bool) Record {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case r, ok := <-c.Events():
			if !ok {
				t.Fatal("pi exited while waiting")
			}
			if pred(r) {
				return r
			}
		case <-deadline:
			t.Fatal("timeout waiting for event")
		}
	}
}

func ofType(typ string) func(Record) bool { return func(r Record) bool { return r.Type == typ } }

func TestContractBasics(t *testing.T) {
	e := harness.New(t)
	c := startPi(t, e)

	var st struct {
		Model       struct{ ID, Provider string }
		SessionFile string
		SessionID   string
		Streaming   bool `json:"isStreaming"`
	}
	if err := json.Unmarshal(call(t, c, map[string]any{"type": "get_state"}).Data, &st); err != nil {
		t.Fatal(err)
	}
	if st.Model.ID != "fake-1" || st.SessionFile == "" || st.SessionID == "" {
		t.Fatalf("state %+v", st)
	}

	r := call(t, c, map[string]any{"type": "prompt", "message": "hello"})
	if !strings.Contains(string(r.Data), `"started"`) {
		t.Fatalf("prompt data %s", r.Data)
	}
	waitFor(t, c, 60*time.Second, ofType("agent_settled"))

	cmds := call(t, c, map[string]any{"type": "get_commands"})
	if !strings.Contains(string(cmds.Data), `"mcp"`) {
		t.Errorf("builtin mcp command missing: %s", cmds.Data)
	}

	var stats struct {
		TotalMessages int                          `json:"totalMessages"`
		Context       *struct{ ContextWindow int } `json:"contextUsage"`
	}
	json.Unmarshal(call(t, c, map[string]any{"type": "get_session_stats"}).Data, &stats)
	if stats.TotalMessages < 2 {
		t.Errorf("stats %+v", stats)
	}

	// get_entries: all, then since the first id returns only later ones.
	var all struct {
		Entries []struct{ ID string }
		LeafID  string `json:"leafId"`
	}
	json.Unmarshal(call(t, c, map[string]any{"type": "get_entries"}).Data, &all)
	if len(all.Entries) < 2 || all.LeafID == "" {
		t.Fatalf("entries %+v", all)
	}
	var since struct{ Entries []struct{ ID string } }
	json.Unmarshal(call(t, c, map[string]any{"type": "get_entries", "since": all.Entries[0].ID}).Data, &since)
	if len(since.Entries) != len(all.Entries)-1 {
		t.Errorf("since: got %d want %d", len(since.Entries), len(all.Entries)-1)
	}
	if _, err := c.Call(context.Background(), map[string]any{"type": "get_entries", "since": "nope"}); err == nil {
		t.Error("unknown since id should fail")
	}

	// Same-file switch_session (used for "Re-open session") succeeds and keeps messages.
	sw := call(t, c, map[string]any{"type": "switch_session", "sessionPath": st.SessionFile})
	if !strings.Contains(string(sw.Data), `"cancelled":false`) {
		t.Errorf("switch data %s", sw.Data)
	}
	var msgs struct{ Messages []json.RawMessage }
	json.Unmarshal(call(t, c, map[string]any{"type": "get_messages"}).Data, &msgs)
	if len(msgs.Messages) < 2 {
		t.Errorf("messages after re-open: %d", len(msgs.Messages))
	}
}

func TestContractSteerAndAbort(t *testing.T) {
	e := harness.New(t)
	e.Fake.SlowDelay = 400 * time.Millisecond
	c := startPi(t, e)

	call(t, c, map[string]any{"type": "prompt", "message": "SLOW please"})
	waitFor(t, c, 30*time.Second, ofType("message_update"))

	// Without streamingBehavior a second prompt is an error.
	if _, err := c.Call(context.Background(), map[string]any{"type": "prompt", "message": "x"}); err == nil {
		t.Error("prompt during streaming without behaviour should fail")
	}
	st := call(t, c, map[string]any{"type": "steer", "message": "change course"})
	if !strings.Contains(string(st.Data), "queued") {
		t.Errorf("steer %s", st.Data)
	}
	q := waitFor(t, c, 10*time.Second, ofType("queue_update"))
	if !strings.Contains(string(q.Raw), "change course") {
		t.Errorf("queue_update %s", q.Raw)
	}
	cl := call(t, c, map[string]any{"type": "clear_queue"})
	if !strings.Contains(string(cl.Data), "change course") {
		t.Errorf("clear_queue %s", cl.Data)
	}
	call(t, c, map[string]any{"type": "abort"})
	ev := waitFor(t, c, 30*time.Second, ofType("agent_settled"))
	if !strings.Contains(string(ev.Raw), `"aborted":true`) {
		t.Errorf("settled %s", ev.Raw)
	}
}

func TestContractCustomMessagesAndImages(t *testing.T) {
	e := harness.New(t)
	ext, _ := filepath.Abs("../../testdata/ext/custom.ts")
	c := startPi(t, e, "-e", ext)

	// session_start message: only visible through get_messages (spike §1).
	var msgs struct{ Messages []map[string]any }
	json.Unmarshal(call(t, c, map[string]any{"type": "get_messages"}).Data, &msgs)
	var seen bool
	for _, m := range msgs.Messages {
		if m["role"] == "custom" && m["customType"] == "spike-start" && m["display"] == true {
			seen = true
		}
	}
	if !seen {
		t.Errorf("start custom message missing from get_messages: %v", msgs.Messages)
	}

	// A live command-sent custom message arrives as message_start/end with role custom.
	r := call(t, c, map[string]any{"type": "prompt", "message": "/sendcustom"})
	if !strings.Contains(string(r.Data), "handled") {
		t.Errorf("command disposition %s", r.Data)
	}
	ev := waitFor(t, c, 10*time.Second, func(r Record) bool {
		return r.Type == "message_end" && strings.Contains(string(r.Raw), "spike-live")
	})
	if !strings.Contains(string(ev.Raw), `"role":"custom"`) {
		t.Errorf("live custom %s", ev.Raw)
	}

	// Image blocks survive in the user message.
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	call(t, c, map[string]any{"type": "prompt", "message": "what image",
		"images": []map[string]any{{"type": "image", "data": png, "mimeType": "image/png"}}})
	um := waitFor(t, c, 30*time.Second, func(r Record) bool {
		return r.Type == "message_end" && strings.Contains(string(r.Raw), `"role":"user"`) && strings.Contains(string(r.Raw), `"image"`)
	})
	if !strings.Contains(string(um.Raw), png) {
		t.Error("image bytes missing from user message_end")
	}
	waitFor(t, c, 30*time.Second, ofType("agent_settled"))
}
