package chat

import (
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

// frameBudget is what one frame of the chat may take: the animation clock ticks every 50 ms, so a
// draw that costs a fifth of that leaves the rest of the loop its time. The numbers on a laptop
// are about a tenth of this; the margin is for a slow CI machine.
const frameBudget = 10 * time.Millisecond

// bigTranscript is 2,000 items: questions, Markdown replies with a list, and notices.
func bigTranscript(n int) *List {
	e := newEnv()
	md := render.NewMarkdown(theme.Charm())
	l := NewList(&e.st)
	var its []Item
	for i := 0; i < n; i++ {
		switch i % 4 {
		case 0:
			its = append(its, NewUser(fmt.Sprintf("u%d", i), fmt.Sprintf("question %d about how the parser handles nested lists and long wrapped lines of text", i)))
		case 1, 2:
			a := NewAssistantText(fmt.Sprintf("a%d", i), md)
			a.Finish(fmt.Sprintf("Answer %d: a paragraph of **markdown** that is long enough to wrap onto a second line at this width.\n\n- first point of answer %d\n- second point\n\n```go\nfunc f() {}\n```", i, i))
			its = append(its, a)
		default:
			its = append(its, NewNotice(fmt.Sprintf("n%d", i), "note", strings.Repeat("a notice that wraps ", 6), false))
		}
	}
	l.Reset(its)
	l.SetSize(100, 30)
	l.Focused = true
	l.EnterChat()
	return l
}

// oneFrame is what the app does for a frame while the chat has the keyboard: draw the view, with
// the cursor and the bar.
func oneFrame(l *List) { _ = l.View() }

func BenchmarkFrameWithCursorAndBarOver2000Items(b *testing.B) {
	l := bigTranscript(2000)
	oneFrame(l)
	for b.Loop() {
		oneFrame(l)
	}
}

func BenchmarkMovingTheCursorThroughATranscriptOf2000Items(b *testing.B) {
	l := bigTranscript(2000)
	for i := 0; b.Loop(); i++ {
		if i%200 == 0 {
			l.MoveCursor(vimkeys.LastLine)
		}
		l.MoveCursor(vimkeys.Up)
		oneFrame(l)
	}
}

func TestAFrameOverTwoThousandItemsStaysUnderTheBudgetWithTheCursorTheBarAndMotion(t *testing.T) {
	l := bigTranscript(2000)
	oneFrame(l)
	// 1. a still frame: the view, the cursor and the bar's estimate over every item
	const n = 200
	start := time.Now()
	for i := 0; i < n; i++ {
		oneFrame(l)
	}
	still := time.Since(start) / n
	// 2. a frame after each cursor move: the text layer of the lines the cursor walks over
	l.MoveCursor(vimkeys.LastLine)
	start = time.Now()
	moves := 0
	for i := 0; i < 400; i++ {
		l.MoveCursor(vimkeys.Up)
		oneFrame(l)
		moves++
	}
	moving := time.Since(start) / time.Duration(moves)
	// 3a. the first jump to the top of a transcript nothing has been scrolled through yet: it must
	// not render the history between, only what the view then shows
	cold := bigTranscript(2000)
	oneFrame(cold)
	start = time.Now()
	cold.MoveCursor(vimkeys.FirstLine)
	oneFrame(cold)
	firstJump := time.Since(start)
	// 3. a jump across the whole transcript (gg then G), each with a frame
	start = time.Now()
	for i := 0; i < 20; i++ {
		l.MoveCursor(vimkeys.FirstLine)
		oneFrame(l)
		l.MoveCursor(vimkeys.LastLine)
		oneFrame(l)
	}
	jumping := time.Since(start) / 40
	t.Logf("2000 items: still frame %v, after a cursor move %v, after a jump %v, the first jump %v (budget %v)", still, moving, jumping, firstJump, frameBudget)
	for name, d := range map[string]time.Duration{"still frame": still, "frame after a cursor move": moving, "frame after a jump": jumping, "frame after the first jump": firstJump} {
		if d > frameBudget {
			if harness.TimingBudgetsEnforced() {
				t.Errorf("%s took %v, over the budget of %v", name, d, frameBudget)
			} else {
				t.Logf("%s took %v, over the budget of %v (not enforced on CI)", name, d, frameBudget)
			}
		}
	}
}
