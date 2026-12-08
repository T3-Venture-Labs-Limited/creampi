package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Wrap says how a rendered line relates to the one before it.
type Wrap uint8

const (
	// WrapNone: the line starts at a line break of the source (or is a line of code or a table).
	WrapNone Wrap = iota
	// WrapSpace: the line continues the one before it; the text was wrapped at a space, so
	// joining the two puts one space between them.
	WrapSpace
	// WrapGlued: the line continues the one before it in the middle of a word (a long URL, a run
	// of CJK text), so joining the two puts nothing between them.
	WrapGlued
)

// WideWidth is a width wide enough that Glamour does not wrap any paragraph of src: a
// rendering at it has one line per source line, which is what SoftWraps compares a narrow
// rendering against. The text itself bounds how long a line can be, so the padding Glamour
// adds to each line stays in proportion to the message.
func WideWidth(src string, width int) int {
	return min(max(len(src)+width+16, 64), 1<<14)
}

// SoftWraps says, for each line of a narrow rendering of some Markdown, how it relates to the
// line before it (see Wrap). wide is a rendering of the same source at WideWidth, where no
// paragraph is wrapped: a narrow line that starts in the middle of a wide line is a wrap.
//
// It matches the words of the two renderings in order. Lines of fenced code and of tables are
// never joined to the line before them, even where Glamour wrapped them. It returns nil when
// the renderings do not line up (an unusual construct), so the caller treats every line as a
// line of its own and a copy still comes out without padding or margins.
func SoftWraps(src string, narrow, wide []string) []Wrap {
	wideW := make([][]string, len(wide))
	for i, ln := range wide {
		wideW[i] = strings.Fields(ansi.Strip(ln))
	}
	code, ok := codeLines(src, wide)
	if !ok {
		return nil
	}
	out := make([]Wrap, len(narrow))
	wi, wj, off := 0, 0, 0 // the next word to match: line wi of the wide rendering, word wj, off bytes of it already matched
	for ni, ln := range narrow {
		words := strings.Fields(ansi.Strip(ln))
		if len(words) == 0 {
			continue // a blank line
		}
		if isTableLine(words) {
			if !skipLine(words, wideW, &wi, &wj, &off) {
				return nil
			}
			continue
		}
		for wi < len(wideW) && wj >= len(wideW[wi]) {
			wi, wj, off = wi+1, 0, 0
		}
		if allRule(words) { // a horizontal rule, or the bare bar of a blank line inside a quote
			if wi < len(wideW) && wj == 0 && len(wideW[wi]) > 0 && allRule(wideW[wi]) {
				wi++ // the whole wide line is that rule (as wide as the rendering: not the same word)
			}
			continue
		}
		if wi >= len(wideW) {
			return nil
		}
		mid, glued, start := wj > 0 || off > 0, off > 0, wi
		lead := true
		for k, w := range words {
			if wj >= len(wideW[wi]) {
				return nil
			}
			cur := wideW[wi][wj][off:]
			switch {
			case w == cur:
				wj, off = wj+1, 0
			case k == len(words)-1 && strings.HasPrefix(cur, w):
				off += len(w) // the last word of the line is the front of a word that went on
			case lead && mid && isRule(w):
				continue // a bar or border drawn again on a continuation line ("│ " of a quote)
			default:
				return nil
			}
			lead = false
		}
		switch {
		case !mid || code[start]:
			out[ni] = WrapNone
		case glued:
			out[ni] = WrapGlued
		default:
			out[ni] = WrapSpace
		}
	}
	return out
}

// codeLines marks the lines of the wide rendering that are lines of fenced code in src. It is
// false when a fenced block cannot be found in the rendering, which means the two do not line
// up and nothing can be said about wraps.
func codeLines(src string, wide []string) ([]bool, bool) {
	code := make([]bool, len(wide))
	cursor := 0
	for _, block := range fencedBlocks(src) {
		found := -1
		for wi := cursor; wi+len(block) <= len(wide) && found < 0; wi++ {
			match := true
			for t, want := range block {
				if strings.TrimSpace(ansi.Strip(wide[wi+t])) != want {
					match = false
					break
				}
			}
			if match {
				found = wi
			}
		}
		if found < 0 {
			return nil, false
		}
		for t := range block {
			code[found+t] = true
		}
		cursor = found + len(block)
	}
	return code, true
}

// fencedBlocks lists the lines of each fenced code block of src, trimmed. A block with no
// lines is left out.
func fencedBlocks(src string) [][]string {
	var blocks [][]string
	var cur []string
	var fence string
	for _, ln := range strings.Split(src, "\n") {
		t := strings.TrimSpace(ln)
		if fence == "" {
			if f := fenceOf(t); f != "" {
				fence, cur = f, nil
			}
			continue
		}
		if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
			if len(cur) > 0 {
				blocks = append(blocks, cur)
			}
			fence = ""
			continue
		}
		cur = append(cur, t)
	}
	if fence != "" { // an unclosed fence runs to the end
		for len(cur) > 0 && cur[len(cur)-1] == "" {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			blocks = append(blocks, cur)
		}
	}
	return blocks
}

// fenceOf is the fence a line opens ("```" or "~~~", at least three), or "".
func fenceOf(t string) string {
	for _, c := range []string{"`", "~"} {
		n := len(t) - len(strings.TrimLeft(t, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}

const ruleGlyphs = "▎│┃╭╰╮╯─┌└┐┘├┤┬┴┼"

// isRule says a word is only bar, border or rule glyphs.
func isRule(w string) bool {
	for _, r := range w {
		if !strings.ContainsRune(ruleGlyphs, r) {
			return false
		}
	}
	return w != ""
}

func allRule(words []string) bool {
	for _, w := range words {
		if !isRule(w) {
			return false
		}
	}
	return true
}

// isTableLine recognises a rendered table row or rule: a column separator that is not the
// first word of the line (a quote's bar is), or a crossing.
func isTableLine(words []string) bool {
	for i, w := range words {
		if strings.ContainsRune(w, '┼') || (i > 0 && w == "│") {
			return true
		}
	}
	return false
}

// skipLine moves past the wide words that a table row of the narrow rendering holds. A table
// is matched by its words in order, wherever they are.
func skipLine(words []string, wideW [][]string, wi, wj, off *int) bool {
	for _, w := range words {
		if isRule(w) {
			continue
		}
		found := false
		for *wi < len(wideW) && !found {
			for *wj < len(wideW[*wi]) {
				cur := wideW[*wi][*wj][*off:]
				if cur == w {
					*wj, *off, found = *wj+1, 0, true
					break
				}
				if strings.HasPrefix(cur, w) {
					*off += len(w)
					found = true
					break
				}
				*wj, *off = *wj+1, 0
			}
			if !found {
				*wi, *wj, *off = *wi+1, 0, 0
			}
		}
		if !found {
			return false
		}
	}
	return true
}
