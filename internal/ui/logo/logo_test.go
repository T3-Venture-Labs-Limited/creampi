package logo

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var looks = map[string]Look{"dark": {}, "light": {Light: true}, "none": {NoColor: true}}

func TestEveryRowIsExactlyTwelveColumns(t *testing.T) {
	for name, l := range looks {
		rows := Rows(l)
		if len(rows) != Height {
			t.Fatalf("%s: %d rows, want %d", name, len(rows), Height)
		}
		for i, r := range rows {
			if w := ansi.StringWidth(r); w != Width {
				t.Errorf("%s: row %d is %d columns: %q", name, i, w, ansi.Strip(r))
			}
		}
	}
}

func TestTheLogoIsTheSameBlocksInEveryLook(t *testing.T) {
	want := Rows(Look{NoColor: true})
	for name, l := range looks {
		for i, r := range Rows(l) {
			if ansi.Strip(r) != want[i] {
				t.Errorf("%s: row %d is %q, want %q", name, i, ansi.Strip(r), want[i])
			}
		}
	}
	if got := strings.Join(want, "\n"); got != "████████████\n █ ██  ██ ▀ \n ▀ ██  ██   \n   ▒▒  ██   \n       ██   " {
		t.Errorf("the logo is\n%s", got)
	}
}

// hasBackground says whether a string sets a background colour: code 48, 40-47 or 100-107. The numbers
// inside a 38;2;r;g;b foreground are not codes, so they are skipped.
func hasBackground(s string) bool {
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 0x1b || i+1 >= len(rs) || rs[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(rs) && rs[j] != 'm' {
			j++
		}
		ps := strings.Split(string(rs[i+2:j]), ";")
		for k := 0; k < len(ps); k++ {
			switch n := ps[k]; {
			case n == "38":
				if k+1 < len(ps) && ps[k+1] == "2" {
					k += 4
				} else {
					k += 2
				}
			case n == "48", len(n) == 2 && n[0] == '4' && n[1] >= '0' && n[1] <= '7', len(n) == 3 && n[:2] == "10" && n[2] >= '0' && n[2] <= '7':
				return true
			}
		}
		i = j
	}
	return false
}

func TestNoCellOfTheFiveRowLogoHasABackground(t *testing.T) {
	for name, l := range looks {
		for i, r := range Rows(l) {
			if hasBackground(r) {
				t.Errorf("%s: row %d has a background: %q", name, i, r)
			}
		}
	}
	if !hasBackground(OneRow(Look{})) {
		t.Error("the one-row logo draws its legs as backgrounds")
	}
}

func TestNoColourDrawsNoCodes(t *testing.T) {
	for _, r := range Rows(Look{NoColor: true}) {
		if strings.Contains(r, "\x1b") {
			t.Errorf("a colour code in %q", r)
		}
	}
	if got := OneRow(Look{NoColor: true}); got != "▀█▀▀█▀" {
		t.Errorf("one row without colour is %q", got)
	}
}

// colours reads the colour code in front of each lit cell of a row.
func cellColours(row string) []string {
	var out []string
	cur := ""
	rs := []rune(row)
	for i := 0; i < len(rs); {
		if rs[i] == 0x1b {
			j := i
			for j < len(rs) && rs[j] != 'm' {
				j++
			}
			code := string(rs[i : j+1])
			if code != "\x1b[m" {
				cur = code
			}
			i = j + 1
			continue
		}
		if rs[i] != ' ' {
			out = append(out, cur)
		} else {
			out = append(out, "")
		}
		i++
	}
	return out
}

// partOf says which part of the logo the cell at column x of row y belongs to.
func partOf(x, y int) string {
	switch {
	case y > 0 && (x >= 3 && x <= 4 || x >= 7 && x <= 8):
		if y <= 2 {
			return "pink"
		}
		return "teal"
	}
	return "cream"
}

