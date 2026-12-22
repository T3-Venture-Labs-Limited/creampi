// Package diffview is the diff-line model and the two ways to draw it (one column, or old beside
// new). The edit and write rows of the chat and the full-screen diff viewer share it, so a diff
// looks the same in both.
package diffview

import (
	"image/color"
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/aymanbagabas/go-udiff"
)

// Sign values of a Line.
const (
	Context = ' '
	Added   = '+'
	Removed = '-'
	// Gap marks the lines left out between two hunks. Its Text may hold the section heading.
	Gap = '…'
	// Note is a remark about the file such as "No newline at end of file".
	Note = '\\'
)

// Line is one row of a diff. Old and New are the line numbers on each side as text; empty when
// the line is not on that side or the numbers are unknown.
type Line struct {
	Sign     rune
	Old, New string
	Text     string
}

// Untab expands tabs when a diff line is made: a tab has no width the layout can count, so a
// line holding one would run past its column.
func Untab(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// Counts is how many lines a diff adds and removes.
func Counts(lines []Line) (add, del int) {
	for _, l := range lines {
		switch l.Sign {
		case Added:
			add++
		case Removed:
			del++
		}
	}
	return
}

// Palette holds the styles a diff is drawn with.
type Palette struct {
	Faint, Muted, Add, Del lipgloss.Style
	// Note styles the notes drawn under lines.
	Note lipgloss.Style
	// WordAdd and WordDel are the backgrounds behind the changed words of an added and of a removed
	// line, and Match the one behind a search match. nil draws none.
	WordAdd, WordDel, Match color.Color
	// LineAdd and LineDel are the backgrounds of whole added and removed lines. nil draws none.
	LineAdd, LineDel color.Color
	// Hl colours the text of a line by file type. When it is nil text keeps one colour per
	// kind of line, as in a tool row.
	Hl func(text string) string
}

// hunkRe reads a unified hunk header: "@@ -12,3 +12,4 @@ heading", where a count of one is left out.
var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)

// FromContents is a line diff of two texts with line numbers on both sides and a gap marker
// between hunks.
func FromContents(oldText, newText string) []Line {
	if oldText == newText {
		return nil
	}
	u := udiff.Unified("a", "b", oldText, newText)
	var out []Line
	oldN, newN, first := 0, 0, true
	for _, ln := range strings.Split(u, "\n") {
		switch {
		case ln == "" || strings.HasPrefix(ln, "---") || strings.HasPrefix(ln, "+++"):
		case strings.HasPrefix(ln, "@@"):
			m := hunkRe.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			a, _ := strconv.Atoi(m[1])
			c, _ := strconv.Atoi(m[2])
			oldN, newN = a, c
			if !first {
				out = append(out, Line{Sign: Gap})
			}
			first = false
		case ln[0] == '+':
			out = append(out, Line{Sign: Added, New: strconv.Itoa(newN), Text: Untab(ln[1:])})
			newN++
		case ln[0] == '-':
			out = append(out, Line{Sign: Removed, Old: strconv.Itoa(oldN), Text: Untab(ln[1:])})
			oldN++
		case ln[0] == ' ':
			out = append(out, Line{Sign: Context, Old: strconv.Itoa(oldN), New: strconv.Itoa(newN), Text: Untab(ln[1:])})
			oldN++
			newN++
		}
	}
	return out
}

// ParsePi reads Pi's own format: "+NN text", "-NN text", " NN text" and a gap line " <spaces> ...".
// Pi numbers a removed line and a context line by their place in the old file and an added line
// by its place in the new one, so the other side's number follows from how many lines were added
// or removed so far.
func ParsePi(d string) []Line {
	var out []Line
	delta := 0 // new line number minus old line number
	for _, raw := range strings.Split(strings.TrimRight(d, "\n"), "\n") {
		if raw == "" {
			continue
		}
		sign := rune(raw[0])
		if sign != '+' && sign != '-' && sign != ' ' {
			continue
		}
		rest := raw[1:]
		trimmed := strings.TrimLeft(rest, " ")
		n, text, _ := strings.Cut(trimmed, " ")
		if sign == ' ' && strings.TrimSpace(rest) == "..." {
			out = append(out, Line{Sign: Gap})
			continue
		}
		num, err := strconv.Atoi(n)
		l := Line{Sign: sign, Text: Untab(text)}
		switch {
		case err != nil:
		case sign == '-':
			l.Old = n
			delta--
		case sign == '+':
			l.New = n
			delta++
		default:
			l.Old, l.New = n, strconv.Itoa(num+delta)
		}
		out = append(out, l)
	}
	return out
}

