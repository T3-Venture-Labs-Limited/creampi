// Package layout computes the screen regions (design D4). It is pure: the same
// inputs always give the same rectangles, so it is tested without a terminal.
package layout

import "image"

// Mode is the responsive layout in effect.
type Mode int

const (
	TooSmall Mode = iota
	Compact       // one-line header, no sidebar
	Wide          // chat + 32-column sidebar
)

func (m Mode) String() string { return [...]string{"too-small", "compact", "wide"}[m] }

// Thresholds from the screen-layout spec.
const (
	WideMinCols      = 120
	WideMinRows      = 30
	SidebarWidth     = 32 // the sidebar, below WideSidebarFrom columns
	WideSidebarWidth = 58 // from WideSidebarFrom columns: room for the full creampi wordmark (54 wide)
	WideSidebarFrom  = 150
	MinCols          = 40 // below these creampi shows "terminal too small"
	MinRows          = 10
	MinEditorRows    = 1  // the prompt box is at least one text row high
	MaxEditorRows    = 15 // editor text rows; the box adds a border row above and below
	DetailsRows      = 10 // the details panel's height when there is room: the two bands and eight rows between
)

// SidebarWidthFor is the sidebar's width in a terminal w columns wide: wider on a wide terminal, so the
// chat keeps at least 92 columns and the sidebar can draw the whole wordmark.
func SidebarWidthFor(w int) int {
	if w >= WideSidebarFrom {
		return WideSidebarWidth
	}
	return SidebarWidth
}

// Input describes what the regions need.
type Input struct {
	W, H         int
	EditorRows   int  // text rows currently in the editor (1..MaxEditorRows)
	QueueRows    int  // queued steer/follow-up pills above the editor
	AboveRows    int  // extension widgets above the editor
	StatusRows   int  // extension status line (0 or 1)
	BelowRows    int  // extension widgets below the editor
	SidebarShown bool // user toggle (ctrl+d) for the wide layout
	DetailsOpen  bool // compact details panel
	Landing      bool // the start screen is showing: no sidebar and no header, the screen says it all
}

// Layout is the result. Rectangles are in screen coordinates, half-open.
type Layout struct {
	Mode     Mode
	Header   image.Rectangle // compact only
	Chat     image.Rectangle
	Queue    image.Rectangle
	Above    image.Rectangle // widgets above the editor
	Status   image.Rectangle
	Editor   image.Rectangle // includes its border
	Below    image.Rectangle // widgets below the editor
	Sidebar  image.Rectangle // wide only
	Details  image.Rectangle // compact + open only; overlays the top of the chat
	ModeLine image.Rectangle // always the bottom row (unless too small)
}

func rect(x0, y0, x1, y1 int) image.Rectangle { return image.Rect(x0, y0, x1, y1) }

// Compute lays out the screen.
func Compute(in Input) Layout {
	var l Layout
	if in.W < MinCols || in.H < MinRows {
		l.Mode = TooSmall
		return l
	}
	l.Mode = Compact
	if in.W >= WideMinCols && in.H >= WideMinRows {
		l.Mode = Wide
	}
	showSidebar := l.Mode == Wide && in.SidebarShown && !in.Landing

	mainW := in.W
	if showSidebar {
		mainW = in.W - SidebarWidthFor(in.W)
	}
	l.ModeLine = rect(0, in.H-1, in.W, in.H)
	bodyH := in.H - 1 // everything above the mode line

	editorRows := min(max(in.EditorRows, MinEditorRows), MaxEditorRows)
	editorH := editorRows + 2
	// Never let the editor and fixed rows squeeze the chat below 3 rows.
	fixed := editorH + in.QueueRows + in.AboveRows + in.StatusRows + in.BelowRows
	top := 0
	if !in.Landing && (l.Mode == Compact || !showSidebar && l.Mode == Wide) {
		// compact header; in wide-with-sidebar-hidden we also show it
		l.Header = rect(0, 0, mainW, 1)
		top = 1
	}
	if bodyH-top-fixed < 3 {
		editorRows = max(1, editorRows-(3-(bodyH-top-fixed)))
		editorH = editorRows + 2
		fixed = editorH + in.QueueRows + in.AboveRows + in.StatusRows + in.BelowRows
	}
	chatH := bodyH - top - fixed

	y := top
	l.Chat = rect(0, y, mainW, y+chatH)
	y += chatH
	l.Queue = rect(0, y, mainW, y+in.QueueRows)
	y += in.QueueRows
	l.Above = rect(0, y, mainW, y+in.AboveRows)
	y += in.AboveRows
	l.Status = rect(0, y, mainW, y+in.StatusRows)
	y += in.StatusRows
	l.Editor = rect(0, y, mainW, y+editorH)
	y += editorH
	l.Below = rect(0, y, mainW, y+in.BelowRows)

	if showSidebar {
		l.Sidebar = rect(mainW, 0, in.W, bodyH)
	}
	if in.DetailsOpen && !showSidebar {
		// the panel takes the header's place and covers the top of the chat, leaving it one row
		l.Details = rect(0, 0, mainW, min(DetailsRows, max(3, top+chatH-1)))
	}
	return l
}
