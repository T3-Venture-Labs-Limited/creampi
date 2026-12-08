package chat

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Thinking is a reasoning block: one animated line while it streams, one quiet
// line when done, and the dimmed text when expanded.
type Thinking struct {
	id      string
	clock   *Clock
	text    string
	done    bool
	start   time.Time
	took    time.Duration // 0 when unknown (loaded from history)
	version int
}

// NewThinking starts a streaming reasoning block.
func NewThinking(id string, c *Clock) *Thinking {
	return &Thinking{id: id, clock: c, start: c.Now()}
}

// NewThoughtDone makes a finished block (history).
func NewThoughtDone(id string, c *Clock, text string) *Thinking {
	return &Thinking{id: id, clock: c, text: text, done: true}
}

func (t *Thinking) ID() string { return t.id }

// Version includes the clock frame while streaming so the cache refreshes the
// spinner and the timer.
func (t *Thinking) Version() int {
	if t.done {
		return t.version << 20
	}
	return t.version<<20 | t.clock.frame&0xFFFFF
}

func (t *Thinking) Animating() bool { return !t.done }
func (t *Thinking) Done() bool      { return t.done }
func (t *Thinking) Text() string    { return t.text }

// Append adds a streamed delta.
func (t *Thinking) Append(s string) {
	if s != "" && !t.done {
		t.text += s
		t.version++
	}
}

// Finish ends the block; final (if not empty) is the authoritative text.
func (t *Thinking) Finish(final string) {
	if t.done {
		return
	}
	if final != "" {
		t.text = final
	}
	t.done = true
	if !t.start.IsZero() {
		t.took = t.clock.Now().Sub(t.start)
	}
	t.version++
}

func (t *Thinking) Render(width int, st *theme.Styles, expanded bool) []string {
	var head string
	switch {
	case !t.done:
		head = t.clock.Spinner() + " " + t.clock.Shimmer("Thinking…") + " " +
			st.Faint.Render(Live(t.clock.Now().Sub(t.start)))
	case t.took > 0:
		head = st.Muted.Render("✻ Thought for " + Elapsed(t.took.Truncate(100*time.Millisecond)))
	default:
		head = st.Muted.Render("✻ Thought")
	}
	// the text shows when the setting says so, flipped by the row's own toggle, so
	// space still opens a hidden block and closes a shown one
	show := expanded != t.clock.ShowReasoning
	if show && strings.TrimSpace(t.text) != "" {
		head = st.Muted.Render("▾ ") + head
	}
	out := []string{ansi.Truncate(head, max(width, 1), "…")}
	if !show {
		return out
	}
	for _, ln := range strings.Split(ansi.Wrap(strings.TrimSpace(t.text), max(width-2, 1), ""), "\n") {
		out = append(out, "  "+st.Reasoning.Render(ln))
	}
	return out
}

// SoftLines: the label line is a line of its own, then the wrapped reasoning.
func (t *Thinking) SoftLines(width int, _ *theme.Styles, expanded bool, lines []string) []render.Wrap {
	if len(lines) < 2 {
		return nil
	}
	got, wraps := wrapSoft(strings.TrimSpace(t.text), max(width-2, 1))
	if len(got)+1 != len(lines) {
		return nil
	}
	return append([]render.Wrap{render.WrapNone}, wraps...)
}

// CopyText is the reasoning text.
func (t *Thinking) CopyText() string { return strings.TrimSpace(t.text) }
