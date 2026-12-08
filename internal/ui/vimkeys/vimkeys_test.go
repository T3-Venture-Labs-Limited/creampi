package vimkeys

import (
	"strings"
	"testing"
)

// run feeds keys to a parser and returns what each one did.
func run(p *Parser, keys ...string) []Result {
	var out []Result
	for _, k := range keys {
		out = append(out, p.Key(k))
	}
	return out
}

func last(rs []Result) Result { return rs[len(rs)-1] }

func TestEveryKeyOfTheChatTranscriptRequirementMeansWhatItSays(t *testing.T) {
	for _, c := range []struct {
		keys []string
		want Action
	}{
		// motions
		{[]string{"h"}, Left}, {[]string{"left"}, Left},
		{[]string{"j"}, Down}, {[]string{"down"}, Down},
		{[]string{"k"}, Up}, {[]string{"up"}, Up},
		{[]string{"l"}, Right}, {[]string{"right"}, Right},
		{[]string{"w"}, WordForward}, {[]string{"b"}, WordBack},
		{[]string{"0"}, LineStart}, {[]string{"$"}, LineEnd},
		{[]string{"g", "g"}, FirstLine}, {[]string{"G"}, LastLine},
		{[]string{"ctrl+d"}, HalfPageDown}, {[]string{"ctrl+u"}, HalfPageUp},
		{[]string{"pgdown"}, PageDown}, {[]string{"pgup"}, PageUp},
		{[]string{"J"}, NextItem}, {[]string{"K"}, PrevItem},
		// folding and the rest
		{[]string{"space"}, ToggleFold}, {[]string{"enter"}, OpenPopup}, {[]string{"p"}, OpenPopup},
		{[]string{"z", "R"}, ExpandAll}, {[]string{"z", "M"}, CollapseAll},
		{[]string{"o"}, Open}, {[]string{"O"}, OpenList},
		{[]string{"g", "x"}, OpenLink}, {[]string{"g", "f"}, OpenFile},
		{[]string{"i"}, ToEditor}, {[]string{"a"}, ToEditor}, {[]string{"esc"}, Escape},
		{[]string{"ctrl+w", "l"}, FocusRight}, {[]string{"ctrl+w", "h"}, FocusLeft},
		// selecting and yanking
		{[]string{"v"}, Visual}, {[]string{"V"}, VisualLine},
		{[]string{"y", "y"}, YankLine}, {[]string{"y", "i", "p"}, YankParagraph}, {[]string{"Y"}, YankItem},
	} {
		var p Parser
		rs := run(&p, c.keys...)
		if got := last(rs); got.Act != c.want || got.Dropped || got.Pending {
			t.Errorf("%v: %v (dropped %v pending %v), want %v", c.keys, got.Act, got.Dropped, got.Pending, c.want)
		}
		if p.Pending() != "" {
			t.Errorf("%v: still pending %q", c.keys, p.Pending())
		}
	}
}

func TestAPrefixWaitsAndShowsWhatIsPending(t *testing.T) {
	for _, c := range []struct {
		keys    []string
		pending string
	}{
		{[]string{"g"}, "g"}, {[]string{"z"}, "z"}, {[]string{"y"}, "y"}, {[]string{"ctrl+w"}, "ctrl+w"}, {[]string{"y", "i"}, "yi"},
	} {
		var p Parser
		rs := run(&p, c.keys...)
		if r := last(rs); !r.Pending || r.Act != None || r.Dropped {
			t.Errorf("%v: %+v, want pending", c.keys, r)
		}
		if p.Pending() != c.pending {
			t.Errorf("%v: pending %q, want %q", c.keys, p.Pending(), c.pending)
		}
	}
}

func TestAKeyThatDoesNotCompleteACommandDropsTheWholeRunWithoutEffect(t *testing.T) {
	for _, keys := range [][]string{
		{"g", "q"}, {"g", "j"}, {"z", "a"}, {"z", "z"}, {"y", "j"}, {"y", "w"}, {"y", "i", "w"}, {"y", "i", "x"}, {"ctrl+w", "j"}, {"ctrl+w", "x"},
		{"g", "G"}, {"y", "Y"}, {"z", "r"},
	} {
		var p Parser
		rs := run(&p, keys...)
		if r := last(rs); !r.Dropped || r.Act != None || r.Pending {
			t.Errorf("%v: %+v, want dropped with no effect", keys, r)
		}
		if p.Pending() != "" {
			t.Errorf("%v: pending %q after a dropped run", keys, p.Pending())
		}
		// and the parser is usable at once
		if r := p.Key("j"); r.Act != Down {
			t.Errorf("%v then j: %+v", keys, r)
		}
	}
}

