package chat

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// The text layer says, for each rendered line of an item, where its text is: the columns
// between the decoration on its left (a message bar, a tool rail, box lines) and the padding
// on its right, and whether the line only continues the one before it because the text was
// wrapped to fit. The cursor, the visual and the mouse highlight, and copying all read this
// layer and nothing else, so none of them can disagree about what "the text" is.
//
// It is built lazily, for the items something asks about, and cached beside the item's lines.
// Drawing the list never builds it.

// TextLine describes the text on one rendered line. Columns are display columns inside the
// item's line, the same coordinates as Cell.Col.
type TextLine struct {
	Start, End int         // the text is columns Start..End; Start == End for a line with none
	Wrap       render.Wrap // how the line relates to the one before: a line break, or a wrap
}

// Soft says the line continues the previous one: it was wrapped, not broken.
func (t TextLine) Soft() bool { return t.Wrap != render.WrapNone }

// Empty says the line holds no text.
func (t TextLine) Empty() bool { return t.End <= t.Start }

// SoftWrapper is implemented by an item that wraps its own text and so knows which of its
// lines only continue the one before. SoftLines gets the lines the item just rendered (the
// gap line excluded) and returns how each relates to the line before it, one per line, or nil
// when it cannot tell.
type SoftWrapper interface {
	SoftLines(width int, st *theme.Styles, expanded bool, lines []string) []render.Wrap
}

// decoration are the glyphs that draw a bar, a rail or a box rather than say something.
const decoration = "▎│┃╭╰╮╯─┌└┐┘├┤┬┴┼"

// isDecoration says a rune is a rail or box glyph, or an icon of the nerd glyph set: every such icon is in
// the private-use area, where ordinary text never has a character.
func isDecoration(r rune) bool {
	return strings.ContainsRune(decoration, r) || unicode.Is(unicode.Co, r)
}

// deriveText finds where the text is on one rendered line: after leading spaces and
// decoration glyphs, before trailing spaces and trailing rules (a decoration run that follows
// a space, as in "◇ reply in 3s ────").
func deriveText(line string) TextLine { return deriveTextMarked(line, false) }

// deriveTextMarked is deriveText for a line that may start with a note's mark (`›`, which is decoration there and nowhere
// else: a reply that begins with one keeps it).
func deriveTextMarked(line string, mark bool) TextLine {
	plain := []rune(ansi.Strip(line))
	a := 0
	for a < len(plain) && (plain[a] == ' ' || isDecoration(plain[a])) {
		a++
	}
	if mark && a < len(plain) && plain[a] == noteMarkRune {
		a++
		for a < len(plain) && plain[a] == ' ' {
			a++
		}
	}
	b := len(plain)
	for {
		for b > a && unicode.IsSpace(plain[b-1]) {
			b--
		}
		run := b
		for run > a && isDecoration(plain[run-1]) {
			run--
		}
		if run < b && run > a && plain[run-1] == ' ' { // a rule after a space: not text
			b = run
			continue
		}
		break
	}
	if a >= b {
		return TextLine{}
	}
	// the same measure ansi.Cut uses, so a column here is a column there
	start := ansi.StringWidth(string(plain[:a]))
	return TextLine{Start: start, End: start + ansi.StringWidth(string(plain[a:b]))}
}

// textEntry is one item's cached text layer.
type textEntry struct {
	width    int
	version  int
	expanded bool
	note     bool
	lines    []TextLine
}

// TextBuilds counts text layers built (for tests: drawing must build none).
func (l *List) TextBuilds() int { return l.textBuilds }

