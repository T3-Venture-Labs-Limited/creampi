package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A real reply of Claude Sonnet 5.6, recorded on 2026-12-22: Anthropic says "output 1" with every event until the reply
// ends, 7.38 seconds after it began, with 1080 tokens. The points are the time since the reply began and the characters
// that had arrived.
var anthropicReply = []struct {
	at    time.Duration
	chars int
}{{0, 0}, {850 * time.Millisecond, 292}, {1790 * time.Millisecond, 689}, {2680 * time.Millisecond, 1082}, {3580 * time.Millisecond, 1478},
	{4500 * time.Millisecond, 1786}, {5410 * time.Millisecond, 2302}, {6310 * time.Millisecond, 2731}, {7230 * time.Millisecond, 3182}}

const anthropicTook = 7380 * time.Millisecond

func playAnthropic(t *testing.T, m *Model, now *time.Time, check func(at time.Duration)) {
	t.Helper()
	start := *now
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[],"usage":{"output":1}}}`))
	had := 0
	for _, p := range anthropicReply {
		*now = start.Add(p.at)
		m.Update(ev("message_update", fmt.Sprintf(`{"usage":{"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":%q}}`, strings.Repeat("x", p.chars-had))))
		had = p.chars
		if check != nil && p.at > 0 {
			check(p.at)
		}
	}
	*now = start.Add(anthropicTook)
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[],"stopReason":"toolUse","usage":{"output":1080,"reasoning":0}}}`))
}

func TestTheRateIsRightForAProviderThatReportsOneTokenUntilTheEnd(t *testing.T) {
	m := newModel(&fakeBackend{})
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Update(ev("agent_start", `{}`))
	near := func(when string, off float64) {
		t.Helper()
		const real = 1080 / 7.38
		if m.rate.tps < real*(1-off) || m.rate.tps > real*(1+off) {
			t.Fatalf("%s: %.1f tok/s, the reply ran at %.1f", when, m.rate.tps, real)
		}
	}
	playAnthropic(t, m, &now, func(at time.Duration) {
		near(fmt.Sprintf("while it streams, at %v", at), 0.35)
		if !m.rate.guess || !strings.Contains(modeLineOf(m), "~") {
			t.Fatalf("an estimate is marked as one: %q", modeLineOf(m))
		}
	})
	near("as soon as the reply ends, while its tools run", 0.01)
	if m.rate.guess {
		t.Fatal("the provider's own count is not an estimate")
	}
	now = now.Add(time.Minute)
	playAnthropic(t, m, &now, func(at time.Duration) {
		near(fmt.Sprintf("the second reply, at %v, with what the first taught", at), 0.25)
	})
	now = now.Add(time.Minute)
	m.Update(ev("agent_settled", `{"aborted":false}`))
	near("the run's average", 0.01)
}

func TestAReplyThatIsCutOffKeepsTheEstimate(t *testing.T) {
	m := newModel(&fakeBackend{})
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	now = now.Add(2 * time.Second)
	m.Update(ev("message_update", fmt.Sprintf(`{"usage":{"output":1},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":%q}}`, strings.Repeat("x", 700))))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[],"stopReason":"aborted","usage":{"output":1}}}`))
	m.Update(ev("agent_settled", `{"aborted":true}`))
	if m.rate.tps != 100 {
		t.Fatalf("700 characters in two seconds is about 100 tok/s, got %v", m.rate.tps)
	}
}

func TestHiddenReasoningDoesNotTeachAWrongTokenSize(t *testing.T) {
	var r tokenRateState
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	r.beginRun(at)
	r.update(at.Add(time.Second), 400, 0)
	r.endReply(at.Add(2*time.Second), 5100, 5000, false) // 5000 tokens of reasoning nobody saw, 100 of text
	if r.perToken != 4 {
		t.Fatalf("characters per token: %v", r.perToken)
	}
}

func TestAnOpeningCountOfAFewTokensIsNotARate(t *testing.T) {
	var r tokenRateState
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	r.beginRun(at)
	r.update(at.Add(600*time.Millisecond), 0, 4) // Anthropic's first event, while the model reasons unseen
	if r.has {
		t.Fatalf("%.1f tok/s from a placeholder", r.tps)
	}
	r.update(at.Add(time.Second), 0, 200) // a provider that does count
	if !r.has || r.guess || r.tps != 200 {
		t.Fatalf("%+v", r)
	}
}