func TestEachRowOfEachPartIsOneColour(t *testing.T) {
	for name, l := range map[string]Look{"dark": {}, "light": {Light: true}} {
		for y, r := range Rows(l) {
			colour := map[string]string{} // the colour each part has in this row
			for x, c := range cellColours(r) {
				if c == "" {
					continue
				}
				part := partOf(x, y)
				if prev, ok := colour[part]; ok && prev != c {
					t.Fatalf("%s row %d: the %s changes colour (%q then %q), so a 256-colour terminal would show a seam", name, y, part, prev, c)
				}
				colour[part] = c
			}
		}
	}
}

func TestLegsArePinkAboveAndTealBelow(t *testing.T) {
	rows := Rows(Look{})
	pinkRow, tealRow := cellColours(rows[1])[3], cellColours(rows[3])[3]
	if pinkRow == tealRow || pinkRow == "" || tealRow == "" {
		t.Fatalf("the legs have one colour: %q and %q", pinkRow, tealRow)
	}
	if cellColours(rows[1])[3] != cellColours(rows[2])[3] || cellColours(rows[3])[3] != cellColours(rows[4])[7] {
		t.Error("the pink rows differ, or the teal rows do")
	}
	if !strings.Contains(pinkRow, "247;161;190") || !strings.Contains(tealRow, "101;196;200") {
		t.Errorf("the frosting colours are %q over %q, want #F7A1BE over #65C4C8", pinkRow, tealRow)
	}
}

func TestALightBackgroundGetsCaramelAndDeeperColours(t *testing.T) {
	dark, light := Rows(Look{}), Rows(Look{Light: true})
	if dark[0] == light[0] || dark[1] == light[1] {
		t.Fatal("a light background draws the same colours")
	}
	if !strings.Contains(light[0], "217;160;102") { // #D9A066, the caramel
		t.Errorf("the bar is not caramel on a light background: %q", light[0])
	}
	if !strings.Contains(light[1], "217;102;143") || !strings.Contains(light[3], "46;149;156") { // #D9668F and #2E959C
		t.Errorf("the legs are not the deeper pink and teal: %q %q", light[1], light[3])
	}
}

func TestTheOneRowLogoIsSixCellsWithTheLegsUnderTheBar(t *testing.T) {
	for name, l := range looks {
		got := OneRow(l)
		if w := ansi.StringWidth(got); w != OneRowWidth {
			t.Errorf("%s: %d columns", name, w)
		}
	}
	got := OneRow(Look{})
	if ansi.Strip(got) != "▀▀▀▀▀▀" {
		t.Errorf("one row is %q", ansi.Strip(got))
	}
	if strings.Count(got, "48;") != 2 {
		t.Errorf("the two legs are two backgrounds: %q", got)
	}
	if !strings.Contains(got, "247;161;190") || !strings.Contains(got, "101;196;200") {
		t.Errorf("the legs are not pink and teal: %q", got)
	}
}

func TestBesidePutsTextOnTheSecondToFourthRows(t *testing.T) {
	rows := Beside(Look{NoColor: true}, [3]string{"creampi", "work", "v1"}, 3)
	want := []string{"████████████", " █ ██  ██ ▀    creampi", " ▀ ██  ██      work", "   ▒▒  ██      v1", "       ██   "}
	for i, r := range rows {
		if strings.TrimRight(r, " ") != strings.TrimRight(want[i], " ") {
			t.Errorf("row %d is %q, want %q", i, r, want[i])
		}
	}
}

func TestPixelsAreTwelveByTenWithAFadingFoot(t *testing.T) {
	ps := Pixels(Look{})
	maxX, maxY, faded := 0, 0, 0
	for _, p := range ps {
		maxX, maxY = max(maxX, p.X), max(maxY, p.Y)
		if p.Alpha < 1 {
			faded++
		}
	}
	if maxX != Width-1 || maxY != 2*Height-1 {
		t.Errorf("the grid reaches %d,%d, want %d,%d", maxX, maxY, Width-1, 2*Height-1)
	}
	if faded != 4 { // the ▒▒ cells, two pixels each
		t.Errorf("%d faded pixels, want 4", faded)
	}
	// the top bar is two whole rows of pixels
	bar := 0
	for _, p := range ps {
		if p.Y <= 1 {
			bar++
		}
	}
	if bar != 2*Width {
		t.Errorf("the bar has %d pixels, want %d", bar, 2*Width)
	}
}
