package chat

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Grid limits for a transcript thumbnail, in terminal cells.
const (
	MaxCols = 40
	MaxRows = 10
)

// ImageItem is one picture in the transcript: a user attachment or an image
// returned by a tool. With graphics it reserves a grid of placeholder cells;
// without, it is one line "[Image #N] name (W×H)".
type ImageItem struct {
	id      string
	Key     string // hash of the picture, shared by identical pictures
	Label   string // "Image #1"
	Name    string
	W, H    int
	Data    []byte // the picture, for thumbnails and "open"
	Mime    string
	graphic bool
	// Look returns the Kitty id that currently shows this key at cols×rows,
	// or false while the upload has not happened.
	Look    func(key string, cols, rows int) (int, bool)
	version int
}

// NewImageItem makes an image row.
func NewImageItem(id, key, label, name, mime string, w, h int, data []byte) *ImageItem {
	return &ImageItem{id: id, Key: key, Label: label, Name: name, Mime: mime, W: w, H: h, Data: data}
}

func (i *ImageItem) ID() string   { return i.id }
func (i *ImageItem) Version() int { return i.version }

// Configure says whether thumbnails can be drawn and where to look ids up.
func (i *ImageItem) Configure(graphic bool, look func(string, int, int) (int, bool)) {
	i.graphic, i.Look = graphic, look
	i.version++
}

// Touch makes the list redraw this row (an upload finished or was removed).
func (i *ImageItem) Touch() { i.version++ }

// Grid is the size of the placeholder block at a given item width.
func (i *ImageItem) Grid(width int) (cols, rows int) {
	return kitty.Cells(i.W, i.H, min(MaxCols, max(width-2, 4)), MaxRows)
}

// Marker is the text form used without graphics.
func (i *ImageItem) Marker() string {
	return fmt.Sprintf("[%s] %s (%d×%d)", i.Label, i.Name, i.W, i.H)
}

func (i *ImageItem) Render(width int, st *theme.Styles, _ bool) []string {
	if !i.graphic {
		return []string{ansi.Truncate(st.Muted.Render(i.Marker()), max(width, 1), "…")}
	}
	cols, rows := i.Grid(width)
	caption := st.Muted.Render(i.Marker())
	out := []string{ansi.Truncate(caption, max(width, 1), "…")}
	if i.Look != nil {
		if id, ok := i.Look(i.Key, cols, rows); ok {
			for _, ln := range kitty.Placeholders(id, cols, rows) {
				out = append(out, "  "+ln)
			}
			return out
		}
	}
	// Not uploaded yet: keep the height so the layout does not jump.
	blank := strings.Repeat(" ", cols+2)
	for r := 0; r < rows; r++ {
		out = append(out, blank)
	}
	return out
}

// CopyText is the marker, which is what plain text can say about a picture.
func (i *ImageItem) CopyText() string { return i.Marker() }
