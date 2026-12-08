package main

import (
	"bytes"
	"image/png"
	"testing"
)

// The test picture exists so a wrong size is obvious: four different corners, a white border.
func TestTheImageTestPictureHasFourDistinctCornersAndFillsItsGridShape(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(testImage()))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != 240 || b.Dy() != 144 {
		t.Fatalf("size %dx%d: it must be 240x144, which is exactly a 20x6 cell grid at the 2:1 cell ratio", b.Dx(), b.Dy())
	}
	at := func(x, y int) [3]uint32 {
		r, g, bl, _ := img.At(x, y).RGBA()
		return [3]uint32{r >> 8, g >> 8, bl >> 8}
	}
	corners := map[string][3]uint32{
		"top-left": at(10, 10), "top-right": at(b.Dx()-10, 10), "bottom-left": at(10, b.Dy()-10), "bottom-right": at(b.Dx()-10, b.Dy()-10),
	}
	seen := map[[3]uint32]string{}
	for name, c := range corners {
		if other, dup := seen[c]; dup {
			t.Fatalf("%s and %s are the same colour %v: a cropped picture could not be told from a whole one", name, other, c)
		}
		seen[c] = name
	}
	if at(0, 0) != [3]uint32{255, 255, 255} || at(b.Dx()-1, b.Dy()-1) != [3]uint32{255, 255, 255} {
		t.Fatal("the border should be white")
	}
}
