package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func lines(n int) string {
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "out %d\n", i)
	}
	return sb.String()
}

func TestDensityDecidesHowMuchOfEachToolShows(t *testing.T) {
	e := newEnv()
	read := e.row("r", "read", `{"path":"a.txt"}`)
	read.Start()
	read.End(lines(30), false, 1, nil)
	bash := e.row("b", "bash", `{"command":"make"}`)
	bash.Start()
	bash.End(lines(30), false, 1, nil)
	bad := e.row("x", "read", `{"path":"nope"}`)
	bad.Start()
	bad.End("ENOENT: no such file", true, 1, nil)

	count := func(r *ToolRow, d Density) int {
		e.clock.Density = d
		return len(r.Render(80, &e.st, false)) - 1 // without the header
	}
	// compact: no body for a successful read, a short tail of a command
	if n := count(read, Compact); n != 0 {
		t.Errorf("compact read body: %d lines", n)
	}
	if n := count(bash, Compact); n != 3+1 { // three lines and the hint above them
		t.Errorf("compact bash body: %d", n)
	}
	// balanced: no body for a read, ten lines and the hint for a command
	if n := count(read, Balanced); n != 0 {
		t.Errorf("balanced read body: %d lines", n)
	}
	if n := count(bash, Balanced); n != 10+1 {
		t.Errorf("balanced bash body: %d", n)
	}
	// verbose: twenty lines of everything
	if n := count(read, Verbose); n != 20+1 {
		t.Errorf("verbose read body: %d", n)
	}
	if n := count(bash, Verbose); n != 20+1 {
		t.Errorf("verbose bash body: %d", n)
	}
	// a failure is never hidden, whatever the density
	for _, d := range []Density{Compact, Balanced, Verbose} {
		e.clock.Density = d
		if got := ansi.Strip(strings.Join(bad.Render(80, &e.st, false), "\n")); !strings.Contains(got, "ENOENT") {
			t.Errorf("%s: the error is hidden:\n%s", d, got)
		}
	}
	// expanding a row shows it whole at any density
	e.clock.Density = Compact
	if n := len(read.Render(80, &e.st, true)); n != 1+30 {
		t.Errorf("an expanded row at compact: %d lines", n)
	}
}

func TestParseDensityFallsBackToBalanced(t *testing.T) {
	for in, want := range map[string]Density{"compact": Compact, "verbose": Verbose, "balanced": Balanced, "": Balanced, "loud": Balanced} {
		if got := ParseDensity(in); got != want {
			t.Errorf("%q → %s, want %s", in, got, want)
		}
	}
}

// Expand-all opens every tool row; pressing it again folds them back to the
// density setting, however many were opened by hand in between.
func TestExpandAllOpensEveryToolRowAndFoldingBackIgnoresWhatWasOpenedByHand(t *testing.T) {
	e := newEnv()
	st := e.st
	l := NewList(&st)
	l.SetSize(80, 200)
	for _, id := range []string{"a", "b", "c"} {
		r := e.row(id, "bash", `{"command":"make"}`)
		r.Start()
		r.End(lines(30), false, 1, nil)
		l.Append(r)
	}
	user := NewUser("u", "hello")
	l.Append(user)
	folded := func() int { return strings.Count(ansi.Strip(l.View()), "more lines") }
	if folded() != 3 {
		t.Fatalf("setup: three folded rows, got %d", folded())
	}

	l.SetExpanded("t:a", true) // opened by hand
	if folded() != 2 {
		t.Fatalf("one row opened by hand: %d folded", folded())
	}
	if !l.ToggleExpandAll() || folded() != 0 {
		t.Fatalf("expand all: %d rows still folded", folded())
	}
	if l.Expanded("u") {
		t.Error("a message is not a tool row: expand-all leaves it alone")
	}
	// space on one row folds just that one, on top of expand-all
	l.SetExpanded("t:b", false)
	if folded() != 1 || l.Expanded("t:b") {
		t.Fatalf("one row folded by hand while all are open: %d folded", folded())
	}
	if l.ToggleExpandAll() || folded() != 3 {
		t.Fatalf("fold back: %d folded, want all three (the hand-opened row too)", folded())
	}
}
