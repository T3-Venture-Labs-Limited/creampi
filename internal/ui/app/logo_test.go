package app

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

const logoTop = "████████████"

func rowsOf(m *Model) []string { return strings.Split(ansi.Strip(screen(m)), "\n") }

func rowWith(rows []string, text string) int {
	for i, r := range rows {
		if strings.Contains(r, text) {
			return i
		}
	}
	return -1
}

func TestTheStartScreenShowsTheLogoWithTheNameVersionAndTaglineBesideIt(t *testing.T) {
	m := landingModel(120, 40)
	rows := rowsOf(m)
	top := rowWith(rows, logoTop)
	if top < 0 {
		t.Fatalf("no logo:\n%s", strings.Join(rows, "\n"))
	}
	for i, want := range map[int]string{1: "creampi", 2: "v" + Version, 3: "a terminal front end for Pi"} {
		if !strings.Contains(rows[top+i], want) {
			t.Errorf("row %d of the logo should say %q: %q", i, want, rows[top+i])
		}
	}
	if strings.Contains(strings.Join(rows, "\n"), "██████╗") {
		t.Error("the block-letter wordmark is still drawn")
	}
}

func TestTheTaglineGoesUnderTheLogoWhenItDoesNotFitBeside(t *testing.T) {
	m := landingModel(40, 40) // 12 + 3 + 27 = 42 does not fit; the tagline alone does
	rows := rowsOf(m)
	top := rowWith(rows, logoTop)
	if top < 0 {
		t.Fatalf("no logo:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[top+1], "creampi") || !strings.Contains(rows[top+2], "v"+Version) {
		t.Errorf("the name and version are beside the logo: %q %q", rows[top+1], rows[top+2])
	}
	if strings.Contains(rows[top+3], "terminal front end") {
		t.Errorf("the tagline is beside the logo at 40 columns: %q", rows[top+3])
	}
	if rowWith(rows[top+5:], "a terminal front end for Pi") < 0 {
		t.Errorf("the tagline is not under the logo:\n%s", strings.Join(rows, "\n"))
	}
	for i, r := range rows {
		if ansi.StringWidth(r) > 40 {
			t.Fatalf("row %d is %d wide", i, ansi.StringWidth(r))
		}
	}
}

func TestOnAShortScreenTheStartScreenKeepsTheNameOnOneLine(t *testing.T) {
	m := landingModel(40, 10)
	out := strings.Join(rowsOf(m), "\n")
	if strings.Contains(out, logoTop) {
		t.Errorf("no room for the logo in 10 rows:\n%s", out)
	}
	if !strings.Contains(out, "creampi") {
		t.Errorf("the name is missing:\n%s", out)
	}
}

func TestTheTerminalsBackgroundDecidesTheLogoColours(t *testing.T) {
	m := landingModel(120, 40)
	dark := m.Render()
	if strings.Contains(dark, "217;160;102") {
		t.Fatal("the charm theme is dark: the logo should not be caramel")
	}
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{255, 255, 255, 255}}) // a light terminal
	light := m.Render()
	if !strings.Contains(light, "217;160;102") {
		t.Errorf("a terminal that reports a white background should get the caramel logo, even with a dark theme")
	}
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{0, 0, 0, 255}})
	if strings.Contains(m.Render(), "217;160;102") {
		t.Error("a terminal that reports a dark background should get the cream logo")
	}
}

func TestWithoutAnAnswerTheThemesBackgroundDecides(t *testing.T) {
	m := landingModel(120, 40)
	if m.logoLook().Light {
		t.Fatal("charm's background is dark")
	}
	m.styles.T.Bg = color.RGBA{250, 250, 250, 255}
	if !m.logoLook().Light {
		t.Error("a light theme background should give the light logo when the terminal has not answered")
	}
}

func TestWithColoursOffTheHeaderLogoShowsItsLegsAsFullBlocks(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 40)
	m.list.Append(chat.NewUser("u1", "a message"))
	head := ansi.Strip(strings.Split(screen(m), "\n")[0])
	if !strings.HasPrefix(head, "▀▀▀▀▀▀ ") {
		t.Fatalf("header %q", head)
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.Ascii})
	head = ansi.Strip(strings.Split(screen(m), "\n")[0])
	if !strings.HasPrefix(head, "▀█▀▀█▀ ") {
		t.Errorf("with colours off the legs are full blocks: %q", head)
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if h := ansi.Strip(strings.Split(screen(m), "\n")[0]); !strings.HasPrefix(h, "▀▀▀▀▀▀ ") {
		t.Errorf("with colours the legs are backgrounds again: %q", h)
	}
}

func TestTheHeaderLogoIsPinkAndTealBackgroundsOnCream(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 40)
	m.list.Append(chat.NewUser("u1", "a message"))
	head := strings.Split(m.Render(), "\n")[0]
	if !strings.Contains(head, "48;2;247;161;190") || !strings.Contains(head, "48;2;101;196;200") {
		t.Errorf("the legs are not a pink and a teal background: %q", head)
	}
}

func TestEveryGoldenSizeStillFitsWithTheLogo(t *testing.T) {
	for _, sz := range [][2]int{{150, 44}, {120, 40}, {100, 30}, {80, 24}, {60, 15}, {40, 10}} {
		m := landingModel(sz[0], sz[1])
		rows := strings.Split(screen(m), "\n")
		if len(rows) != sz[1] {
			t.Errorf("%dx%d: %d rows", sz[0], sz[1], len(rows))
		}
		for i, r := range rows {
			if ansi.StringWidth(r) > sz[0] {
				t.Errorf("%dx%d: row %d is %d wide", sz[0], sz[1], i, ansi.StringWidth(r))
			}
		}
	}
}
