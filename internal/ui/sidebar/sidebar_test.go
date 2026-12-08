package sidebar

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func styles() *theme.Styles { s := theme.Build(theme.Charm()); return &s }

func sample() Data {
	return Data{
		Tall: true, Title: "auth refactor",
		Sections: []Section{{Title: "Changes", Cmd: "/diff", Entries: []Entry{
			{Ref: "view:diff", Label: "changes", Totals: []Badge{{"2 changed", KindModified}, {"1 new", KindAdded}}},
			{Label: "a.go", Lead: "M", Kind: KindModified}, {Label: "b.md", Lead: "A", Kind: KindAdded},
		}}},
	}
}

func TestSidebarGolden(t *testing.T) {
	st := styles()
	golden.RequireEqual(t, []byte(ansi.Strip(Render(sample(), 32, 28, st))))
	short := sample()
	short.Tall = false
	got := ansi.Strip(Render(short, 32, 8, st))
	if strings.Contains(got, "◆") {
		t.Fatal("short sidebar should use the smaller logo")
	}
	if !strings.HasPrefix(got, " creampi") {
		t.Fatalf("logo: %q", strings.Split(got, "\n")[0])
	}
}

func TestTheSidebarShowsNothingTheModeLineShows(t *testing.T) {
	d := sample()
	d.Version, d.Profile = "0.1.0-dev", "work"
	d.Lines = []Line{{Text: "⌥ dev-152 · 3 worktrees"}}
	out := ansi.Strip(Render(d, 32, 40, styles()))
	for _, not := range []string{"folder", "model", "⎇", "tok/s", "$", "%", "◇"} {
		if strings.Contains(out, not) {
			t.Errorf("%q is on the mode line and must not be here:\n%s", not, out)
		}
	}
	if !strings.Contains(out, "⌥ dev-152 · 3 worktrees") {
		t.Errorf("the worktree line stays, under the session's name:\n%s", out)
	}
	rows := strings.Split(out, "\n")
	name, wt := -1, -1
	for i, ln := range rows {
		if strings.Contains(ln, "auth refactor") {
			name = i
		}
		if strings.Contains(ln, "⌥ dev-152") {
			wt = i
		}
	}
	if name < 0 || wt != name+1 {
		t.Errorf("the worktree line is right under the name (name %d, line %d)", name, wt)
	}
}

func TestTitleWrapsToTwoLines(t *testing.T) {
	d := sample()
	d.Title = "a very long session title that cannot fit on one sidebar line at all"
	got := ansi.Strip(Render(d, 32, 20, styles()))
	n := 0
	for _, ln := range strings.Split(got, "\n") {
		if strings.Contains(ln, "session") || strings.Contains(ln, "title") || strings.Contains(ln, "cannot") || strings.Contains(ln, "sidebar") {
			n++
		}
	}
	if n < 2 || n > 3 {
		t.Fatalf("title lines %d:\n%s", n, got)
	}
}

func TestEmptySectionsAreOmittedAndSelectionMarksTheTotalsLineAndTheEntry(t *testing.T) {
	d := sample()
	d.Sections = append(d.Sections, Section{Title: "Skills"})
	d.Focused, d.Sel = true, 0
	got := ansi.Strip(Render(d, 32, 30, styles()))
	if strings.Contains(got, "Skills") {
		t.Fatal("empty section shown")
	}
	if !strings.Contains(got, "▸ 2 changed · 1 new") {
		t.Fatalf("the totals line is selectable:\n%s", got)
	}
	d.Sel = 2
	if got := ansi.Strip(Render(d, 32, 30, styles())); !strings.Contains(got, "▸ A b.md") {
		t.Fatalf("selection:\n%s", got)
	}
	if n := len(Flat(sample())); n != 3 {
		t.Errorf("the totals line and the two files are selectable: %d", n)
	}
}

func TestASectionRuleEndsWithTheCommandThatOpensItsFullView(t *testing.T) {
	out := strings.Split(ansi.Strip(Render(sample(), 32, 40, styles())), "\n")
	var rule string
	for _, ln := range out {
		if strings.HasPrefix(strings.TrimSpace(ln), "Changes") {
			rule = strings.TrimRight(ln, " ")
		}
	}
	if !strings.HasSuffix(rule, " /diff") || !strings.Contains(rule, "──") || ansi.StringWidth(rule) != 32 {
		t.Errorf("rule %q (%d wide)", rule, ansi.StringWidth(rule))
	}
	// with no room for the command it is left out and the rule still runs to the edge
	narrow := Rule("Diagnostics", "/problems", 14, styles())
	if p := ansi.Strip(narrow); strings.Contains(p, "/problems") || ansi.StringWidth(p) != 14 {
		t.Errorf("%q", p)
	}
}

