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

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
)

// testImage is a 240×144 picture (a 20×6 cell grid) built so that any wrong size is
// obvious at a glance: a white border, a diagonal, and a different colour in each corner
// (red top-left, green top-right, blue bottom-left, yellow bottom-right). If the corners
// on the right are missing, the picture was drawn narrower than its grid.
func testImage() []byte {
	const w, h = 240, 144
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 0x20, G: 0x1f, B: 0x26, A: 0xff}
	white := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := bg
			switch {
			case x < 3 || y < 3 || x >= w-3 || y >= h-3:
				c = white
			case x < 28 && y < 28:
				c = color.RGBA{R: 0xe0, G: 0x30, B: 0x30, A: 0xff}
			case x >= w-28 && y < 28:
				c = color.RGBA{R: 0x30, G: 0xc0, B: 0x50, A: 0xff}
			case x < 28 && y >= h-28:
				c = color.RGBA{R: 0x30, G: 0x60, B: 0xe0, A: 0xff}
			case x >= w-28 && y >= h-28:
				c = color.RGBA{R: 0xe8, G: 0xd0, B: 0x30, A: 0xff}
			case abs(x*h-y*w) < 2*w: // the diagonal
				c = white
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// runImageTest draws the test picture the way creampi draws a thumbnail and says what it
// decided and why, so a thumbnail that does not appear can be told apart from one that is
// drawn wrong. It is for a person to look at: run it in the terminal that has the problem.
func runImageTest() error {
	cfg := config.Load(config.Path())
	graphics, hint := imageSupport(cfg.Images, os.Getenv, tmuxPassthrough)
	inTmux := os.Getenv("TMUX") != ""

	say := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	say("creampi image-test")
	say("")
	say("  images setting        %s", orDash(cfg.Images, "auto"))
	say("  TERM / TERM_PROGRAM   %s / %s", orDash(os.Getenv("TERM"), "-"), orDash(os.Getenv("TERM_PROGRAM"), "-"))
	say("  Ghostty vars          GHOSTTY_RESOURCES_DIR=%s", orDash(os.Getenv("GHOSTTY_RESOURCES_DIR"), "(not set)"))
	if inTmux {
		say("  tmux                  %s, allow-passthrough %s", tmuxVersion(), orDash(tmuxPassthrough(), "(not set)"))
		// The variables above describe whatever started the tmux server. The terminal in
		// front of you is the attached client, which can be another one (over SSH, say).
		say("  tmux client now       %s", orDash(tmuxClient(), "unknown"))
	} else {
		say("  tmux                  not inside tmux")
	}
	if os.Getenv("GHOSTTY_RESOURCES_DIR") != "" {
		say("  Ghostty               %s", firstLine(ghosttyVersion()))
	}
	say("  creampi would draw    %v", graphics)
	if inTmux {
		say("")
		say("  (The Ghostty lines come from the terminal that started tmux. If \"tmux client now\"")
		say("   is not xterm-ghostty, or you are connected by SSH, the terminal in front of you")
		say("   may not be that Ghostty.)")
	}
	if hint != "" {
		say("  hint                  %s", hint)
	}
	say("")
	if !graphics {
		say("creampi would show image markers here, not thumbnails, so there is nothing to draw.")
		say("Fix what the lines above say (or set images to \"on\" in Settings) and run this again.")
		return nil
	}

	const id, cols, rows = 1, 20, 6
	fmt.Print(kitty.Transmit(id, testImage(), cols, rows, inTmux))
	for _, ln := range kitty.Placeholders(id, cols, rows) {
		fmt.Println(ln)
	}
	say("%s", "|"+strings.Repeat("-", cols-2)+"|   <- this line is exactly 20 cells wide")
	say("")
	say("What you should see above: a picture as wide as the line under it, with a white")
	say("border and four coloured corners (red top-left, green top-right, blue bottom-left,")
	say("yellow bottom-right) joined by a diagonal.")
	say("")
	say("  all four corners, as wide as the line   -> thumbnails work here")
	say("  only the left part (no green or yellow) -> the terminal draws it too narrow")
	say("  nothing, or blank cells                 -> the terminal does not show it")
	say("")
	fmt.Print("Press Enter to remove the picture. ")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Print(kitty.Delete(id, inTmux))
	return nil
}

func orDash(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// tmuxClient describes the terminal of the tmux client that was last active: the one the
// user is looking at, which can differ from the terminal whose variables the pane inherited.
func tmuxClient() string {
	out, err := exec.Command("tmux", "display-message", "-p", "#{client_termname}  features: #{client_termfeatures}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// tmuxVersion and ghosttyVersion ask the two programs for their own version line.
func tmuxVersion() string {
	out, err := exec.Command("tmux", "-V").CombinedOutput()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func ghosttyVersion() string {
	out, err := exec.Command("ghostty", "--version").CombinedOutput()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