// textLines is the text layer of item i, one TextLine per rendered line (the gap line after
// the item has none). It is nil for an item folded away.
func (l *List) textLines(i int) []TextLine {
	if i < 0 || i >= len(l.items) || l.hiddenAt(i) {
		return nil
	}
	it := l.items[i]
	exp := l.effective(i)
	note := l.isNoteAt(i)
	if e, ok := l.tcache[it.ID()]; ok && e.width == l.width && e.version == it.Version() && e.expanded == exp && e.note == note {
		return e.lines
	}
	l.textBuilds++
	ls := l.lines(i)
	if len(ls) > 0 {
		ls = ls[:len(ls)-1] // drop the gap line
	}
	out := make([]TextLine, len(ls))
	for j, ln := range ls {
		out[j] = deriveTextMarked(ln, note && j == 0)
	}
	if sw, ok := it.(SoftWrapper); ok {
		in, w := ls, l.width
		if note { // the wrap is the text's own: without the rail and the mark, at the width it was wrapped to
			in, w = trimNotePrefix(ls), max(l.width-notePrefixCols, 1)
		}
		if soft := sw.SoftLines(w, l.Styles, exp, in); len(soft) == len(out) {
			for j := range out {
				// a continuation only counts when there is text to join to the line before
				if j > 0 && !out[j].Empty() && !out[j-1].Empty() {
					out[j].Wrap = soft[j]
				}
			}
		}
	}
	l.tcache[it.ID()] = textEntry{width: l.width, version: it.Version(), expanded: exp, note: note, lines: out}
	return out
}

// TextLineAt is the text layer's record for one line of an item.
func (l *List) TextLineAt(idx, line int) (TextLine, bool) {
	tl := l.textLines(idx)
	if line < 0 || line >= len(tl) {
		return TextLine{}, false
	}
	return tl[line], true
}

// LogicalLine is the first and last rendered line of the line of text that line belongs to: the
// lines a wrap split one line into are one logical line, as a person reads it.
func (l *List) LogicalLine(idx, line int) (first, last int) {
	tl := l.textLines(idx)
	if line < 0 || line >= len(tl) {
		return line, line
	}
	first, last = line, line
	for first > 0 && tl[first].Soft() {
		first--
	}
	for last+1 < len(tl) && tl[last+1].Soft() {
		last++
	}
	return first, last
}

// plainLine is the plain text of one rendered line of an item (no colour codes).
func (l *List) plainLine(idx, line int) string {
	ls := l.lines(idx)
	if line < 0 || line >= len(ls)-1 {
		return ""
	}
	return ansi.Strip(ls[line])
}

// TextOf is the text of one line, from its first to its last text column.
func (l *List) TextOf(idx, line int) string {
	tl, ok := l.TextLineAt(idx, line)
	if !ok || tl.Empty() {
		return ""
	}
	return ansi.Cut(l.plainLine(idx, line), tl.Start, tl.End)
}

// margin is the item's left margin: the smallest Start of its lines that have text. A line's
// indentation beyond it (a nested list, code) is part of the text and is copied.
func (l *List) margin(idx int) int {
	m := -1
	for _, tl := range l.textLines(idx) {
		if !tl.Empty() && (m < 0 || tl.Start < m) {
			m = tl.Start
		}
	}
	return max(m, 0)
}

// wrapSoft wraps text to width, like ansi.Wrap, and says for each resulting line how it
// relates to the one before: it starts at a line break of the source, or it continues the line
// before after a space that the wrap dropped, or in the middle of a word that was too long.
func wrapSoft(text string, width int) (lines []string, wraps []render.Wrap) {
	for _, src := range strings.Split(text, "\n") {
		at := 0 // how far into src the lines so far reach
		for k, ln := range strings.Split(ansi.Wrap(src, max(width, 1), ""), "\n") {
			lines = append(lines, ln)
			t := strings.TrimSpace(ansi.Strip(ln))
			w := render.WrapNone
			if k > 0 {
				w = render.WrapSpace
			}
			if t != "" {
				if i := strings.Index(src[at:], t); i >= 0 {
					if k > 0 && i == 0 {
						w = render.WrapGlued // nothing was dropped between the lines: a word was cut
					}
					at += i + len(t)
				}
			}
			wraps = append(wraps, w)
		}
	}
	return lines, wraps
}
