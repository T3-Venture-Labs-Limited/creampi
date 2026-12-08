// Command brand draws creampi's logo as pictures from the same pixel grid the terminal draws it from
// (internal/ui/logo), so the README picture, the favicon and the terminal can never disagree.
//
//	go run ./scripts/brand -out assets/brand
//
// It writes the SVGs, the PNGs, favicon.ico and the source of the social preview. The social
// preview has text in it, and text needs a font, so scripts/brand.sh finishes that one: it turns the
// text into outlines with usvg and draws social.png. The files are committed, so building creampi
// needs none of this.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
)

const (
	tileUnits = 16 // the picture's canvas, in logo pixels: 12 wide and 10 tall sit in it with a margin
	offX      = (tileUnits - logo.Width) / 2
	offY      = (tileUnits - 2*logo.Height) / 2
	tileInk   = "#16161E" // the dark tile
	tilePaper = "#F4F1EC" // the light tile
)

var pngSizes = []int{16, 32, 48, 64, 128, 256, 512, 1024}

func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

type run struct {
	x, y, w int
	fill    string
	alpha   float64
}

// runs joins the lit pixels of a row that have the same colour into one rectangle.
func runs(px []logo.Pixel, mono string) []run {
	var out []run
	for _, p := range px {
		fill := hex(p.Color)
		if mono != "" {
			fill = mono
		}
		if n := len(out); n > 0 {
			l := &out[n-1]
			if l.y == p.Y && l.x+l.w == p.X && l.fill == fill && l.alpha == p.Alpha {
				l.w++
				continue
			}
		}
		out = append(out, run{p.X, p.Y, 1, fill, p.Alpha})
	}
	return out
}

func rects(rs []run, dx, dy int) string {
	var sb strings.Builder
	for _, r := range rs {
		op := ""
		if r.alpha < 1 {
			op = fmt.Sprintf(` fill-opacity="%.2f"`, r.alpha)
		}
		fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="%d" height="1" fill="%s"%s/>`, r.x+dx, r.y+dy, r.w, r.fill, op)
	}
	return sb.String()
}

func svg(w, h int, body string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges">%s</svg>`+"\n", w, h, w*32, h*32, body)
}

// markSVG is the logo on a transparent canvas, with a tile behind it when tile is not empty.
func markSVG(look logo.Look, tile, mono string) string {
	body := ""
	if tile != "" {
		body += fmt.Sprintf(`<rect width="%d" height="%d" rx="3" fill="%s"/>`, tileUnits, tileUnits, tile)
	}
	body += rects(runs(logo.Pixels(look), mono), offX, offY)
	return svg(tileUnits, tileUnits, body)
}

// raster draws the logo in a size×size picture: each logo pixel is size/16 image pixels, so it stays sharp.
func raster(size int, look logo.Look, tile color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	px := size / tileUnits
	if tile != nil {
		radius := 3 * px
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if insideRounded(x, y, size, radius) {
					img.Set(x, y, tile)
				}
			}
		}
	}
	for _, p := range logo.Pixels(look) {
		r, g, b, _ := p.Color.RGBA()
		c := color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(p.Alpha*255 + 0.5)}
		rect := image.Rect((p.X+offX)*px, (p.Y+offY)*px, (p.X+offX+1)*px, (p.Y+offY+1)*px)
		if p.Alpha < 1 && tile != nil { // the fading foot over the tile
			over := image.NewNRGBA(rect)
			draw.Draw(over, rect, &image.Uniform{c}, image.Point{}, draw.Src)
			draw.Draw(img, rect, over, rect.Min, draw.Over)
			continue
		}
		draw.Draw(img, rect, &image.Uniform{c}, image.Point{}, draw.Src)
	}
	return img
}

func insideRounded(x, y, size, radius int) bool {
	cx, cy := x, y
	if x < radius {
		cx = radius
	} else if x >= size-radius {
		cx = size - radius - 1
	}
	if y < radius {
		cy = radius
	} else if y >= size-radius {
		cy = size - radius - 1
	}
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= radius*radius
}

func encode(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// ico packs PNG pictures into a favicon.
func ico(pngs [][]byte, sizes []int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint16{0, 1, uint16(len(pngs))})
	offset := 6 + 16*len(pngs)
	for i, p := range pngs {
		s := byte(sizes[i])
		if sizes[i] >= 256 {
			s = 0
		}
		b.Write([]byte{s, s, 0, 0})
		binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(p)), uint32(offset)})
		offset += len(p)
	}
	for _, p := range pngs {
		b.Write(p)
	}
	return b.Bytes()
}

// socialSource is the 1280x640 social preview, with the name as text: scripts/brand.sh turns the
// text into outlines. The logo is drawn as squares, 30 units each.
func socialSource() string {
	const unit = 30
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1280 640" width="1280" height="640">`)
	sb.WriteString(`<rect width="1280" height="640" fill="` + tileInk + `"/>`)
	sb.WriteString(`<g shape-rendering="crispEdges">`)
	for _, r := range runs(logo.Pixels(logo.Look{}), "") {
		op := ""
		if r.alpha < 1 {
			op = fmt.Sprintf(` fill-opacity="%.2f"`, r.alpha)
		}
		fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s"%s/>`, 150+r.x*unit, 170+r.y*unit, r.w*unit, unit, r.fill, op)
	}
	sb.WriteString(`</g>`)
	sb.WriteString(`<text x="590" y="350" font-family="Maple Mono NF" font-weight="800" font-size="150" fill="#FFF5EA">creampi</text>`)
	sb.WriteString(`<text x="596" y="425" font-family="Maple Mono NF" font-weight="400" font-size="40" fill="#8B8A9B">a terminal front end for Pi</text>`)
	sb.WriteString("</svg>\n")
	return sb.String()
}

func write(dir, name string, data []byte) error {
	return os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func main() {
	out := flag.String("out", "assets/brand", "folder to write the files to")
	social := flag.String("social-src", "", "where to write the social preview's source, whose text scripts/brand.sh turns into outlines")
	flag.Parse()
	if err := run_(*out, *social); err != nil {
		fmt.Fprintln(os.Stderr, "brand:", err)
		os.Exit(1)
	}
}

func run_(out, socialSrc string) error {
	if err := os.MkdirAll(filepath.Join(out, "png"), 0o755); err != nil {
		return err
	}
	dark, light := logo.Look{}, logo.Look{Light: true}
	files := map[string]string{
		"mark.svg":       markSVG(dark, "", ""),
		"mark-dark.svg":  markSVG(dark, tileInk, ""),
		"mark-light.svg": markSVG(light, tilePaper, ""),
		"mark-mono.svg":  markSVG(dark, "", "#000000"),
	}
	for name, s := range files {
		if err := write(out, name, []byte(s)); err != nil {
			return err
		}
	}
	var tiles [][]byte
	var tileSizes []int
	for _, s := range pngSizes {
		if err := write(filepath.Join(out, "png"), fmt.Sprintf("mark-%d.png", s), encode(raster(s, dark, nil))); err != nil {
			return err
		}
		tile := encode(raster(s, dark, color.NRGBA{0x16, 0x16, 0x1E, 0xFF}))
		if err := write(filepath.Join(out, "png"), fmt.Sprintf("tile-%d.png", s), tile); err != nil {
			return err
		}
		if s <= 48 {
			tiles, tileSizes = append(tiles, tile), append(tileSizes, s)
		}
	}
	if err := write(out, "favicon.ico", ico(tiles, tileSizes)); err != nil {
		return err
	}
	if socialSrc != "" {
		return os.WriteFile(socialSrc, []byte(socialSource()), 0o644)
	}
	return nil
}
