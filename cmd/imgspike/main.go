// Command imgspike draws one thumbnail with creampi's Kitty encoder so you can
// check it in a real terminal (task 9.2). Usage: imgspike [file.png]
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
)

func main() {
	var orig []byte
	if len(os.Args) > 1 {
		b, err := os.ReadFile(os.Args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "imgspike:", err)
			os.Exit(1)
		}
		orig = b
	} else {
		orig = testCard()
	}
	thumb, w, h, err := images.Thumbnail(orig)
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgspike:", err)
		os.Exit(1)
	}
	tmux := os.Getenv("TMUX") != ""
	if tmux {
		out, _ := exec.Command("tmux", "show", "-gv", "allow-passthrough").Output()
		if !kitty.PassthroughOK(string(out)) {
			fmt.Printf("tmux allow-passthrough is %q: images cannot be drawn here (creampi would show a marker)\n", strings.TrimSpace(string(out)))
			return
		}
	}
	if !kitty.SupportedEnv(kitty.Auto) {
		fmt.Println("this terminal is not detected as Kitty-graphics capable (creampi would show a marker)")
	}
	cols, rows := kitty.Cells(w, h, 40, 12)
	const id = 7
	fmt.Printf("imgspike: %dx%d thumbnail in %d×%d cells, id %d, tmux=%v\n\n", w, h, cols, rows, id, tmux)
	fmt.Print(kitty.Transmit(id, thumb, cols, rows, tmux))
	fmt.Println("  text before the image on every line  ↓ the picture should sit inside the box:")
	for _, ln := range kitty.Placeholders(id, cols, rows) {
		fmt.Printf("| %s |\n", ln)
	}
	fmt.Println("\nLook for: the picture inside | |, nothing drawn outside it, no stray characters.")
	fmt.Print("Press Enter to delete the image and leave the cells: ")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Print(kitty.Delete(id, tmux))
	fmt.Println("deleted: the box should now be empty (no picture, no leftover pixels).")
}

// testCard is a 600x400 picture with a coloured border and a cross, so
// scaling, position and clipping errors are easy to see.
func testCard() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			c := color.RGBA{uint8(x * 255 / 600), uint8(y * 255 / 400), 160, 255}
			switch {
			case x < 8 || x >= 592 || y < 8 || y >= 392:
				c = color.RGBA{255, 255, 255, 255}
			case x == 300 || y == 200:
				c = color.RGBA{0, 0, 0, 255}
			case x < 100 && y < 100:
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