func TestTheTotalsLineHasEachPartInItsColour(t *testing.T) {
	st := styles()
	d := Data{Sections: []Section{{Title: "Diagnostics", Cmd: "/problems", Entries: []Entry{
		{Ref: "view:problems", Totals: []Badge{{"5 errors", KindError}, {"10 warnings", KindWarning}}},
	}}}}
	lines, _ := build(d, 40, st)
	out := strings.Join(lines, "\n")
	if !strings.Contains(out, st.Err.Render("5 errors")) || !strings.Contains(out, st.Warn.Render("10 warnings")) {
		t.Errorf("errors red and warnings yellow:\n%q", out)
	}
	if !strings.Contains(ansi.Strip(out), "5 errors · 10 warnings") {
		t.Errorf("the parts are joined by a dot:\n%s", ansi.Strip(out))
	}
}

func TestSidebarShowsTheVersionUnderTheNameAndRulesTheTitles(t *testing.T) {
	d := sample()
	d.Version = "0.1.0-dev"
	out := strings.Split(ansi.Strip(Render(d, 24, 40, styles())), "\n")
	if strings.TrimSpace(out[0]) != "creampi" || !strings.HasSuffix(strings.TrimSpace(out[1]), "v0.1.0-dev") {
		t.Fatalf("a 24-column sidebar is too narrow for the logo: it shows the name, then the profile and version: %q", out[:3])
	}
	var rule string
	for _, ln := range out {
		if strings.HasPrefix(strings.TrimSpace(ln), "Changes") {
			rule = ln
		}
	}
	if !strings.HasSuffix(strings.TrimRight(rule, " "), "/diff") || ansi.StringWidth(strings.TrimRight(rule, " ")) != 24 {
		t.Errorf("the title's rule should run to the edge: %q (%d)", rule, ansi.StringWidth(strings.TrimRight(rule, " ")))
	}
}

func TestNarrowSidebarShowsTheLogoBetweenTwoBandsWithTheNameProfileAndVersion(t *testing.T) {
	d := sample()
	d.Version = "0.1.0-dev"
	d.Profile = "work"
	d.Look = logo.Look{NoColor: true}
	out := strings.Split(ansi.Strip(Render(d, 34, 40, styles())), "\n")
	if !strings.Contains(out[0], "╱╱╱╱") || strings.TrimSpace(out[1]) != "" {
		t.Errorf("a band, then a blank row: %q %q", out[0], out[1])
	}
	for i, want := range logo.Rows(d.Look) {
		if !strings.HasPrefix(strings.TrimLeft(out[i+2], " "), strings.TrimRight(want, " ")) && !strings.Contains(out[i+2], strings.TrimSpace(want)) {
			t.Errorf("logo row %d: %q, want %q", i, out[i+2], want)
		}
	}
	for row, text := range map[int]string{3: "creampi", 4: "work", 5: "v0.1.0-dev"} {
		if !strings.Contains(out[row], text) {
			t.Errorf("row %d does not name %q beside the logo: %q", row, text, out[row])
		}
	}
	if strings.TrimSpace(out[7]) != "" || !strings.Contains(out[8], "╱╱╱╱") {
		t.Errorf("a blank row and a band under the logo: %q %q", out[7], out[8])
	}
	short := d
	short.Tall = false
	o := strings.Split(ansi.Strip(Render(short, 34, 20, styles())), "\n")
	if strings.Contains(o[0], "╱") || !strings.Contains(o[0], "creampi") || !strings.Contains(o[1], "work") || !strings.Contains(o[1], "v0.1.0-dev") {
		t.Errorf("a short screen keeps the name, then the profile and version: %q %q", o[0], o[1])
	}
}

// ---- the banner, and coloured diagnostics and files ----

