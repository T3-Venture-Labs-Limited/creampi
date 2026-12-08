package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
)

// Draft strip limits (cells): small, because it sits above the editor.
const (
	stripCols = 14
	stripRows = 4
)

type thumbKey struct {
	key        string
	cols, rows int
}

type thumbEntry struct {
	id int
}

// thumbs owns the terminal's copy of every picture currently on screen.
// A picture is uploaded when it comes into view and deleted when it leaves,
// so nothing is left behind when the user scrolls away or the view closes.
type thumbs struct {
	on    bool // graphics are available and allowed
	tmux  bool
	pool  kitty.Pool
	have  map[thumbKey]*thumbEntry
	png   map[string][]byte // thumbnail PNG by picture key
	hint  bool              // the "markers only" hint was already shown
	raw   func(string) tea.Cmd
	sent  int // uploads so far (tests)
	freed int // deletes so far (tests)
}

func newThumbs() *thumbs {
	return &thumbs{have: map[thumbKey]*thumbEntry{}, png: map[string][]byte{}, raw: func(seq string) tea.Cmd { return tea.Raw(seq) }}
}

// look is what image items use to find their Kitty id.
func (t *thumbs) look(key string, cols, rows int) (int, bool) {
	if e, ok := t.have[thumbKey{key, cols, rows}]; ok {
		return e.id, true
	}
	return 0, false
}

// SetGraphics decides whether thumbnails are drawn. Without them every image is
// a one-line marker.
func (m *Model) SetGraphics(on, inTmux bool) {
	m.th.on, m.th.tmux = on, inTmux
}

func (m *Model) thumbPNG(key string, data []byte) []byte {
	if b, ok := m.th.png[key]; ok {
		return b
	}
	b, _, _, err := images.Thumbnail(data)
	if err != nil {
		return nil
	}
	m.th.png[key] = b
	return b
}

type want struct {
	key        thumbKey
	data       []byte
	notifyItem *chat.ImageItem
}

// wanted lists the pictures that must be on screen right now: those in view in
// the transcript, plus the draft attachments above the editor.
func (m *Model) wanted() []want {
	var out []want
	l := m.Layout()
	if l.Mode == 0 {
		return nil
	}
	m.list.SetSize(l.Chat.Dx(), l.Chat.Dy())
	for _, it := range m.list.Visible() {
		if ii, ok := it.(*chat.ImageItem); ok {
			cols, rows := ii.Grid(m.list.Width())
			out = append(out, want{thumbKey{ii.Key, cols, rows}, ii.Data, ii})
		}
	}
	for _, im := range m.usedImages(m.ed.Value()) {
		cols, rows := kitty.Cells(im.W, im.H, stripCols, stripRows)
		out = append(out, want{thumbKey{im.ID, cols, rows}, im.Original, nil})
	}
	return out
}

// syncThumbs uploads what came into view and deletes what left. It returns the
// terminal writes to perform. It is cheap when nothing changed.
func (m *Model) syncThumbs() tea.Cmd {
	t := m.th
	if !t.on {
		return nil
	}
	wanted := m.wanted()
	need := map[thumbKey]bool{}
	for _, w := range wanted {
		need[w.key] = true
	}
	var cmds []tea.Cmd
	for k, e := range t.have { // gone from view: delete and free the id
		if !need[k] {
			cmds = append(cmds, t.raw(kitty.Delete(e.id, t.tmux)))
			t.pool.Put(e.id)
			delete(t.have, k)
			t.freed++
		}
	}
	changed := len(cmds) > 0
	for _, w := range wanted {
		if _, ok := t.have[w.key]; ok {
			continue
		}
		png := m.thumbPNG(w.key.key, w.data)
		id, ok := t.pool.Get()
		if png == nil || !ok {
			continue // no thumbnail possible: the row keeps its marker caption
		}
		t.have[w.key] = &thumbEntry{id: id}
		cmds = append(cmds, t.raw(kitty.Transmit(id, png, w.key.cols, w.key.rows, t.tmux)))
		t.sent++
		changed = true
	}
	if changed {
		m.refreshImageRows()
	}
	return tea.Batch(cmds...)
}

