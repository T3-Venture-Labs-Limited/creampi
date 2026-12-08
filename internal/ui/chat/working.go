package chat

import (
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// WorkingID is the id of the one working row.
const WorkingID = "working"

// Working is the row shown while a turn runs and nothing is streaming yet: a run
// of cycling glyphs along the theme gradient, the word Working with moving dots,
// and how long the turn has been going. Under reduced motion it is a static icon and
// plain text.
type Working struct {
	clock *Clock
	start time.Time
}

// NewWorking makes the row; start is when the turn began.
func NewWorking(c *Clock, start time.Time) *Working { return &Working{clock: c, start: start} }

func (w *Working) ID() string      { return WorkingID }
func (w *Working) Animating() bool { return true }
func (w *Working) Version() int    { return w.clock.frame & 0xFFFFF }

func (w *Working) Render(width int, st *theme.Styles, _ bool) []string {
	timer := " " + st.Faint.Render(Live(w.clock.Now().Sub(w.start)))
	var head string
	if w.clock.Reduced {
		head = w.clock.Spinner() + " " + st.Subtle.Render("Working…") + timer
	} else {
		head = w.clock.Scramble() + " " + st.Subtle.Render("Working") + st.Muted.Render(w.clock.Dots()) + timer
	}
	return []string{ansi.Truncate(head, max(width, 1), "…")}
}

// Streaming reports whether an item is already showing the model's output (text
// that has begun, a thinking block or a tool that is running), so the working row
// is not needed.
func Streaming(it Item) bool {
	switch v := it.(type) {
	case *AssistantText:
		return !v.Done() && v.Text() != ""
	case Animated:
		return v.Animating()
	}
	return false
}
