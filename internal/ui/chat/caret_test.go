package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func streamingText(e *env, text string) *AssistantText {
	a := NewAssistantText("a", render.NewMarkdown(theme.Charm())).WithClock(e.clock)
	a.Append(text)
	return a
}

func lastLine(a *AssistantText, e *env) string {
	ls := a.Render(60, &e.st, false)
	return ansi.Strip(ls[len(ls)-1])
}

func TestACaretBlinksAtTheEndOfTextWhileItStreams(t *testing.T) {
	e := newEnv()
	a := streamingText(e, "Hello wor")
	if !strings.HasSuffix(lastLine(a, e), "▍") || !a.Animating() {
		t.Fatalf("a caret is expected while streaming: %q", lastLine(a, e))
	}
	for e.clock.frame < 10 {
		e.clock.Tick()
	}
	if strings.Contains(lastLine(a, e), "▍") {
		t.Fatal("the caret hides for the next ten frames")
	}
	for e.clock.frame < 20 {
		e.clock.Tick()
	}
	if !strings.Contains(lastLine(a, e), "▍") {
		t.Fatal("and shows again")
	}
	// the item's version changes when the caret does, so the list redraws it, but not every frame
	v := a.Version()
	e.clock.Tick()
	if a.Version() != v {
		t.Fatal("the version must not change on every frame")
	}
	for i := 0; i < 10; i++ {
		e.clock.Tick()
	}
	if a.Version() == v {
		t.Fatal("the version must change when the caret blinks")
	}
}

func TestNoCaretWhenTheTextIsFinishedEmptyOrMotionIsReduced(t *testing.T) {
	e := newEnv()
	a := streamingText(e, "done soon")
	a.Finish("done soon")
	if strings.Contains(lastLine(a, e), "▍") || a.Animating() {
		t.Fatal("a finished text has no caret and does not animate")
	}
	empty := NewAssistantText("e", render.NewMarkdown(theme.Charm())).WithClock(e.clock)
	if empty.Animating() {
		t.Fatal("nothing has arrived yet: the working row is what shows")
	}
	e.clock.Reduced = true
	r := streamingText(e, "streaming")
	if strings.Contains(lastLine(r, e), "▍") || r.Animating() {
		t.Fatal("reduced motion shows no caret")
	}
	// a text built without a clock (a loaded history) never has one
	h := NewAssistantText("h", render.NewMarkdown(theme.Charm()))
	h.Append("x")
	if strings.Contains(lastLine(h, e), "▍") {
		t.Fatal("no clock, no caret")
	}
}

func TestTheCaretFollowsTheLastTextNotTrailingBlankLinesAndNeverOverflows(t *testing.T) {
	e := newEnv()
	a := streamingText(e, "first paragraph\n\nsecond paragraph")
	var withCaret []string
	for _, ln := range a.Render(40, &e.st, false) {
		if strings.Contains(ansi.Strip(ln), "▍") {
			withCaret = append(withCaret, ansi.Strip(ln))
		}
	}
	if len(withCaret) != 1 || !strings.Contains(withCaret[0], "second paragraph") {
		t.Fatalf("the caret belongs after the last words: %q", withCaret)
	}
	for _, w := range []int{12, 20, 40} {
		for _, ln := range streamingText(e, strings.Repeat("word ", 30)).Render(w, &e.st, false) {
			if ansi.StringWidth(ln) > w {
				t.Fatalf("width %d: %q is %d wide", w, ansi.Strip(ln), ansi.StringWidth(ln))
			}
		}
	}
}

func TestARunningToolsNameShimmersAndAPendingOneToo(t *testing.T) {
	e := newEnv()
	frames := map[string]bool{}
	r := e.row("t", "read", `{"path":"a.go"}`)
	r.Start()
	for i := 0; i < 12; i++ {
		frames[strings.Join(r.Render(60, &e.st, false), "\n")] = true
		e.clock.Tick()
	}
	if len(frames) < 3 {
		t.Fatalf("the name should shimmer: %d distinct renderings", len(frames))
	}
	r.End("x", false, 1, nil)
	a, b := strings.Join(r.Render(60, &e.st, false), "\n"), ""
	e.clock.Tick()
	b = strings.Join(r.Render(60, &e.st, false), "\n")
	if a != b {
		t.Fatal("a finished row does not animate")
	}
	e.clock.Reduced = true
	still := e.row("s", "read", `{"path":"a.go"}`)
	still.Start()
	x := strings.Join(still.Render(60, &e.st, false), "\n")
	e.clock.Tick()
	if x != strings.Join(still.Render(60, &e.st, false), "\n") {
		t.Fatal("no shimmer under reduced motion")
	}
}

func TestABashCommandShimmersWhileItRunsBecauseItHasNoName(t *testing.T) {
	e := newEnv()
	r := e.row("b", "bash", `{"command":"sleep 5"}`)
	r.Start()
	seen := map[string]bool{}
	for i := 0; i < 12; i++ {
		seen[strings.Join(r.Render(60, &e.st, false), "\n")] = true
		e.clock.Tick()
	}
	if len(seen) < 3 {
		t.Fatalf("the command should shimmer: %d renderings", len(seen))
	}
}
