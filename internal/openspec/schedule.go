package openspec

import (
	"encoding/json"
	"strings"
	"time"
)

// Debounce is how long after a matching tool call the refresh waits, so a burst
// of edits costs one CLI round trip.
const Debounce = 500 * time.Millisecond

// Backoff is the idle refresh interval ladder: 30 s, 60 s, 90 s, 120 s, then
// 120 s again. Any trigger resets it to the first step.
var Backoff = []time.Duration{30 * time.Second, 60 * time.Second, 90 * time.Second, 120 * time.Second}

// Scheduler decides when to refresh. It holds no timers and runs nothing: the
// owner asks Next for the wake-up time, calls Due, and reports Start and Done.
// Every method takes the current time, so tests use a fake clock.
type Scheduler struct {
	step     int
	pending  time.Time // a trigger-driven refresh is due at this time; zero if none
	last     time.Time // when the last refresh started; zero before the first
	inflight bool
	enabled  bool
}

// NewScheduler returns a scheduler that is off until Kick.
func NewScheduler() *Scheduler { return &Scheduler{} }

// Kick requests a refresh at once and resets the backoff. Call it on session
// start, folder change and after each turn.
func (s *Scheduler) Kick(now time.Time) {
	s.enabled = true
	s.step = 0
	s.pending = now
}

// ToolEnd notes a finished tool call. If it touches OpenSpec, a refresh is
// scheduled Debounce from now (a later call pushes it back) and the backoff
// resets. It reports whether the call matched.
func (s *Scheduler) ToolEnd(now time.Time, name string, args json.RawMessage) bool {
	if !Touches(name, args) {
		return false
	}
	s.enabled = true
	s.step = 0
	s.pending = now.Add(Debounce)
	return true
}

// Stop turns the scheduler off (no OpenSpec root here).
func (s *Scheduler) Stop() { s.enabled, s.pending, s.inflight = false, time.Time{}, false }

// Next is when the owner should wake up, or the zero time if nothing is
// scheduled. While a refresh is running there is no wake-up: Done reschedules.
func (s *Scheduler) Next() time.Time {
	if !s.enabled || s.inflight {
		return time.Time{}
	}
	idle := s.last.Add(Backoff[s.step])
	if s.last.IsZero() {
		idle = time.Time{}
	}
	switch {
	case s.pending.IsZero():
		return idle
	case idle.IsZero() || s.pending.Before(idle):
		return s.pending
	}
	return idle
}

// Due reports whether a refresh should start now.
func (s *Scheduler) Due(now time.Time) bool {
	n := s.Next()
	return !n.IsZero() && !now.Before(n)
}

// Start records that a refresh began. A refresh that the idle timer caused
// (no pending trigger) moves the backoff one step up.
func (s *Scheduler) Start(now time.Time) {
	if s.pending.IsZero() && !s.last.IsZero() && s.step < len(Backoff)-1 {
		s.step++
	}
	s.pending = time.Time{}
	s.last = now
	s.inflight = true
}

// Done records that the refresh finished.
func (s *Scheduler) Done() { s.inflight = false }

// Interval returns the current idle interval (for tests and the debug view).
func (s *Scheduler) Interval() time.Duration { return Backoff[s.step] }

// Touches reports whether a tool call concerns OpenSpec: an argument that is a
// path containing "openspec/", or a bash command mentioning "openspec".
func Touches(name string, args json.RawMessage) bool {
	if len(args) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return false
	}
	for k, v := range m {
		var str string
		if json.Unmarshal(v, &str) != nil {
			continue
		}
		switch strings.ToLower(k) {
		case "command", "cmd":
			if strings.Contains(str, "openspec") {
				return true
			}
		case "path", "file", "file_path", "filepath", "filename", "paths":
			if strings.Contains(str, "openspec/") {
				return true
			}
		}
	}
	return false
}
