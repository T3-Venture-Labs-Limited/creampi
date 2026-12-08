package theme

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/exp/golden"
)

func fixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/omarchy-colors.toml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFixtureMapsOntoRoles(t *testing.T) {
	got, err := FromColors(ParseColors(fixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	for role, want := range map[string]string{
		"primary": "#7aa2f7", "secondary": "#bb9af7", "fg": "#c0caf5", "bg": "#1a1b26",
		"error": "#f7768e", "warning": "#e0af68", "success": "#9ece6a", "border": "#414868",
	} {
		var have string
		switch role {
		case "primary":
			have = Hex(got.Primary)
		case "secondary":
			have = Hex(got.Secondary)
		case "fg":
			have = Hex(got.Fg)
		case "bg":
			have = Hex(got.Bg)
		case "error":
			have = Hex(got.Error)
		case "warning":
			have = Hex(got.Warning)
		case "success":
			have = Hex(got.Success)
		case "border":
			have = Hex(got.Border)
		}
		if have != want {
			t.Errorf("%s: got %s want %s", role, have, want)
		}
	}
	if got.Name != "omarchy" {
		t.Errorf("name %q", got.Name)
	}
}

func TestPartialFileKeepsDefaultsForMissingRoles(t *testing.T) {
	got, err := FromColors(ParseColors("accent = \"#112233\"\nred = \"not-a-colour\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if Hex(got.Primary) != "#112233" {
		t.Fatalf("primary %s", Hex(got.Primary))
	}
	if Hex(got.Error) != Hex(Charm().Error) {
		t.Fatal("a malformed colour must keep the default, not break the theme")
	}
	if _, err := FromColors(ParseColors("nothing useful here")); err == nil {
		t.Fatal("a file with no colours should be an error")
	}
}

func TestParseColorsIgnoresNoise(t *testing.T) {
	m := ParseColors("# comment\n\n[section]\nmode = \"dark\"\nbad line\naccent = \"#abcdef\" # trailing\nn = 5\n")
	if m["mode"] != "dark" || m["accent"] != "#abcdef" || m["n"] != "5" {
		t.Fatalf("%v", m)
	}
}

func TestMissingFileFallsBackWithAnExplanation(t *testing.T) {
	th, note := ByName("omarchy", filepath.Join(t.TempDir(), "nope.toml"), "")
	if th.Name != "charm" || !strings.Contains(note, "unavailable") || !strings.Contains(note, "charm") {
		t.Fatalf("%s %q", th.Name, note)
	}
	if th, note := ByName("charm", "", ""); th.Name != "charm" || note != "" {
		t.Fatal("charm needs no note")
	}
	if _, note := ByName("neon", "", ""); !strings.Contains(note, "unknown theme") {
		t.Fatalf("note %q", note)
	}
}

// Gradients use truecolor where the terminal has it and the nearest of 256
// colours otherwise; the characters themselves never change.
func TestGradientRendersInTruecolorAndANSI256(t *testing.T) {
	st := Build(Charm())
	stops := lipgloss.Blend1D(6, st.T.Primary, st.T.FgFaint)
	var sb strings.Builder
	for _, c := range stops {
		sb.WriteString(lipgloss.NewStyle().Foreground(c).Render("╱"))
	}
	for _, p := range []struct {
		name string
		p    colorprofile.Profile
		want string
	}{{"truecolor", colorprofile.TrueColor, "38;2;"}, {"ansi256", colorprofile.ANSI256, "38;5;"}} {
		t.Run(p.name, func(t *testing.T) {
			var out bytes.Buffer
			w := &colorprofile.Writer{Forward: &out, Profile: p.p}
			if _, err := w.Write([]byte(sb.String())); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if !strings.Contains(got, p.want) {
				t.Errorf("no %s in %q", p.want, got)
			}
			if p.name == "ansi256" && strings.Contains(got, "38;2;") {
				t.Errorf("ansi256 output still has truecolor: %q", got)
			}
			if strings.Count(got, "╱") != 6 {
				t.Errorf("glyphs changed")
			}
			golden.RequireEqual(t, []byte(strings.ReplaceAll(got, "\x1b", "<ESC>")+"\n"))
		})
	}
}