// FromEdits builds a preview from edits[].oldText/newText (or the older single oldText/newText
// form). It has no line numbers: the call does not say where in the file the text is.
func FromEdits(args map[string]any) []Line {
	type pair struct{ o, n string }
	var ps []pair
	if es, ok := args["edits"].([]any); ok {
		for _, e := range es {
			if m, ok := e.(map[string]any); ok {
				o, _ := m["oldText"].(string)
				n, _ := m["newText"].(string)
				ps = append(ps, pair{o, n})
			}
		}
	}
	if o, ok := args["oldText"].(string); ok {
		n, _ := args["newText"].(string)
		ps = append(ps, pair{o, n})
	}
	var out []Line
	for i, p := range ps {
		if i > 0 {
			out = append(out, Line{Sign: Gap})
		}
		u := udiff.Unified("a", "b", p.o+"\n", p.n+"\n")
		for _, ln := range strings.Split(u, "\n") {
			switch {
			case ln == "", strings.HasPrefix(ln, "---"), strings.HasPrefix(ln, "+++"), strings.HasPrefix(ln, "@@"):
			case ln[0] == '+':
				out = append(out, Line{Sign: Added, Text: Untab(ln[1:])})
			case ln[0] == '-':
				out = append(out, Line{Sign: Removed, Text: Untab(ln[1:])})
			case ln[0] == ' ':
				out = append(out, Line{Sign: Context, Text: Untab(ln[1:])})
			}
		}
	}
	return out
}

// NumWidth is the width of the widest line number.
func NumWidth(lines []Line) int {
	nw := 0
	for _, l := range lines {
		nw = max(nw, len(l.Old), len(l.New))
	}
	return nw
}

func pad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat(" ", n-len(s)) + s
}

func gapText(l Line, p Palette) string {
	if l.Text == "" {
		return p.Faint.Render(" …")
	}
	return p.Faint.Render(" … " + l.Text)
}

// Unified draws one column per line: old number, new number, sign and text. Every row is cut to
// width.
func Unified(lines []Line, width int, p Palette) []string {
	return Render(lines, width, false, p, Options{}, nil).Rows
}

func signed(st lipgloss.Style, sign, text string, p Palette) string {
	if p.Hl != nil {
		return st.Render(sign) + p.Hl(text)
	}
	return st.Render(sign + text)
}

// Split draws the old text on the left and the new on the right. A run of removed lines sits
// beside the run of added lines that follows it.
func Split(lines []Line, width int, p Palette) []string {
	return Render(lines, width, true, p, Options{}, nil).Rows
}

// Layout draws lines as a split or a unified diff and reports, for each index in marks (which
// must be Gap lines or 0, in order), the row that line starts at. In a split diff rows are not
// one per line, so the viewer cannot work this out itself.
func Layout(lines []Line, width int, split bool, p Palette, marks []int) (rows []string, at []int) {
	r := Render(lines, width, split, p, Options{}, marks)
	return r.Rows, r.HunkRows
}

// Highlighter is the part of render.Highlighter the viewer uses.
type Highlighter interface {
	Lines(code, name string) []string
}

// ColourFor returns a function that colours one line of text by the type of file name. It colours
// each line on its own, so a construct that spans lines (a multi-line string or comment) can come
// out with the wrong colours. Results are cached by text, because a viewer draws the same lines on
// every frame.
func ColourFor(h Highlighter, name string) func(string) string {
	cache := map[string]string{}
	return func(text string) string {
		if text == "" {
			return ""
		}
		if got, ok := cache[text]; ok {
			return got
		}
		out := text
		if ls := h.Lines(text, name); len(ls) == 1 {
			out = ls[0]
		}
		if len(cache) > 4096 {
			clear(cache)
		}
		cache[text] = out
		return out
	}
}