func TestTheBannerIsTheSameAtBothWidthsExceptTheBands(t *testing.T) {
	st := theme.Build(theme.Charm())
	d := Data{Tall: true, Version: "0.1.0", Profile: "work", Look: logo.Look{NoColor: true}}
	var shapes []string
	for _, w := range []int{58, 32} {
		lines, _ := build(d, w, &st)
		plain := ansi.Strip(strings.Join(lines[:9], "\n"))
		rows := strings.Split(plain, "\n")
		if !strings.Contains(rows[0], "╱╱╱╱") || !strings.Contains(rows[8], "╱╱╱╱") {
			t.Errorf("%d wide: a band above and below the logo:\n%s", w, plain)
		}
		var band int
		for _, r := range rows {
			if strings.Contains(r, "╱╱╱╱") {
				band++
			}
		}
		if band != 2 {
			t.Errorf("%d wide: found %d bands, want 2", w, band)
		}
		if strings.Contains(plain, "██████╗") {
			t.Errorf("%d wide: the block-letter wordmark is still drawn:\n%s", w, plain)
		}
		if !strings.Contains(rows[3], "creampi") || !strings.Contains(rows[4], "work") || !strings.Contains(rows[5], "v0.1.0") {
			t.Errorf("%d wide: the name, profile and version are beside the logo's second to fourth rows:\n%s", w, plain)
		}
		shapes = append(shapes, strings.ReplaceAll(strings.Join(rows[1:8], "\n"), "╱", ""))
		for i, ln := range lines {
			if ansi.StringWidth(ln) > w {
				t.Errorf("%d wide: row %d is %d wide", w, i, ansi.StringWidth(ln))
			}
		}
	}
	if strings.TrimRight(shapes[0], " \n") != strings.TrimRight(shapes[1], " \n") && strings.ReplaceAll(shapes[0], " ", "") != strings.ReplaceAll(shapes[1], " ", "") {
		t.Errorf("the banner differs between the widths:\n%s\n---\n%s", shapes[0], shapes[1])
	}
	short, _ := build(Data{Tall: false, Version: "0.1.0", Profile: "work"}, 32, &st)
	if strings.Contains(ansi.Strip(strings.Join(short[:3], "\n")), "╱╱╱╱") {
		t.Error("a short screen has no room for the bands")
	}
}

func TestDiagnosticsAndFilesAreColouredBySeverityAndStatus(t *testing.T) {
	st := theme.Build(theme.Charm())
	d := Data{Sections: []Section{
		{Title: "Diagnostics", Entries: []Entry{
			{Label: "a.go", Lead: "✗", Kind: KindError, Badges: []Badge{{"2E", KindError}}},
			{Label: "b.go", Lead: "!", Kind: KindWarning, Badges: []Badge{{"1W", KindWarning}}},
		}},
		{Title: "Changes", Entries: []Entry{
			{Label: "m.go", Lead: "M", Kind: KindModified, Add: "+12", Del: "−3"},
			{Label: "n.go", Lead: "A", Kind: KindAdded, Add: "+40"},
			{Label: "d.go", Lead: "D", Kind: KindDeleted, Del: "−9"},
			{Label: "u.txt", Lead: "?", Kind: KindUntracked, Add: "+2"},
		}},
	}}
	lines, _ := build(d, 40, &st)
	out := strings.Join(lines, "\n")
	colourOf := func(sub string) string { // the escape sequence that precedes the text
		i := strings.Index(out, sub)
		if i < 0 {
			t.Fatalf("%q not drawn:\n%s", sub, ansi.Strip(out))
		}
		j := strings.LastIndex(out[:i], "\x1b[")
		return out[j:i]
	}
	for text, style := range map[string]lipgloss.Style{"✗": st.Err, "!": st.Warn, "A": st.OK, "?": st.Info, "+40": st.OK, "−9": st.Err} {
		want := style.Render(text)
		if !strings.Contains(out, want) && !strings.Contains(out, style.Bold(true).Render(text)) {
			t.Errorf("%q is not in the %v colour (seen %q)", text, style.GetForeground(), colourOf(text))
		}
	}
	plain := ansi.Strip(out)
	for _, want := range []string{"Diagnostics", "✗ a.go", "2E", "! b.go", "1W", "M m.go", "+12 −3", "A n.go", "D d.go", "? u.txt"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q missing:\n%s", want, plain)
		}
	}
	// the counts sit at the right edge
	for _, ln := range strings.Split(plain, "\n") {
		if strings.Contains(ln, "m.go") && !strings.HasSuffix(strings.TrimRight(ln, " "), "−3") {
			t.Errorf("the counts are not at the right: %q", ln)
		}
	}
}

func TestAColouredRowKeepsItsCountsWhenThePathIsTooLong(t *testing.T) {
	st := theme.Build(theme.Charm())
	d := Data{Sections: []Section{{Title: "Changes", Entries: []Entry{{Label: "internal/ui/app/a-very-long-file-name-indeed.go", Lead: "M", Kind: KindModified, Add: "+120", Del: "−45"}}}}}
	lines, _ := build(d, 32, &st)
	for _, ln := range lines {
		if strings.Contains(ansi.Strip(ln), "a-very") || strings.Contains(ansi.Strip(ln), "internal") {
			if p := ansi.Strip(ln); !strings.Contains(p, "+120 −45") || ansi.StringWidth(ln) > 32 || !strings.Contains(p, "…") {
				t.Errorf("%q", p)
			}
		}
	}
}
