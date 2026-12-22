package app

import (
	"encoding/json"
	"time"
	"unicode/utf8"
)

// The token rate on the mode line.
//
// While a reply streams, few providers say how many tokens it has so far: Anthropic reports 1 from the first event to the
// last and gives the real count only when the reply ends, and others report nothing. So the live rate is an estimate from
// the text that has arrived, corrected by the provider's own count whenever that says more, and by the real count when each
// reply ends. The estimate learns how many characters a token of this model holds from the replies already finished.

const (
	charsPerToken    = 3.5 // before anything was learned; English prose and code are both close to it
	minRateTime      = 200 * time.Millisecond
	learnChars       = 200 // a shorter reply says little about the characters in a token
	minCharsPerToken = 1.5
	maxCharsPerToken = 8
	placeholderMax   = 16 // an opening count below this is a placeholder
)

// tokenRateState is the rate and what it is worked out from. It counts only the time the model spends writing replies,
// not the time tools run.
type tokenRateState struct {
	tps   float64
	has   bool
	live  bool // a reply is being written
	guess bool // the number is an estimate, shown with a ~

	start    time.Time // when the reply being written began
	reported int       // the provider's count for it so far
	opening  int       // the first count it gave: a handful of tokens that say nothing until the count grows
	chars    int       // the characters of it that arrived

	runOut int // the finished replies of this run: their tokens and the time they took
	runGen time.Duration

	perToken float64 // characters per token, learned; 0 before that
}

func (r *tokenRateState) beginRun(now time.Time) {
	r.runOut, r.runGen = 0, 0
	r.beginReply(now)
}

func (r *tokenRateState) beginReply(now time.Time) {
	r.start, r.reported, r.opening, r.chars = now, 0, 0, 0
}

// tokens is the size of the reply being written, and whether that is an estimate.
func (r *tokenRateState) tokens() (float64, bool) {
	per := r.perToken
	if per == 0 {
		per = charsPerToken
	}
	est := float64(r.chars) / per
	if est > float64(r.reported) || (r.reported == r.opening && r.reported < placeholderMax) {
		return est, true
	}
	return float64(r.reported), false
}

// update takes one streamed piece: its text and the count the provider sent with it (0 for none).
func (r *tokenRateState) update(now time.Time, chars, reported int) {
	r.chars += chars
	r.reported = max(r.reported, reported)
	if r.opening == 0 {
		r.opening = reported
	}
	if r.start.IsZero() {
		r.start = now
	}
	n, guess := r.tokens()
	if el := now.Sub(r.start); el >= minRateTime && n >= 1 {
		r.tps, r.has, r.live, r.guess = n/el.Seconds(), true, true, guess
	}
}

// endReply closes a reply with the provider's final count, which is the truth. A reply that was cut off keeps the count
// it had while streaming, which can be as wrong as "1": the text that arrived then says more.
func (r *tokenRateState) endReply(now time.Time, output, reasoning int, cut bool) {
	if r.start.IsZero() {
		return
	}
	n, guess := float64(output), false
	if output == 0 || cut {
		r.reported = max(r.reported, output)
		n, guess = r.tokens()
	} else if seen := output - reasoning; r.chars >= learnChars && seen > 0 {
		r.perToken = min(max(float64(r.chars)/float64(seen), minCharsPerToken), maxCharsPerToken)
	}
	el := now.Sub(r.start)
	if n > 0 {
		r.runOut += int(n + 0.5)
		r.runGen += el
		if el >= minRateTime {
			r.tps, r.has, r.guess = n/el.Seconds(), true, guess
		}
	}
	r.beginReply(time.Time{})
}

// endRun shows the run's average in place of the last reply's rate.
func (r *tokenRateState) endRun(now time.Time) {
	if !r.start.IsZero() && r.chars+r.reported > 0 { // a reply that never got its message_end
		r.endReply(now, 0, 0, true)
	}
	if r.runOut > 0 && r.runGen >= minRateTime {
		r.tps, r.has, r.guess = float64(r.runOut)/r.runGen.Seconds(), true, false
	}
	r.live = false
	r.beginRun(time.Time{})
}

// noteUsage counts a streamed event towards the live rate.
func (m *Model) noteUsage(raw json.RawMessage) {
	var u struct {
		Usage struct {
			Output int `json:"output"`
		} `json:"usage"`
		Ev struct {
			Delta string `json:"delta"`
		} `json:"assistantMessageEvent"`
	}
	if json.Unmarshal(raw, &u) == nil {
		m.rate.update(m.now(), utf8.RuneCountInString(u.Ev.Delta), u.Usage.Output)
	}
}

// endReplyRate takes a finished reply's usage.
func (m *Model) endReplyRate(raw json.RawMessage) {
	var e struct {
		Message struct {
			StopReason string `json:"stopReason"`
			Usage      struct {
				Output    int `json:"output"`
				Reasoning int `json:"reasoning"`
			} `json:"usage"`
		} `json:"message"`
	}
	_ = json.Unmarshal(raw, &e)
	u := e.Message.Usage
	m.rate.endReply(m.now(), u.Output, u.Reasoning, e.Message.StopReason == "aborted" || e.Message.StopReason == "error")
}
