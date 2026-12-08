package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/fakepi"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }
func no() *bool                    { b := false; return &b }
func code(n int) *int              { return &n }

func TestOutOfOrderResponsesMatchByID(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{Rules: []fakepi.Rule{
		{Match: map[string]any{"type": "get_state"}, DelayMs: 300, Data: raw(`{"which":"state"}`)},
		{Match: map[string]any{"type": "get_commands"}, Data: raw(`{"which":"commands"}`)},
	}})
	type result struct{ typ, data string }
	ch := make(chan result, 2)
	for _, typ := range []string{"get_state", "get_commands"} {
		go func() {
			r, err := c.Call(context.Background(), map[string]any{"type": typ})
			if err != nil {
				t.Error(err)
			}
			ch <- result{typ, string(r.Data)}
		}()
	}
	got := map[string]string{}
	for range 2 {
		r := <-ch
		got[r.typ] = r.data
	}
	if got["get_state"] != `{"which":"state"}` || got["get_commands"] != `{"which":"commands"}` {
		t.Fatalf("got %v", got)
	}
}

func TestFailureSurfacesErrorText(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{Rules: []fakepi.Rule{
		{Match: map[string]any{"type": "set_model"}, Success: no(), Error: "Model not found: x/y"},
	}})
	r, err := c.Call(context.Background(), map[string]any{"type": "set_model", "provider": "x", "modelId": "y"})
	if err == nil || !strings.Contains(err.Error(), "Model not found: x/y") || r.Success {
		t.Fatalf("resp %+v err %v", r, err)
	}
}

func TestStrayLineSkippedEventsDelivered(t *testing.T) {
	c, d := startFake(t, fakepi.Script{
		RawStartup: []string{"EXT_CONSOLE_LOG"},
		Startup:    []json.RawMessage{raw(`{"type":"agent_start"}`)},
	})
	select {
	case r := <-c.Events():
		if r.Type != "agent_start" {
			t.Fatalf("got %s", r.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	if len(d.lines) != 1 || !strings.Contains(d.lines[0], "EXT_CONSOLE_LOG") {
		t.Fatalf("diag %q", d.lines)
	}
}

func upd(kind string, idx int, delta string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"type": "message_update", "usage": map[string]any{"output": len(delta)},
		"assistantMessageEvent": map[string]any{"type": kind, "contentIndex": idx, "delta": delta}})
	return b
}

func TestDeltasCoalescedWhileConsumerIsSlow(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{Rules: []fakepi.Rule{{
		Match: map[string]any{"type": "prompt"}, Data: raw(`{"disposition":"started"}`),
		After: []json.RawMessage{upd("text_delta", 0, "a"), upd("text_delta", 0, "b"), upd("text_delta", 0, "c"),
			upd("text_delta", 1, "X"), raw(`{"type":"agent_end"}`)},
	}}})
	if _, err := c.Call(context.Background(), map[string]any{"type": "prompt", "message": "hi"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // consumer is slow: records pile up in the queue
	// The pump may already hold the first record while blocked on the slow
	// consumer, so only queued records merge. Guarantee: text per content
	// block is intact and fewer records arrive than were sent.
	text := map[int]string{}
	updates := 0
	for text[0] != "abc" || text[1] != "X" {
		select {
		case r := <-c.Events():
			var u updateRec
			if json.Unmarshal(r.Raw, &u) == nil && r.Type == "message_update" {
				updates++
				text[u.Ev.ContentIndex] += u.Ev.Delta
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("text so far %v", text)
		}
	}
	if updates >= 4 {
		t.Fatalf("no coalescing: %d updates for 4 deltas", updates)
	}
}

func TestCrashFailsPendingCallsAndKeepsStderr(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{Stderr: "boom: something broke", Rules: []fakepi.Rule{
		{Match: map[string]any{"type": "crash"}, Exit: code(3)},
	}})
	_, err := c.Call(context.Background(), map[string]any{"type": "crash"})
	if !errors.Is(err, ErrExited) {
		t.Fatalf("err %v", err)
	}
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	if c.ExitErr() == nil {
		t.Error("expected an exit error")
	}
	if tail := c.StderrTail(5); len(tail) == 0 || !strings.Contains(tail[len(tail)-1], "boom") {
		t.Errorf("stderr tail %q", tail)
	}
	if _, ok := <-drain(c.Events()); ok {
		t.Error("events not closed after exit")
	}
}

func drain(ch <-chan Record) <-chan Record {
	out := make(chan Record)
	go func() {
		for range ch {
		}
		close(out)
	}()
	return out
}

func TestCleanShutdownIsQuick(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{})
	start := time.Now()
	c.Shutdown(3 * time.Second)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("shutdown took %v", d)
	}
	select {
	case <-c.Done():
	default:
		t.Fatal("not done")
	}
}

func TestShutdownEscalatesToSIGTERM(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{CloseDelayMs: 20000}) // ignores EOF for 20 s
	start := time.Now()
	c.Shutdown(200 * time.Millisecond)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("shutdown took %v", d)
	}
	select {
	case <-c.Done():
	default:
		t.Fatal("not done")
	}
}

func TestCallTimeoutAppliesToOrdinaryCommands(t *testing.T) {
	c, _ := startFake(t, fakepi.Script{Rules: []fakepi.Rule{{Match: map[string]any{"type": "get_state"}, NoResponse: true}}})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := c.Call(ctx, map[string]any{"type": "get_state"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}
