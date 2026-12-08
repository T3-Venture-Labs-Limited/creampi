package openspec

import (
	"encoding/json"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func TestNothingScheduledUntilKicked(t *testing.T) {
	s := NewScheduler()
	if !s.Next().IsZero() || s.Due(at(1000)) {
		t.Fatal("must be off until a trigger")
	}
}

func TestKickRefreshesAtOnce(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	if !s.Due(at(0)) {
		t.Fatal("session start must refresh immediately")
	}
}

func TestIdleBackoffClimbsAndAnyTriggerResetsIt(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	s.Start(at(0))
	s.Done()
	var gaps []time.Duration
	now := at(0)
	for i := 0; i < 5; i++ {
		next := s.Next()
		if s.Due(next.Add(-time.Second)) {
			t.Fatalf("due too early at step %d", i)
		}
		gaps = append(gaps, next.Sub(now))
		now = next
		if !s.Due(now) {
			t.Fatalf("not due at its own time, step %d", i)
		}
		s.Start(now)
		s.Done()
	}
	want := []time.Duration{30, 60, 90, 120, 120}
	for i, w := range want {
		if gaps[i] != w*time.Second {
			t.Fatalf("gaps %v want 30,60,90,120,120 s", gaps)
		}
	}
	s.Kick(now) // a settled turn
	s.Start(now)
	s.Done()
	if got := s.Next().Sub(now); got != 30*time.Second {
		t.Fatalf("trigger must reset backoff to 30 s, got %s", got)
	}
}

func TestToolCallsOnOpenSpecAreDebounced(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	s.Start(at(0))
	s.Done()
	edit := json.RawMessage(`{"path":"openspec/changes/x/tasks.md"}`)
	if !s.ToolEnd(at(10), "edit", edit) {
		t.Fatal("not matched")
	}
	if s.Due(at(10)) {
		t.Fatal("refresh must wait for the debounce")
	}
	// a second edit 300 ms later pushes the refresh back
	s.ToolEnd(t0.Add(10300*time.Millisecond), "edit", edit)
	if s.Due(t0.Add(10600 * time.Millisecond)) {
		t.Fatal("debounce must restart on the second call")
	}
	if !s.Due(t0.Add(10800 * time.Millisecond)) {
		t.Fatal("must be due 500 ms after the last call")
	}
}

func TestTaskTickShowsWithinFiveSeconds(t *testing.T) {
	// the spec: within 5 s of the tool call finishing, the count is refreshed.
	s := NewScheduler()
	s.Kick(at(0))
	s.Start(at(0))
	s.Done()
	done := at(20)
	s.ToolEnd(done, "edit", json.RawMessage(`{"path":"/r/openspec/changes/x/tasks.md"}`))
	if due := s.Next(); due.Sub(done) > time.Second {
		t.Fatalf("refresh starts %s after the tool call; the CLI needs most of the 5 s", due.Sub(done))
	}
}

func TestIrrelevantToolCallsDoNothing(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	s.Start(at(0))
	s.Done()
	before := s.Next()
	for _, a := range []string{`{"path":"src/main.go"}`, `{"command":"go test ./..."}`, `{}`, ``, `not json`, `{"path":7}`} {
		if s.ToolEnd(at(5), "bash", json.RawMessage(a)) {
			t.Fatalf("%s matched", a)
		}
	}
	if !s.Next().Equal(before) {
		t.Fatal("schedule changed")
	}
}

func TestBashCommandsMentioningOpenSpecMatch(t *testing.T) {
	for _, a := range []string{`{"command":"openspec list --json"}`, `{"command":"cd x && openspec archive y"}`} {
		if !Touches("bash", json.RawMessage(a)) {
			t.Fatalf("%s should match", a)
		}
	}
}

func TestNoWakeUpWhileRefreshing(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	s.Start(at(0))
	if !s.Next().IsZero() || s.Due(at(1000)) {
		t.Fatal("must not schedule while a refresh is running")
	}
	s.ToolEnd(at(1), "edit", json.RawMessage(`{"path":"openspec/x"}`))
	s.Done()
	if !s.Due(at(2)) {
		t.Fatal("a trigger that arrived mid-refresh must run after it")
	}
}

func TestStopTurnsItOff(t *testing.T) {
	s := NewScheduler()
	s.Kick(at(0))
	s.Stop()
	if s.Due(at(100)) || !s.Next().IsZero() {
		t.Fatal("still scheduled")
	}
	s.ToolEnd(at(0), "edit", json.RawMessage(`{"path":"openspec/x"}`))
	s.Stop()
	if !s.Next().IsZero() {
		t.Fatal("still scheduled after stop")
	}
}
