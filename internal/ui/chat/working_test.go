package chat

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func workingRow(e *env) *Working {
	start := e.now
	e.now = e.now.Add(3 * time.Second)
	return NewWorking(e.clock, start)
}

func TestTheWorkingRowCyclesGlyphsOnlyWhenTheClockTicks(t *testing.T) {
	e := newEnv()
	w := workingRow(e)
	first := strings.Join(w.Render(80, &e.st, false), "\n")
	if again := strings.Join(w.Render(80, &e.st, false), "\n"); again != first {
		t.Fatal("the row changed without a tick")
	}
	changed := false
	for i := 0; i < 8; i++ {
		e.clock.Tick()
		if strings.Join(w.Render(80, &e.st, false), "\n") != first {
			changed = true
		}
	}
	if !changed {
		t.Fatal("eight ticks did not change the row")
	}
	// the row is ten glyphs, the word and the timer, and never wider than asked
	plain := ansi.Strip(strings.Join(w.Render(80, &e.st, false), "\n"))
	glyphs, rest, _ := strings.Cut(plain, " ")
	if len([]rune(glyphs)) != ScrambleWidth || !strings.HasPrefix(rest, "Working") || !strings.HasSuffix(rest, "3s") {
		t.Fatalf("row %q", plain)
	}
	for _, r := range glyphs {
		if !strings.ContainsRune(string(scrambleRunes), r) {
			t.Fatalf("%q is not one of the cycling glyphs", r)
		}
	}
	if ansi.StringWidth(w.Render(8, &e.st, false)[0]) > 8 {
		t.Fatal("wider than the width given")
	}
}

func TestEveryGlyphPositionChangesAtItsOwnRate(t *testing.T) {
	e := newEnv()
	changes := make([]int, ScrambleWidth)
	prev := []rune(ansi.Strip(e.clock.Scramble()))
	for f := 0; f < 120; f++ {
		e.clock.Tick()
		cur := []rune(ansi.Strip(e.clock.Scramble()))
		for i := range cur {
			if cur[i] != prev[i] {
				changes[i]++
			}
		}
		prev = cur
	}
	// position 0 refreshes every 2 ticks, position 1 every 4, position 2 every 6
	if !(changes[0] > changes[1] && changes[1] > changes[2]) {
		t.Fatalf("changes per position %v: the first three should slow down", changes)
	}
	if changes[0] > 60 || changes[0] < 30 {
		t.Fatalf("the fastest position changed %d times in 120 ticks (10 fps means about 60 steps, some land on the same glyph)", changes[0])
	}
}

func TestReducedMotionKeepsTheWorkingRowStatic(t *testing.T) {
	e := newEnv()
	e.clock.Reduced = true
	w := workingRow(e)
	a := ansi.Strip(strings.Join(w.Render(80, &e.st, false), "\n"))
	for i := 0; i < 20; i++ {
		e.clock.Tick()
	}
	if b := ansi.Strip(strings.Join(w.Render(80, &e.st, false), "\n")); a != b || a != "● Working… 3s" {
		t.Fatalf("static row %q then %q", a, b)
	}
	if e.clock.Scramble() != "" {
		t.Fatal("no scramble under reduced motion")
	}
}

func TestTheWorkingRowRendersInTrueColourAnd256ColoursWithoutGarbage(t *testing.T) {
	e := newEnv()
	w := workingRow(e)
	row := strings.Join(w.Render(80, &e.st, false), "\n")
	for _, p := range []struct {
		name string
		p    colorprofile.Profile
		want string
	}{{"truecolor", colorprofile.TrueColor, "38;2;"}, {"ansi256", colorprofile.ANSI256, "38;5;"}, {"ascii", colorprofile.Ascii, ""}} {
		t.Run(p.name, func(t *testing.T) {
			var out bytes.Buffer
			cw := &colorprofile.Writer{Forward: &out, Profile: p.p}
			if _, err := cw.Write([]byte(row)); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if p.want != "" && !strings.Contains(got, p.want) {
				t.Errorf("no %s in %q", p.want, got)
			}
			if p.name != "truecolor" && strings.Contains(got, "38;2;") {
				t.Errorf("still truecolor: %q", got)
			}
			if p.name == "ascii" && strings.Contains(got, "\x1b[38") {
				t.Errorf("colour in a terminal without colour: %q", got)
			}
			if plain := ansi.Strip(got); plain != ansi.Strip(row) {
				t.Errorf("the characters changed: %q vs %q", plain, ansi.Strip(row))
			}
		})
	}
}

func TestWorkingRowGoldenAtThreeFrames(t *testing.T) {
	e := newEnv()
	w := workingRow(e)
	var sb strings.Builder
	for _, f := range []int{0, 5, 10} {
		for e.clock.frame < f {
			e.clock.Tick()
		}
		fmt.Fprintf(&sb, "frame %2d  %s\n", f, ansi.Strip(strings.Join(w.Render(80, &e.st, false), "\n")))
	}
	golden.RequireEqual(t, []byte(sb.String()))
}
