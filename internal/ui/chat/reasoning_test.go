package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func thoughtText(th *Thinking, e *env, expanded bool) string {
	return ansi.Strip(strings.Join(th.Render(60, &e.st, expanded), "\n"))
}

func TestReasoningTextIsItalicAndTheLabelIsNot(t *testing.T) {
	e := newEnv()
	e.clock.ShowReasoning = true
	th := NewThoughtDone("k", e.clock, "weighing the options")
	got := strings.Join(th.Render(60, &e.st, false), "\n")
	if !strings.Contains(got, e.st.Reasoning.Render("weighing the options")) {
		t.Fatalf("the reasoning body must use the italic Reasoning style:\n%q", got)
	}
	if strings.Contains(got, e.st.Reasoning.Render("✻ Thought")) {
		t.Fatalf("the label stays upright:\n%q", got)
	}
}

// Pi's hideThinkingBlock: off shows what the model reasons as it writes it, on shows a
// label only. The row's own toggle flips whichever it is.
func TestReasoningTextFollowsHideThinkingBlockAndTheRowsOwnToggleFlipsIt(t *testing.T) {
	e := newEnv()
	th := NewThinking("k", e.clock)
	th.Append("weighing the options")

	e.clock.ShowReasoning = true // hideThinkingBlock false
	if got := thoughtText(th, e, false); !strings.Contains(got, "Thinking…") || !strings.Contains(got, "weighing the options") {
		t.Fatalf("streaming, shown:\n%s", got)
	}
	if got := thoughtText(th, e, true); strings.Contains(got, "weighing") {
		t.Fatalf("the toggle hides a shown block:\n%s", got)
	}
	th.Finish("weighing the options, then choosing")
	if got := thoughtText(th, e, false); !strings.Contains(got, "✻ Thought") || !strings.Contains(got, "then choosing") {
		t.Fatalf("finished, shown:\n%s", got)
	}

	e.clock.ShowReasoning = false // hideThinkingBlock true
	if got := thoughtText(th, e, false); !strings.Contains(got, "✻ Thought") || strings.Contains(got, "then choosing") {
		t.Fatalf("hidden: label only:\n%s", got)
	}
	if got := thoughtText(th, e, true); !strings.Contains(got, "▾") || !strings.Contains(got, "then choosing") {
		t.Fatalf("the toggle opens a hidden block:\n%s", got)
	}
	// while it streams with hiding on, the animated label still shows and no text does
	live := NewThinking("k2", e.clock)
	live.Append("secret plans")
	if got := thoughtText(live, e, false); !strings.Contains(got, "Thinking…") || strings.Contains(got, "secret plans") {
		t.Fatalf("streaming, hidden:\n%s", got)
	}
}
