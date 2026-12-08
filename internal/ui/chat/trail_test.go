package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// longTurn is a turn of 12 finished tool calls with a sentence of text written
// between two of them and a three-paragraph answer at the end.
func longTurn(e *env, width, height int) *List {
	st := e.st
	l := NewList(&st)
	md := render.NewMarkdown(theme.Charm())
	l.SetSize(width, height)
	l.Append(NewUser("u", "why is the build slow?"))
	tools := []struct{ name, args, res string }{
		{"read", `{"path":"Makefile"}`, "all:\n\tgo build ./..."},
		{"grep", `{"pattern":"Spinner","path":"internal"}`, "internal/a.go:3:Spinner\ninternal/b.go:9:Spinner"},
		{"ls", `{"path":"internal"}`, "ui"},
		{"read", `{"path":"go.mod"}`, "module x"},
		{"bash", `{"command":"go build ./..."}`, "ok"},
		{"find", `{"pattern":"*.go"}`, "a.go\nb.go"},
	}
	add := func(i int, tc struct{ name, args, res string }) {
		r := e.row(fmt.Sprintf("t%d", i), tc.name, tc.args)
		r.Start()
		r.End(tc.res, false, 12, nil)
		l.Append(r)
	}
	for i, tc := range tools {
		add(i, tc)
	}
	between := NewAssistantText("mid", md)
	between.Finish("The first reads are done; now the build itself.")
	l.Append(between)
	for i, tc := range tools {
		add(i+6, tc)
	}
	ans := NewAssistantText("ans", md)
	ans.Finish("The build is slow because **cgo** is on.\n\nSecond paragraph about the cause.\n\nThird paragraph with the fix.")
	l.Append(ans)
	return l
}

func TestTheAnswerStandsApartFromTheToolTrail(t *testing.T) {
	e := newEnv()
	for _, w := range []int{100, 160} {
		t.Run(fmt.Sprint(w), func(t *testing.T) { standsApart(t, e, w) })
	}
}

func standsApart(t *testing.T, e *env, w int) {
	{
		l := longTurn(e, w, 80)
		out := ansi.Strip(l.View())
		lines := strings.Split(out, "\n")
		for i, ln := range lines {
			if ansi.StringWidth(ln) > w {
				t.Fatalf("width %d: row %d is %d wide: %q", w, i, ansi.StringWidth(ln), ln)
			}
		}
		var toolRows, rails int
		for _, ln := range lines {
			t := strings.TrimLeft(ln, " ")
			if strings.HasPrefix(t, "│") {
				rails++
			}
			if strings.Contains(t, "✓") {
				toolRows++
			}
		}
		if toolRows != 12 {
			t.Fatalf("width %d: %d tool rows\n%s", w, toolRows, out)
		}
		for _, ln := range lines {
			plain := strings.TrimSpace(ln)
			// the answer has no rail; the text written between tool calls is a note, on the rail behind a mark
			for _, txt := range []string{"The build is slow", "Second paragraph", "Third paragraph"} {
				if strings.Contains(plain, txt) && strings.Contains(ln, "│") {
					t.Fatalf("width %d: %q is drawn on the rail: %q", w, txt, ln)
				}
			}
			if strings.Contains(plain, "The first reads are done") && !strings.HasPrefix(plain, "│ › The first reads are done") {
				t.Fatalf("width %d: the note is not on the rail behind its mark: %q", w, ln)
			}
		}
		golden.RequireEqual(t, []byte(out+"\n"))
	}
}

// Between two neighbouring tool rows the gap line carries the rail; a note between tool calls is on the rail
// too, with no blank line around it, and the rail stops at the answer.
func TestTheRailContinuesThroughTheGapBetweenToolRowsAndNotesButNotAcrossTheAnswer(t *testing.T) {
	e := newEnv()
	l := longTurn(e, 100, 80)
	lines := strings.Split(ansi.Strip(l.View()), "\n")
	at := -1
	for i, ln := range lines {
		if strings.Contains(ln, "The first reads are done") {
			at = i
		}
	}
	if at < 2 {
		t.Fatal("the in-between text is missing")
	}
	// the lines before and after the note carry the rail: the work reads as one block
	for _, i := range []int{at - 1, at + 1} {
		if !strings.HasPrefix(strings.TrimLeft(lines[i], " "), "│") {
			t.Fatalf("the rail stops at the note:\n%q\n%q\n%q", lines[at-1], lines[at], lines[at+1])
		}
	}
	// and the answer, after the last tool row, stands apart with a blank line above it
	ans := -1
	for i, ln := range lines {
		if strings.Contains(ln, "The build is slow") {
			ans = i
		}
	}
	if ans < 2 || strings.TrimSpace(lines[ans-1]) != "" {
		t.Fatalf("the answer needs a blank line above it:\n%q\n%q", lines[ans-1], lines[ans])
	}
	// inside a run of tool rows every line, including the gap, starts with the rail
	first := -1
	for i, ln := range lines {
		if strings.Contains(ln, "read Makefile") {
			first = i
		}
	}
	for i := first; i < first+4; i++ {
		if !strings.HasPrefix(strings.TrimLeft(lines[i], " "), "│") {
			t.Fatalf("line %d lost the rail: %q", i, lines[i])
		}
	}
}