// refreshImageRows makes image rows redraw after an upload or delete.
func (m *Model) refreshImageRows() {
	for _, it := range m.list.Items() {
		if ii, ok := it.(*chat.ImageItem); ok {
			ii.Touch()
		}
	}
}

// clearThumbs deletes everything (session switch, quit).
func (m *Model) clearThumbs() tea.Cmd {
	t := m.th
	var cmds []tea.Cmd
	for k, e := range t.have {
		cmds = append(cmds, t.raw(kitty.Delete(e.id, t.tmux)))
		t.pool.Put(e.id)
		delete(t.have, k)
		t.freed++
	}
	return tea.Batch(cmds...)
}

// configureImage connects a new image row to the manager.
func (m *Model) configureImage(it *chat.ImageItem) {
	it.Configure(m.th.on, m.th.look)
}

// stripLines draws the draft attachments: thumbnails side by side with labels
// when graphics are on, else one marker line.
func (m *Model) stripLines() []string {
	imgs := m.usedImages(m.ed.Value())
	if len(imgs) == 0 {
		return nil
	}
	t := m.th
	if !t.on {
		var parts []string
		for i, im := range imgs {
			parts = append(parts, m.styles.Muted.Render("[Image #"+itoa(m.markerNumber(im, i))+"] "+im.Name))
		}
		return []string{strings.Join(parts, "  ")}
	}
	rows := make([]strings.Builder, stripRows)
	var labels strings.Builder
	for i, im := range imgs {
		cols, rws := kitty.Cells(im.W, im.H, stripCols, stripRows)
		id, ok := t.look(im.ID, cols, rws)
		var grid []string
		if ok {
			grid = kitty.Placeholders(id, cols, rws)
		}
		for r := 0; r < stripRows; r++ {
			cell := strings.Repeat(" ", stripCols)
			if ok && r < len(grid) {
				cell = grid[r] + strings.Repeat(" ", stripCols-cols)
			}
			if i > 0 {
				rows[r].WriteString("  ")
			}
			rows[r].WriteString(cell)
		}
		if i > 0 {
			labels.WriteString("  ")
		}
		lab := "#" + itoa(m.markerNumber(im, i))
		labels.WriteString(m.styles.Muted.Render(lab + strings.Repeat(" ", max(stripCols-len(lab), 0))))
	}
	out := make([]string, 0, stripRows+1)
	for r := range rows {
		out = append(out, rows[r].String())
	}
	return append(out, labels.String())
}

// markerNumber finds the [Image #N] number of an attachment.
func (m *Model) markerNumber(im images.Image, fallback int) int {
	for n, a := range m.attached {
		if a.ID == im.ID {
			return n
		}
	}
	return fallback + 1
}

// stripRowsNow is how many rows the draft strip needs.
func (m *Model) stripRowsNow() int {
	if len(m.usedImages(m.ed.Value())) == 0 {
		return 0
	}
	if !m.th.on {
		return 1
	}
	return stripRows + 1
}

// opener starts the system image viewer; tests replace it.
var opener = systemOpen

// openSelectedImage opens the full picture behind the row the cursor is on.
func (m *Model) openSelectedImage() tea.Cmd {
	it, ok := m.list.CursorItem()
	if !ok {
		return nil
	}
	ii, ok := it.(*chat.ImageItem)
	if !ok {
		return m.showToast("put the cursor on a picture, then press o")
	}
	store, data := m.store, ii.Data
	return func() tea.Msg {
		im, err := store.Add(data, ii.Name)
		if err == nil {
			err = opener(im.Path)
		}
		if err != nil {
			return errMsg{"open image", err}
		}
		return nil
	}
}

// SetImageHint remembers a one-time message to show when the UI opens (for
// example that tmux blocks thumbnails).
func (m *Model) SetImageHint(h string) { m.imageHint = h }
