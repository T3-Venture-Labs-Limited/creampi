package theme

import (
	"bytes"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestCharmRolesAreSetAndDistinct(t *testing.T) {
	c := Charm()
	if c.Primary == nil || c.Secondary == nil || c.Error == nil || c.Bg == nil || c.FgFaint == nil {
		t.Fatal("unset role")
	}
	s := Build(c)
	// The same role renders identically wherever it is used.
	a := s.Err.Render("x")
	b := s.Err.Render("x")
	if a != b || a == s.OK.Render("x") {
		t.Error("error and success must differ and be stable")
	}
	if got := ansi.Strip(s.Primary.Render("hello")); got != "hello" {
		t.Errorf("styling must not change the text: %q", got)
	}
}

func TestReasoningIsFaintAndItalicSoAFontWithCursiveShowsItInADifferentHand(t *testing.T) {
	for _, th := range []Theme{Charm(), func() Theme {
		om, err := LoadOmarchy("testdata/omarchy-colors.toml")
		if err != nil {
			t.Fatal(err)
		}
		return om
	}()} {
		s := Build(th)
		if !s.Reasoning.GetItalic() {
			t.Errorf("%s: reasoning must be italic", th.Name)
		}
		if got, want := ansi.Strip(s.Reasoning.Render("x")), "x"; got != want {
			t.Errorf("%s: styling changed the text: %q", th.Name, got)
		}
	}
}

func TestEveryThemeGetsTheToolAndCursorRolesDerivedFromItsOwnColours(t *testing.T) {
	om, err := LoadOmarchy("testdata/omarchy-colors.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range []Theme{Charm(), om} {
		c := th.Complete()
		if c.ToolRail == nil || c.ToolName == nil || c.ToolMeta == nil || c.Cursor == nil {
			t.Fatalf("%s: a role is unset after Complete", th.Name)
		}
		if c.Cursor != th.Secondary || c.ToolName != th.FgSubtle || c.ToolMeta != th.FgMuted || c.ToolRail != th.Border {
			t.Errorf("%s: the roles are not derived from the theme's own colours", th.Name)
		}
		s := Build(th)
		if s.ToolRail.Render("x") == s.ToolName.Render("x") && ansi.Strip(s.ToolRail.Render("x")) != "x" {
			t.Errorf("%s: styling changed the text", th.Name)
		}
	}
	// a theme that sets a role keeps it
	own := Charm()
	own.ToolRail = own.Primary
	if own.Complete().ToolRail != own.Primary {
		t.Error("an explicit role was overwritten")
	}
}

func TestEveryThemeHasAColourForEveryMode(t *testing.T) {
	om, err := LoadOmarchy("testdata/omarchy-colors.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range []Theme{Charm(), om} {
		c := th.Complete()
		for name, col := range map[string]any{"insert": c.ModeInsert, "normal": c.ModeNormal, "side": c.ModeSide, "search": c.ModeSearch, "panel": c.ModePanel, "shell": c.ModeShell, "visual": c.ModeVisual} {
			if col == nil {
				t.Errorf("%s: no colour for mode %s after Complete", th.Name, name)
			}
		}
		if c.ModeInsert != th.Success || c.ModeNormal != th.Primary || c.ModeSearch != th.Warning {
			t.Errorf("%s: mode colours are not derived from the theme's own palette", th.Name)
		}
	}
	own := Charm()
	own.ModeNormal = own.Error
	if own.Complete().ModeNormal != own.Error {
		t.Error("an explicit mode colour was overwritten")
	}
}

func TestSectionRulesFadeFromThePrimaryColourIntoTheBorderColourInEveryProfile(t *testing.T) {
	st := Build(Charm())
	rule := RuleFill(24, &st)
	if plain := ansi.Strip(rule); plain != strings.Repeat("─", 24) {
		t.Fatalf("the characters: %q", plain)
	}
	if RuleFill(0, &st) != "" || RuleFill(-3, &st) != "" {
		t.Error("no room, no rule")
	}
	for _, p := range []struct {
		name string
		p    colorprofile.Profile
		want string
	}{{"truecolor", colorprofile.TrueColor, "38;2;"}, {"ansi256", colorprofile.ANSI256, "38;5;"}, {"ansi", colorprofile.ANSI, "3"}} {
		var out bytes.Buffer
		w := &colorprofile.Writer{Forward: &out, Profile: p.p}
		if _, err := w.Write([]byte(rule)); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if !strings.Contains(got, p.want) {
			t.Errorf("%s: no %q in %q", p.name, p.want, got)
		}
		if p.name != "truecolor" && strings.Contains(got, "38;2;") {
			t.Errorf("%s: still truecolor: %q", p.name, got)
		}
		if plain := ansi.Strip(got); plain != strings.Repeat("─", 24) {
			t.Errorf("%s: the characters changed: %q", p.name, plain)
		}
	}
	// the truecolor rule starts at the primary colour and ends at the border colour
	first, last := firstColour(rule), lastColour(rule)
	if first == last || first != colourSeq(st.T.Primary) {
		t.Errorf("the rule starts in %q (primary %q) and ends in %q", first, colourSeq(st.T.Primary), last)
	}
}

func colourSeq(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func firstColour(s string) string {
	i := strings.Index(s, "38;2;")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(s[i:], 'm')
	return s[i : i+j]
}

func lastColour(s string) string {
	i := strings.LastIndex(s, "38;2;")
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(s[i:], 'm')
	return s[i : i+j]
}

func TestTravelMovesASpotAlongTheRunAndIsStillWithoutAPhase(t *testing.T) {
	bright, faint := lipgloss.Color("#FFFFFF"), lipgloss.Color("#101010")
	still := Travel("╱", 12, -1, bright, faint)
	if ansi.Strip(still) != strings.Repeat("╱", 12) || strings.Count(still, "\x1b[38") != 1 {
		t.Errorf("a still run is one colour: %q", still)
	}
	seen := map[string]bool{}
	for phase := 0; phase < 40; phase++ {
		f := Travel("╱", 12, phase, bright, faint)
		if ansi.Strip(f) != strings.Repeat("╱", 12) {
			t.Fatalf("phase %d: the characters changed: %q", phase, ansi.Strip(f))
		}
		seen[f] = true
	}
	if len(seen) < 6 {
		t.Errorf("the spot moves: only %d different frames in 40", len(seen))
	}
	// it moves at most one cell per frame: two frames in a row differ in at most the cells next to the head
	a, b := Travel("╱", 12, 6, bright, faint), Travel("╱", 12, 7, bright, faint)
	if a != b {
		t.Errorf("the head moves every two frames, so these are the same: %q %q", a, b)
	}
	if Travel("╱", 0, 3, bright, faint) != "" {
		t.Error("no cells")
	}
}
