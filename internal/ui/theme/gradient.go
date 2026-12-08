package theme

import (
	"image/color"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
)

type gradKey struct {
	text     string
	from, to string
	bold     bool
}

var (
	gradMu    sync.Mutex
	gradCache = map[gradKey]string{}
)

// Gradient colours text from one colour to another, one colour per character.
// Results are cached, so logo and title fills are built once per theme, not on
// every frame. Truecolor terminals show the exact blend; others get the
// nearest 256 colours from the renderer.
func Gradient(text string, from, to color.Color, bold bool) string {
	k := gradKey{text, Hex(from), Hex(to), bold}
	gradMu.Lock()
	defer gradMu.Unlock()
	if s, ok := gradCache[k]; ok {
		return s
	}
	rs := []rune(text)
	if len(rs) == 0 {
		return ""
	}
	if len(gradCache) > 256 { // themes switch rarely; keep the cache bounded
		gradCache = map[gradKey]string{}
	}
	stops := lipgloss.Blend1D(len(rs), from, to)
	var sb strings.Builder
	for i, r := range rs {
		st := lipgloss.NewStyle().Foreground(stops[i])
		if bold {
			st = st.Bold(true)
		}
		sb.WriteString(st.Render(string(r)))
	}
	gradCache[k] = sb.String()
	return gradCache[k]
}

// Blend returns n colours from one colour to another.
func Blend(n int, from, to color.Color) []color.Color { return lipgloss.Blend1D(n, from, to) }

// RuleFill is n columns of the line that follows a section's title: a rule that starts in the primary colour
// and fades into the border colour. A terminal with fewer colours shows the nearest ones its profile has.
func RuleFill(n int, st *Styles) string {
	if n <= 0 {
		return ""
	}
	return Gradient(strings.Repeat("─", n), st.T.Primary, st.T.Border, false)
}

// Travel draws n copies of glyph as a faint run with a brighter spot moving along it: the spot is
// the head, and the cells behind it fade from the bright colour back into the faint one. phase counts
// frames; the head moves one cell every two frames and starts again at the left after it has left the
// run. A negative phase is the still run, with no spot.
func Travel(glyph string, n, phase int, bright, faint color.Color) string {
	if n <= 0 {
		return ""
	}
	still := lipgloss.NewStyle().Foreground(faint)
	if phase < 0 {
		return still.Render(strings.Repeat(glyph, n))
	}
	const trail = 5
	head := (phase / 2) % (n + trail)
	var sb strings.Builder
	for i := 0; i < n; i++ {
		d := head - i // how far behind the head this cell is
		if d < 0 || d >= trail {
			sb.WriteString(still.Render(glyph))
			continue
		}
		mix := 1 - float64(d)/float64(trail)
		sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Blend1D(101, faint, bright)[int(mix*100)]).Render(glyph))
	}
	return sb.String()
}
