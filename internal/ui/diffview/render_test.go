package diffview

import (
	"image/color"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func palette() Palette {
	return Palette{
		Faint: lipgloss.NewStyle(), Muted: lipgloss.NewStyle(),
		Add: lipgloss.NewStyle(), Del: lipgloss.NewStyle(), Note: lipgloss.NewStyle(),
		WordAdd: color.RGBA{0, 90, 0, 255}, WordDel: color.RGBA{90, 0, 0, 255}, Match: color.RGBA{90, 90, 0, 255},
	}
}

func plain(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ansi.Strip(r)
	}
	return out
}

// marked returns the text drawn on a background in row, in order.
func marked(row string) []string {
	var out []string
	var cur strings.Builder
	on := false
	rs := []rune(row)
	for i := 0; i < len(rs); {
		if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
				j++
			}
			code := string(rs[i+2 : j])
			if rs[j] == 'm' {
				switch {
				case strings.HasPrefix(code, "48;2;"):
					on = true
				case code == "49" || code == "" || code == "0":
					if on && cur.Len() > 0 {
						out = append(out, cur.String())
						cur.Reset()
					}
					on = false
				}
			}
			i = j + 1
			continue
		}
		if on {
			cur.WriteRune(rs[i])
		}
		i++
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func lines(spec ...string) []Line {
	var out []Line
	o, n := 1, 1
	for _, s := range spec {
		sign, text := rune(s[0]), s[1:]
		l := Line{Sign: sign, Text: text}
		switch sign {
		case Context:
			l.Old, l.New = itoa(o), itoa(n)
			o, n = o+1, n+1
		case Removed:
			l.Old = itoa(o)
			o++
		case Added:
			l.New = itoa(n)
			n++
		}
		out = append(out, l)
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestStopsUnifiedAreLines(t *testing.T) {
	ls := lines(" a", "-b", "+c", " d")
	r := Render(ls, 40, false, palette(), Options{}, nil)
	if len(r.Stops) != 4 || len(r.Rows) != 4 {
		t.Fatalf("stops %d rows %d, want 4 and 4", len(r.Stops), len(r.Rows))
	}
	if r.Stops[1].Old != 1 || r.Stops[1].New != -1 || r.Stops[2].New != 2 || r.Stops[2].Old != -1 {
		t.Fatalf("stops %+v", r.Stops)
	}
}

func TestStopsSplitPairARemovedAndAnAddedLine(t *testing.T) {
	ls := lines(" a", "-b", "+c", " d")
	r := Render(ls, 100, true, palette(), Options{}, nil)
	if len(r.Stops) != 3 || len(r.Rows) != 3 {
		t.Fatalf("stops %d rows %d, want a pair as one stop: 3 and 3", len(r.Stops), len(r.Rows))
	}
	if s := r.Stops[1]; s.Old != 1 || s.New != 2 || s.Line() != 2 {
		t.Fatalf("the pair is %+v; a note belongs to the added line", s)
	}
}

func TestSplitRemovedWithoutAnAddedLineNotesTheRemovedOne(t *testing.T) {
	ls := lines(" a", "-b", " c")
	r := Render(ls, 100, true, palette(), Options{}, nil)
	if s := r.Stops[1]; s.New != -1 || s.Line() != 1 {
		t.Fatalf("stop %+v", s)
	}
}

func TestChangedWordsOnlyTheIdentifier(t *testing.T) {
	ls := lines("-    return readImage(ctx)", "+    return readClipboard(ctx)")
	for _, split := range []bool{false, true} {
		r := Render(ls, 120, split, palette(), Options{Words: true}, nil)
		var got []string
		for _, row := range r.Rows {
			got = append(got, marked(row)...)
		}
		if strings.Join(got, "|") != "readImage|readClipboard" {
			t.Fatalf("split=%v highlighted %q, want only the two identifiers", split, got)
		}
	}
}

func TestChangedWordsOffDrawsNone(t *testing.T) {
	ls := lines("-timeout: 30", "+timeout: 60")
	r := Render(ls, 80, false, palette(), Options{}, nil)
	for _, row := range r.Rows {
		if got := marked(row); len(got) != 0 {
			t.Fatalf("highlighted %q with Words off", got)
		}
	}
}

func TestChangedWordsSkipARewrittenLine(t *testing.T) {
	ls := lines("-foo bar", "+baz qux")
	r := Render(ls, 80, false, palette(), Options{Words: true}, nil)
	for _, row := range r.Rows {
		if got := marked(row); len(got) != 0 {
			t.Fatalf("a wholly rewritten line was highlighted: %q", got)
		}
	}
}

func TestChangedWordsSkipALongLine(t *testing.T) {
	long := strings.Repeat("word ", 90) // 450 characters
	ls := lines("-"+long+"a", "+"+long+"b")
	r := Render(ls, 600, false, palette(), Options{Words: true}, nil)
	for _, row := range r.Rows {
		if got := marked(row); len(got) != 0 {
			t.Fatalf("a line over 400 characters was highlighted")
		}
	}
}

func TestChangedWordsNeedColoursAndKeepRowsTheSameWidth(t *testing.T) {
	ls := lines("-timeout: 30", "+timeout: 60")
	p := palette()
	on := Render(ls, 80, false, p, Options{Words: true}, nil)
	p.WordAdd, p.WordDel = nil, nil
	off := Render(ls, 80, false, p, Options{Words: true}, nil)
	for i := range on.Rows {
		if ansi.StringWidth(on.Rows[i]) != ansi.StringWidth(off.Rows[i]) {
			t.Fatalf("row %d changed width with the highlight", i)
		}
		if ansi.Strip(on.Rows[i]) != ansi.Strip(off.Rows[i]) {
			t.Fatalf("row %d text changed", i)
		}
		if len(marked(off.Rows[i])) != 0 {
			t.Fatalf("no colours were given and row %d has a background", i)
		}
	}
}

func TestChangedWordsKeepSyntaxColours(t *testing.T) {
	ls := lines("-x := 30", "+x := 60")
	p := palette()
	p.Hl = func(s string) string { return "\x1b[38;2;1;2;3m" + s + "\x1b[m" }
	r := Render(ls, 80, false, p, Options{Words: true}, nil)
	row := r.Rows[1]
	if !strings.Contains(row, "\x1b[38;2;1;2;3m") {
		t.Fatalf("the syntax colour is gone: %q", row)
	}
	if got := marked(row); len(got) != 1 || got[0] != "60" {
		t.Fatalf("highlighted %q, want 60", got)
	}
}

func TestWrapShowsEveryCharacterAndKeepsOneStop(t *testing.T) {
	text := strings.Repeat("0123456789", 20) // 200 characters
	ls := lines(" short", "+"+text)
	for _, split := range []bool{false, true} {
		r := Render(ls, 80, split, palette(), Options{Wrap: true}, nil)
		if len(r.Stops) != 2 {
			t.Fatalf("split=%v: %d stops, want 2", split, len(r.Stops))
		}
		s := r.Stops[1]
		if s.Rows < 3 {
			t.Fatalf("split=%v: the long line took %d rows", split, s.Rows)
		}
		var all strings.Builder
		for _, row := range plain(r.Rows) {
			if ansi.StringWidth(row) > 80 {
				t.Fatalf("split=%v: a row is %d wide", split, ansi.StringWidth(row))
			}
		}
		for k := 0; k < s.Rows; k++ {
			row := plain(r.Rows[s.Row+k : s.Row+k+1])[0]
			if k > 0 && !strings.Contains(row, "↪") {
				t.Fatalf("split=%v: continuation row %d has no ↪: %q", split, k, row)
			}
			all.WriteString(strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, row))
		}
		got := all.String()
		if split { // the old side holds the context text, which has no digits
			if !strings.Contains(got, strings.Repeat("0123456789", 20)[:10]) {
				t.Fatalf("split=%v: text is missing", split)
			}
		}
		if !split && !strings.Contains(got, strings.Repeat("0123456789", 20)) {
			t.Fatalf("unified wrap lost characters: %q", got)
		}
	}
}

func TestWrapOffCutsWithAnEllipsis(t *testing.T) {
	ls := lines("+" + strings.Repeat("x", 200))
	r := Render(ls, 40, false, palette(), Options{}, nil)
	if len(r.Rows) != 1 || !strings.HasSuffix(ansi.Strip(r.Rows[0]), "…") {
		t.Fatalf("rows %q", plain(r.Rows))
	}
}

func TestSplitWrapKeepsThePairLevel(t *testing.T) {
	ls := lines("-"+strings.Repeat("a", 150), "+short")
	r := Render(ls, 100, true, palette(), Options{Wrap: true}, nil)
	if len(r.Stops) != 1 || r.Stops[0].Rows < 3 {
		t.Fatalf("stops %+v", r.Stops)
	}
	for i, row := range plain(r.Rows) {
		if ansi.StringWidth(row) != 100 && ansi.StringWidth(row) > 100 {
			t.Fatalf("row %d is %d wide", i, ansi.StringWidth(row))
		}
	}
}

func TestSearchSmartCaseAndMatches(t *testing.T) {
	ls := lines(" SameSite=Lax", " other", "+samesite again", "+SameSite")
	p := palette()
	lower := Render(ls, 60, false, p, Options{Search: "samesite"}, nil)
	if len(lower.Matches) != 3 {
		t.Fatalf("lower case matched %v, want 3 stops", lower.Matches)
	}
	exact := Render(ls, 60, false, p, Options{Search: "SameSite"}, nil)
	if len(exact.Matches) != 2 {
		t.Fatalf("a capital matched %v, want 2 stops", exact.Matches)
	}
	if got := marked(lower.Rows[0]); len(got) != 1 || got[0] != "SameSite" {
		t.Fatalf("marked %q", got)
	}
}

func TestSearchFindsMatchesWithoutColours(t *testing.T) {
	ls := lines(" abc", "+xabcx")
	p := palette()
	p.Match = nil
	r := Render(ls, 60, false, p, Options{Search: "abc"}, nil)
	if len(r.Matches) != 2 {
		t.Fatalf("matches %v", r.Matches)
	}
}

func TestNotesAreDrawnUnderTheirLine(t *testing.T) {
	ls := lines(" a", "+b", " c")
	r := Render(ls, 50, false, palette(), Options{Notes: map[int]string{1: "try the text first?"}}, nil)
	if len(r.Rows) != 4 {
		t.Fatalf("rows %d, want 3 lines and a note", len(r.Rows))
	}
	if s := r.Stops[1]; s.Extra != 1 || !strings.HasPrefix(ansi.Strip(r.Rows[s.Row+s.Rows]), "▎ try the text first?") {
		t.Fatalf("stop %+v rows %q", s, plain(r.Rows))
	}
	if got := r.StopAtRow(2); got != 1 {
		t.Fatalf("the note's row belongs to stop %d, want 1", got)
	}
}

func TestNotesWrapToTheWidth(t *testing.T) {
	ls := lines("+b")
	r := Render(ls, 20, false, palette(), Options{Notes: map[int]string{0: strings.Repeat("word ", 12)}}, nil)
	if r.Stops[0].Extra < 3 {
		t.Fatalf("the note took %d rows", r.Stops[0].Extra)
	}
	for _, row := range plain(r.Rows) {
		if ansi.StringWidth(row) > 20 {
			t.Fatalf("a row is %d wide", ansi.StringWidth(row))
		}
	}
}

func TestTopNotesComeFirstAndHunkZeroStaysAtTheTop(t *testing.T) {
	ls := lines(" a", "+b")
	r := Render(ls, 50, false, palette(), Options{Top: []string{"on the file"}}, []int{0})
	if r.Stops[0].Row != 1 {
		t.Fatalf("the first stop is at row %d, want 1 under the file note", r.Stops[0].Row)
	}
	if r.HunkRows[0] != 0 || r.HunkStops[0] != 0 {
		t.Fatalf("hunk 0 at row %d stop %d", r.HunkRows[0], r.HunkStops[0])
	}
}

func TestHunkMarksGiveRowsAndStops(t *testing.T) {
	ls := []Line{
		{Sign: Context, Old: "1", New: "1", Text: "a"},
		{Sign: Added, New: "2", Text: "b"},
		{Sign: Gap},
		{Sign: Context, Old: "9", New: "10", Text: "c"},
		{Sign: Removed, Old: "10", Text: "d"},
	}
	for _, split := range []bool{false, true} {
		r := Render(ls, 80, split, palette(), Options{}, []int{0, 2})
		if len(r.HunkRows) != 2 || len(r.HunkStops) != 2 {
			t.Fatalf("split=%v: %+v", split, r)
		}
		if r.HunkRows[0] != 0 || r.HunkRows[1] != 2 {
			t.Fatalf("split=%v: rows %v, want 0 and 2 (the gap's row)", split, r.HunkRows)
		}
		if r.HunkStops[0] != 0 || r.HunkStops[1] != 2 {
			t.Fatalf("split=%v: stops %v, want 0 and 2 (the first line after the gap)", split, r.HunkStops)
		}
	}
}

func TestUnderlayPadsAndKeepsTheBackgroundAfterResets(t *testing.T) {
	row := "\x1b[38;2;1;2;3mab\x1b[mcd"
	got := Underlay(row, 8, color.RGBA{1, 2, 3, 255}, true)
	if ansi.StringWidth(got) != 8 {
		t.Fatalf("width %d, want 8", ansi.StringWidth(got))
	}
	bg := "\x1b[48;2;1;2;3m\x1b[1m"
	if !strings.HasPrefix(got, bg) {
		t.Fatalf("no background first: %q", got)
	}
	if !strings.Contains(got, "\x1b[m"+bg) {
		t.Fatalf("the background was not drawn again after the reset: %q", got)
	}
	// the numbers of a 24-bit colour are not resets
	if strings.Count(got, bg) != 2 {
		t.Fatalf("background drawn %d times: %q", strings.Count(got, bg), got)
	}
}

func TestClearsBackgroundReadsColourCodes(t *testing.T) {
	cases := map[string]bool{"": true, "0": true, "49": true, "1;0": true, "38;2;0;49;0": false, "38;5;49": false, "1;4": false, "48;2;1;2;3": false}
	for code, want := range cases {
		if got := clearsBackground(code); got != want {
			t.Errorf("clearsBackground(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestChangedWordsWhenALineOnlyGainsWords(t *testing.T) {
	ls := lines("-func B() {}", "+func B() { println(1) }")
	r := Render(ls, 80, false, palette(), Options{Words: true}, nil)
	if got := marked(r.Rows[0]); len(got) != 0 {
		t.Fatalf("the removed line has nothing to mark: %q", got)
	}
	got := marked(r.Rows[1])
	if len(got) != 1 || strings.TrimSpace(got[0]) != "println(1)" {
		t.Fatalf("the added line marks %q, want println(1)", got)
	}
}

func TestANoteOnTheRemovedLineShowsUnderAPair(t *testing.T) {
	ls := lines(" a", "-b", "+c", " d")
	for _, idx := range []int{1, 2} { // the removed line or the added one
		r := Render(ls, 100, true, palette(), Options{Notes: map[int]string{idx: "why"}}, nil)
		if s := r.Stops[1]; s.Extra != 1 {
			t.Fatalf("note on line %d: stop %+v", idx, s)
		}
	}
	both := Render(ls, 100, true, palette(), Options{Notes: map[int]string{1: "one", 2: "two"}}, nil)
	if s := both.Stops[1]; s.Extra != 2 {
		t.Fatalf("two notes on a pair: %+v", s)
	}
}
