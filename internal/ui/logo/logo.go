// Package logo draws creampi's logo: a π of whole blocks after oh-my-pi's (12 columns by 5 rows),
// with a cream bar that drips at both ends over legs that are pink above and teal below, like icing
// over a paper case. Every cell has a foreground colour and no background, so it draws the same on
// any terminal. A one-row form, for the header, shows the bar with the two legs under it.
//
// Each row of each part (the cream, the pink legs, the teal legs) is one colour, so no seam crosses
// the bar or a leg when a terminal has only 256 colours: the nearest colour of a row is the same for
// every cell of it.
package logo

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	Width       = 12 // columns of the logo
	Height      = 5  // rows of the logo
	OneRowWidth = 6  // columns of the one-row logo
)

// Look is how the logo is drawn.
type Look struct {
	Light   bool // the background is light: caramel cream and a deeper pink and teal, which stay readable on it
	NoColor bool // colours are off: the plain blocks
}

// Parts of the logo, the letters of the colour template below.
const (
	cream = 'C'
	pink  = 'P'
	teal  = 'T'
)

// mark is the logo. cells are the blocks (█ whole, ▀ upper half, ▒ the fading foot of the left leg);
// parts says which part each cell belongs to.
var mark = [Height]struct{ cells, parts string }{
	{"████████████", "CCCCCCCCCCCC"},
	{" █ ██  ██ ▀ ", " C PP  PP C "},
	{" ▀ ██  ██   ", " C PP  PP   "},
	{"   ▒▒  ██   ", "   TT  TT   "},
	{"       ██   ", "       TT   "},
}

// palette is the colours of the parts.
type palette struct{ cream, creamDeep, pink, teal color.Color }

var (
	darkPalette  = palette{lipgloss.Color("#FFF5EA"), lipgloss.Color("#FFE3C4"), lipgloss.Color("#F7A1BE"), lipgloss.Color("#65C4C8")}
	lightPalette = palette{lipgloss.Color("#D9A066"), lipgloss.Color("#C98B4E"), lipgloss.Color("#D9668F"), lipgloss.Color("#2E959C")}
)

func (l Look) palette() palette {
	if l.Light {
		return lightPalette
	}
	return darkPalette
}

// colourOf is the colour of a cell of part p in row y. The cream deepens a little from the top row to
// the bottom one; within a row it never changes.
func (l Look) colourOf(p byte, y int) color.Color {
	pal := l.palette()
	switch p {
	case pink:
		return pal.pink
	case teal:
		return pal.teal
	}
	return lipgloss.Blend1D(Height, pal.cream, pal.creamDeep)[y]
}

// Rows draws the logo as Height rows, each Width columns wide.
func Rows(l Look) []string {
	out := make([]string, Height)
	for y, row := range mark {
		if l.NoColor {
			out[y] = row.cells
			continue
		}
		var sb strings.Builder
		cells, parts := []rune(row.cells), []rune(row.parts)
		for x := 0; x < len(cells); {
			if cells[x] == ' ' {
				sb.WriteRune(' ')
				x++
				continue
			}
			end := x + 1 // a run of cells of one part is drawn with one colour code
			for end < len(cells) && cells[end] != ' ' && parts[end] == parts[x] {
				end++
			}
			sb.WriteString(lipgloss.NewStyle().Foreground(l.colourOf(byte(parts[x]), y)).Render(string(cells[x:end])))
			x = end
		}
		out[y] = sb.String()
	}
	return out
}

// OneRow draws the one-row logo: six cells with the cream bar along their top halves and the two legs
// under it, as a pink and a teal background. It is the only form with a background colour, because one
// row has no other way to show the legs. With colours off the legs are full blocks: ▀█▀▀█▀.
func OneRow(l Look) string {
	if l.NoColor {
		return "▀█▀▀█▀"
	}
	pal := l.palette()
	cell := func(bg color.Color) string {
		st := lipgloss.NewStyle().Foreground(pal.cream)
		if bg != nil {
			st = st.Background(bg)
		}
		return st.Render("▀")
	}
	return cell(nil) + cell(pal.pink) + cell(nil) + cell(nil) + cell(pal.teal) + cell(nil)
}

// Beside returns the logo's rows with text beside its second to fourth rows, gap columns to the
// right of it. The text is placed as it is given; the caller cuts it to the room there is.
func Beside(l Look, text [3]string, gap int) []string {
	rows := Rows(l)
	pad := strings.Repeat(" ", gap)
	for i, t := range text {
		if t != "" {
			rows[i+1] += pad + t
		}
	}
	return rows
}

// Pixel is one lit pixel of the logo's grid, Width pixels wide and 2*Height tall: a cell is two
// pixels, one above the other.
type Pixel struct {
	X, Y  int
	Color color.Color
	Alpha float64 // 1, or less for the fading foot
}

// Pixels lists the lit pixels of the logo, for drawing it as a picture.
func Pixels(l Look) []Pixel {
	var out []Pixel
	for y, row := range mark {
		cells, parts := []rune(row.cells), []rune(row.parts)
		for x, c := range cells {
			var top, bottom bool
			alpha := 1.0
			switch c {
			case '█':
				top, bottom = true, true
			case '▀':
				top = true
			case '▄':
				bottom = true
			case '▒':
				top, bottom, alpha = true, true, 0.45
			}
			col := l.colourOf(byte(parts[x]), y)
			if top {
				out = append(out, Pixel{x, 2 * y, col, alpha})
			}
			if bottom {
				out = append(out, Pixel{x, 2*y + 1, col, alpha})
			}
		}
	}
	return out
}
