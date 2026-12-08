// Package kitty draws images with the Kitty graphics protocol using Unicode
// placeholders (design D13). An image is uploaded once as a "virtual"
// placement; the layout then reserves cols×rows cells of U+10EEEE characters
// whose foreground colour names the image. The terminal paints the picture in
// those cells, so it scrolls and clips with the text and needs no cursor moves.
package kitty

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"

	kt "github.com/charmbracelet/x/ansi/kitty"
)

const chunkSize = 4096

// MaxID is the largest image id: ids are 256-colour indexes (see Placeholders).
const MaxID = 255

// Transmit uploads a PNG as image id and makes a virtual placement that
// spans cols×rows cells. Nothing is drawn until placeholder cells appear.
func Transmit(id int, png []byte, cols, rows int, tmux bool) string {
	enc := base64.StdEncoding.EncodeToString(png)
	var sb strings.Builder
	for first := true; len(enc) > 0; first = false {
		n := min(chunkSize, len(enc))
		chunk := enc[:n]
		enc = enc[n:]
		more := 0
		if len(enc) > 0 {
			more = 1
		}
		var keys string
		if first {
			keys = fmt.Sprintf("a=T,U=1,f=100,i=%d,c=%d,r=%d,q=2,m=%d", id, cols, rows, more)
		} else {
			keys = fmt.Sprintf("q=2,m=%d", more)
		}
		sb.WriteString(wrap("\x1b_G"+keys+";"+chunk+"\x1b\\", tmux))
	}
	return sb.String()
}

// Delete removes image id and frees its data.
func Delete(id int, tmux bool) string {
	return wrap(fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id), tmux)
}

// wrap puts an escape sequence inside tmux's DCS passthrough: the whole thing
// is framed, and every ESC inside it is doubled.
func wrap(seq string, tmux bool) string {
	if !tmux {
		return seq
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// Placeholders returns rows lines of cols placeholder cells for image id.
// Each cell is U+10EEEE plus a row and a column diacritic. The id rides in the
// foreground colour as a 256-colour index (ids 1–255), which survives colour
// downsampling in tmux and in terminals without true colour.
func Placeholders(id, cols, rows int) []string {
	out := make([]string, rows)
	sgr := "\x1b[38;5;" + strconv.Itoa(id) + "m"
	for r := 0; r < rows; r++ {
		var sb strings.Builder
		sb.WriteString(sgr)
		for c := 0; c < cols; c++ {
			sb.WriteRune(kt.Placeholder)
			sb.WriteRune(kt.Diacritic(r))
			sb.WriteRune(kt.Diacritic(c))
		}
		sb.WriteString("\x1b[39m")
		out[r] = sb.String()
	}
	return out
}

// Pool hands out image ids 1–255 and takes them back.
type Pool struct{ used [MaxID + 1]bool }

// Get returns a free id, or false when all 255 are in use.
func (p *Pool) Get() (int, bool) {
	for i := 1; i <= MaxID; i++ {
		if !p.used[i] {
			p.used[i] = true
			return i, true
		}
	}
	return 0, false
}

// Put frees an id.
func (p *Pool) Put(id int) {
	if id >= 1 && id <= MaxID {
		p.used[id] = false
	}
}

// InUse counts ids handed out.
func (p *Pool) InUse() int {
	n := 0
	for _, u := range p.used {
		if u {
			n++
		}
	}
	return n
}

// Mode is the user's image setting.
type Mode string

const (
	Auto Mode = "auto"
	On   Mode = "on"
	Off  Mode = "off"
)

// Supported decides whether to draw images. Environment variables inherited
// from the real terminal are used, because inside tmux TERM_PROGRAM says tmux.
func Supported(mode Mode, getenv func(string) string) bool {
	switch mode {
	case On:
		return true
	case Off:
		return false
	}
	if strings.EqualFold(getenv("TERM_PROGRAM"), "herdr") {
		return false
	}
	switch strings.ToLower(getenv("TERM_PROGRAM")) {
	case "ghostty", "wezterm":
		return true
	}
	return getenv("GHOSTTY_RESOURCES_DIR") != "" || getenv("KITTY_WINDOW_ID") != "" ||
		strings.Contains(getenv("TERM"), "kitty") || getenv("WEZTERM_EXECUTABLE") != ""
}

// SupportedEnv is Supported with the process environment.
func SupportedEnv(mode Mode) bool { return Supported(mode, os.Getenv) }

// PassthroughOK reports whether tmux forwards graphics escapes
// (`tmux show -gv allow-passthrough` is on or all).
func PassthroughOK(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "all":
		return true
	}
	return false
}

// Cells picks the placeholder grid for an image of w×h pixels so it fits in
// maxCols×maxRows cells. A cell is about twice as tall as wide.
func Cells(w, h, maxCols, maxRows int) (cols, rows int) {
	if w <= 0 || h <= 0 {
		return 1, 1
	}
	cols = maxCols
	rows = (h*cols + w - 1) / w / 2
	if rows < 1 {
		rows = 1
	}
	if rows > maxRows {
		rows = maxRows
		cols = max(min(maxCols, w*rows*2/h), 1)
	}
	return cols, rows
}