func TestEscWhileACommandIsPendingCancelsItAndNeverLeavesTheChat(t *testing.T) {
	for _, prefix := range [][]string{{"g"}, {"z"}, {"y"}, {"y", "i"}, {"ctrl+w"}} {
		var p Parser
		run(&p, prefix...)
		r := p.Key("esc")
		if !r.Dropped || r.Act != None {
			t.Errorf("%v then esc: %+v, want the command cancelled", prefix, r)
		}
		if p.Pending() != "" {
			t.Errorf("%v then esc: still pending %q", prefix, p.Pending())
		}
		// a second esc is the one that means "leave"
		if r := p.Key("esc"); r.Act != Escape {
			t.Errorf("%v, esc, esc: %+v, want Escape", prefix, r)
		}
	}
}

func TestYWhileSelectingYanksAtOnceAndOtherwiseWaits(t *testing.T) {
	p := Parser{Selecting: true}
	if r := p.Key("y"); r.Act != YankSelection || r.Pending {
		t.Fatalf("y while selecting: %+v", r)
	}
	if p.Pending() != "" {
		t.Fatal("nothing pending after a yank")
	}
	p.Selecting = false
	if r := p.Key("y"); !r.Pending {
		t.Fatalf("y with no selection waits: %+v", r)
	}
}

func TestMotionsAreMotionsAndCommandsAreNot(t *testing.T) {
	for _, a := range []Action{Left, Down, Up, Right, WordForward, WordBack, LineStart, LineEnd, FirstLine, LastLine, HalfPageDown, HalfPageUp, PageDown, PageUp, NextItem, PrevItem, NextText, PrevText, NextAnswer, PrevAnswer, NextPrompt, PrevPrompt} {
		if !a.IsMotion() {
			t.Errorf("%v should be a motion", a)
		}
	}
	for _, a := range []Action{None, Visual, VisualLine, YankSelection, YankLine, YankParagraph, YankItem, ToggleFold, ExpandAll, CollapseAll, Open, OpenLink, OpenFile, OpenList, ToEditor, Escape, FocusRight, FocusLeft, Outline} {
		if a.IsMotion() {
			t.Errorf("%v should not be a motion", a)
		}
	}
}

func TestKeysThatMeanNothingHereDoNothing(t *testing.T) {
	var p Parser
	for _, k := range []string{"x", "q", "e", "f", "d", "u", "n", "N", "/", "?", "1", "5", "tab", "ctrl+x", "alt+j", "F"} {
		if r := p.Key(k); r.Act != None || r.Pending || r.Dropped {
			t.Errorf("%q: %+v, want nothing", k, r)
		}
	}
}

func TestEveryActionHasAName(t *testing.T) {
	for a := None; a <= FocusLeft; a++ {
		if a.String() == "" || strings.Contains(a.String(), " ") {
			t.Errorf("action %d has name %q", a, a.String())
		}
	}
}

func TestTheJumpKeysAreThreeSizesOfOneMoveAndGOIsTheOutline(t *testing.T) {
	for key, want := range map[string]Action{")": NextText, "(": PrevText, "]": NextAnswer, "[": PrevAnswer, "}": NextPrompt, "{": PrevPrompt} {
		var p Parser
		if r := p.Key(key); r.Act != want || r.Pending || r.Dropped {
			t.Errorf("%q: %+v, want %v", key, r, want)
		}
		if !want.IsMotion() {
			t.Errorf("%v extends a selection", want)
		}
	}
	var p Parser
	if r := p.Key("g"); !r.Pending {
		t.Fatalf("g waits: %+v", r)
	}
	if r := p.Key("O"); r.Act != Outline || r.Pending {
		t.Errorf("gO: %+v", r)
	}
	if Outline.IsMotion() {
		t.Error("the outline is a window, not a motion")
	}
	// the half-typed command is cancelled by esc and by a key that does not finish it
	p = Parser{}
	p.Key("g")
	if r := p.Key("o"); !r.Dropped {
		t.Errorf("go is not a command: %+v", r)
	}
}
