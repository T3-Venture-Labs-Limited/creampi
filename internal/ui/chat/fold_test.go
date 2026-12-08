package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/charmbracelet/x/ansi"
)

// turn adds a user message, the tool calls named (with a result each) and a final answer.
func turn(e *env, l *List, n int, names []string, fail int) {
	l.Append(NewUser(fmt.Sprintf("u%d", n), "do it"))
	for i, name := range names {
		r := e.row(fmt.Sprintf("t%d-%d", n, i), name, `{"path":"a.go","command":"x"}`)
		r.Start()
		r.End("ok", i == fail, 1000, nil)
		l.Append(r)
	}
	a := NewAssistantText(fmt.Sprintf("a%d", n), render.NewMarkdown(theme.Charm()))
	a.Finish("All done.")
	l.Append(a)
}

func screenOf(l *List) string { return ansi.Strip(l.View()) }

func TestACleanTurnFoldsIntoOneSummaryLineAndExpandingShowsTheRows(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 60)
	turn(e, l, 1, []string{"read", "read", "edit", "bash", "read", "edit"}, -1)
	if n := l.FoldTurns(); n != 1 {
		t.Fatalf("folded %d turns", n)
	}
	out := screenOf(l)
	if !strings.Contains(out, "▸ 6 tools · read 3 · edit 2 · bash 1 · 6.0s") {
		t.Fatalf("summary:\n%s", out)
	}
	if strings.Contains(out, "✓") {
		t.Fatalf("the rows are still shown:\n%s", out)
	}
	if !strings.Contains(out, "All done.") {
		t.Fatal("the answer must stay")
	}
	// the summary sits above the answer, with a blank line between
	lines := strings.Split(out, "\n")
	sum, ans := -1, -1
	for i, ln := range lines {
		if strings.Contains(ln, "▸ 6 tools") {
			sum = i
		}
		if strings.Contains(ln, "All done.") {
			ans = i
		}
	}
	if sum < 0 || ans <= sum {
		t.Fatalf("summary at %d, answer at %d", sum, ans)
	}

	l.SetExpanded("fold:t:t1-0", true)
	open := screenOf(l)
	if !strings.Contains(open, "▾ 6 tools") || strings.Count(open, "✓") != 6 {
		t.Fatalf("expanded:\n%s", open)
	}
	// folding again is idempotent and keeps the expansion
	if n := l.FoldTurns(); n != 0 {
		t.Fatalf("a second pass folded %d", n)
	}
	l.SetExpanded("fold:t:t1-0", false)
	if strings.Contains(screenOf(l), "✓") {
		t.Fatal("collapsing the summary hides the rows again")
	}
}

func TestATurnWithAFailedToolOrJustOneToolDoesNotFold(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 80)
	turn(e, l, 1, []string{"read", "bash", "read"}, 1) // the second fails
	turn(e, l, 2, []string{"read"}, -1)                // one tool only
	if n := l.FoldTurns(); n != 0 {
		t.Fatalf("folded %d turns", n)
	}
	if out := screenOf(l); strings.Count(out, "✓")+strings.Count(out, "×") != 4 {
		t.Fatalf("all four rows stay:\n%s", out)
	}
}

func TestATurnStillRunningOrWithoutAnAnswerDoesNotFold(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 60)
	l.Append(NewUser("u", "go"))
	for i := 0; i < 3; i++ {
		r := e.row(fmt.Sprintf("t%d", i), "read", `{"path":"a"}`)
		r.Start()
		if i < 2 {
			r.End("ok", false, 5, nil)
		}
		l.Append(r) // the last one is still running
	}
	a := NewAssistantText("a", render.NewMarkdown(theme.Charm()))
	a.Finish("answer")
	l.Append(a)
	if n := l.FoldTurns(); n != 0 {
		t.Fatalf("folded a turn with a running tool (%d)", n)
	}
	// finished, but no text after the tools
	l2 := NewList(&st)
	l2.SetSize(100, 60)
	l2.Append(NewUser("u", "go"))
	for i := 0; i < 3; i++ {
		r := e.row(fmt.Sprintf("s%d", i), "read", `{"path":"a"}`)
		r.Start()
		r.End("ok", false, 5, nil)
		l2.Append(r)
	}
	if n := l2.FoldTurns(); n != 0 {
		t.Fatalf("folded a turn with no answer (%d)", n)
	}
}

func TestSeveralTurnsFoldSeparatelyAndNestedCallsAreNotCountedAsTools(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 80)
	turn(e, l, 1, []string{"read", "read"}, -1)
	// a codemode call with two nested calls: one tool, three rows
	l.Append(NewUser("u2", "again"))
	for _, id := range []string{"p", "p/1", "p/2"} {
		name := "read"
		if id == "p" {
			name = "codemode"
		}
		r := e.row(id, name, `{"path":"x","code":"return 1"}`)
		r.Start()
		r.End("ok", false, 10, nil)
		l.Append(r)
	}
	r := e.row("last", "bash", `{"command":"ls"}`)
	r.Start()
	r.End("ok", false, 10, nil)
	l.Append(r)
	a := NewAssistantText("a2", render.NewMarkdown(theme.Charm()))
	a.Finish("second answer")
	l.Append(a)

	if n := l.FoldTurns(); n != 2 {
		t.Fatalf("folded %d turns", n)
	}
	out := screenOf(l)
	if !strings.Contains(out, "2 tools · read 2") || !strings.Contains(out, "2 tools · codemode 1 · bash 1") {
		t.Fatalf("summaries:\n%s", out)
	}
	l.SetExpanded("fold:t:p", true)
	if open := screenOf(l); strings.Count(open, "✓") != 4 { // codemode, its two calls, bash
		t.Fatalf("opening the second turn shows its four rows:\n%s", open)
	}
}

func TestUnfoldAllRemovesTheSummariesAndShowsEveryRow(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 60)
	turn(e, l, 1, []string{"read", "read", "read"}, -1)
	l.FoldTurns()
	l.UnfoldAll()
	out := screenOf(l)
	if strings.Contains(out, "▸") || strings.Count(out, "✓") != 3 {
		t.Fatalf("after unfolding:\n%s", out)
	}
	if n := l.FoldTurns(); n != 1 {
		t.Fatalf("it can fold again: %d", n)
	}
}

func TestExpandAllOpensFoldedTurnsAndTheRailSkipsHiddenRows(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(100, 60)
	turn(e, l, 1, []string{"read", "read"}, -1)
	l.FoldTurns()
	l.ToggleExpandAll()
	if out := screenOf(l); strings.Count(out, "✓") != 2 {
		t.Fatalf("expand all opens the fold:\n%s", out)
	}
	l.ToggleExpandAll()
	out := screenOf(l)
	if strings.Contains(out, "✓") {
		t.Fatalf("folded back:\n%s", out)
	}
	// no stray rail on the blank line between the summary and the answer
	for i, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "▸") {
			next := strings.Split(out, "\n")[i+1]
			if strings.TrimSpace(next) != "" {
				t.Fatalf("a rail runs on below the summary: %q", next)
			}
		}
	}
}
