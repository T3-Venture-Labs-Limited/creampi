package main

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
)

const committed = "../../assets/brand"

func TestTheCommittedFilesAreWhatTheProgramDrawsFromTheGrid(t *testing.T) {
	dir := t.TempDir()
	if err := run_(dir, ""); err != nil {
		t.Fatal(err)
	}
	var names []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			names = append(names, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 20 {
		t.Fatalf("only %d files: %v", len(names), names)
	}
	for _, n := range names {
		want, _ := os.ReadFile(filepath.Join(dir, n))
		got, err := os.ReadFile(filepath.Join(committed, n))
		if err != nil {
			t.Errorf("%s is not committed: run scripts/brand.sh", n)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from what the program draws now: the grid in internal/ui/logo changed, run scripts/brand.sh", n)
		}
	}
}

func TestNoFileHasATextElement(t *testing.T) {
	err := filepath.Walk(committed, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".svg") {
			return err
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "<text") {
			t.Errorf("%s has a text element: it would need a font to look the same everywhere", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEveryFileOfTheSpecIsThere(t *testing.T) {
	want := []string{"mark.svg", "mark-dark.svg", "mark-light.svg", "mark-mono.svg", "lockup-none", "favicon.ico", "social.svg", "social.png", "README.md"}
	for _, s := range pngSizes {
		want = append(want, filepath.Join("png", "mark-"+itoa(s)+".png"))
	}
	for _, n := range want {
		if n == "lockup-none" {
			continue
		}
		if _, err := os.Stat(filepath.Join(committed, n)); err != nil {
			t.Errorf("%s is missing from assets/brand", n)
		}
	}
}

func itoa(n int) string {
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestTheSixteenPixelPictureHasEachGridPixelAsOneImagePixel(t *testing.T) {
	f, err := os.Open(filepath.Join(committed, "png", "mark-16.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 16 {
		t.Fatalf("size %v", b)
	}
	lit := map[[2]int]logo.Pixel{}
	for _, p := range logo.Pixels(logo.Look{}) {
		lit[[2]int{p.X + offX, p.Y + offY}] = p
	}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			got := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			p, on := lit[[2]int{x, y}]
			if !on {
				if got.A != 0 {
					t.Fatalf("pixel %d,%d outside the logo is drawn", x, y)
				}
				continue
			}
			wr, wg, wb, _ := p.Color.RGBA()
			want := color.NRGBA{uint8(wr >> 8), uint8(wg >> 8), uint8(wb >> 8), uint8(p.Alpha*255 + 0.5)}
			if got != want {
				t.Fatalf("pixel %d,%d is %v, want the logo's %v: the grid must sit pixel for pixel, with no blur", x, y, got, want)
			}
		}
	}
}

func TestTheFaviconHoldsSixteenThirtyTwoAndFortyEight(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(committed, "favicon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	var head [3]uint16
	if err := binary.Read(bytes.NewReader(b[:6]), binary.LittleEndian, &head); err != nil || head[1] != 1 || head[2] != 3 {
		t.Fatalf("header %v", head)
	}
	for i, want := range []int{16, 32, 48} {
		e := b[6+16*i : 6+16*(i+1)]
		size := binary.LittleEndian.Uint32(e[8:12])
		off := binary.LittleEndian.Uint32(e[12:16])
		img, err := png.Decode(bytes.NewReader(b[off : off+size]))
		if err != nil {
			t.Fatalf("image %d: %v", i, err)
		}
		if img.Bounds().Dx() != want || int(e[0]) != want {
			t.Errorf("image %d is %d wide (entry says %d), want %d", i, img.Bounds().Dx(), e[0], want)
		}
	}
}

func TestEverySizeScalesTheGridByWholePixels(t *testing.T) {
	for _, s := range pngSizes {
		img := raster(s, logo.Look{}, nil)
		px := s / tileUnits
		// the bar's first pixel is the logo's (0,0): its whole px x px square is one colour
		x0, y0 := offX*px, offY*px
		want := img.At(x0, y0)
		for dy := 0; dy < px; dy++ {
			for dx := 0; dx < px; dx++ {
				if img.At(x0+dx, y0+dy) != want {
					t.Fatalf("size %d: the logo's first pixel is not one flat square", s)
				}
			}
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Fatalf("size %d: the transparent mark has a background", s)
		}
	}
	tile := raster(64, logo.Look{}, color.NRGBA{0x16, 0x16, 0x1E, 0xFF})
	if _, _, _, a := tile.At(0, 0).RGBA(); a != 0 { // the corner is rounded off
		t.Error("the tile's corner should be transparent")
	}
	if _, _, _, a := tile.At(32, 2).RGBA(); a == 0 {
		t.Error("the tile's edge should be filled")
	}
}
