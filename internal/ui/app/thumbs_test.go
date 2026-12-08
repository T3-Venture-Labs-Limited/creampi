package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
)

func b64png(w, h int) string { return base64.StdEncoding.EncodeToString(testPNG(w, h)) }

func imageUserMsg(text string, imgs ...string) string {
	blocks := []string{fmt.Sprintf(`{"type":"text","text":%q}`, text)}
	for _, b := range imgs {
		blocks = append(blocks, fmt.Sprintf(`{"type":"image","data":%q,"mimeType":"image/png"}`, b))
	}
	return `{"role":"user","content":[` + strings.Join(blocks, ",") + `]}`
}

type wire struct{ seqs []string }

func (w *wire) all() string { return strings.Join(w.seqs, "") }
func (w *wire) count(sub string) int {
	n := 0
	for _, s := range w.seqs {
		n += strings.Count(s, sub)
	}
	return n
}

func thumbModel(on, tmux bool) (*Model, *wire) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	w := &wire{}
	m.th.raw = func(s string) tea.Cmd { w.seqs = append(w.seqs, s); return nil }
	m.SetGraphics(on, tmux)
	return m, w
}

func loadHistory(m *Model, msgs ...string) {
	raw := make([]json.RawMessage, len(msgs))
	for i, s := range msgs {
		raw[i] = json.RawMessage(s)
	}
	_, cmd := m.Update(historyMsg{raw})
	run(m, cmd) // older messages arrive in background batches
}

func filler(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf(`{"role":"user","content":"filler line %d"}`, i))
	}
	return out
}

func TestResumedSessionShowsAMarkerWithoutGraphics(t *testing.T) {
	m, w := thumbModel(false, false)
	loadHistory(m, imageUserMsg("what is this", b64png(64, 48)))
	out := screen(m)
	if !strings.Contains(out, "[Image #1] image.png (64×48)") {
		t.Fatalf("marker missing:\n%s", out)
	}
	if strings.Contains(m.Render(), "\x1b_G") || strings.Contains(m.Render(), "\U0010EEEE") || len(w.seqs) != 0 {
		t.Fatal("escape garbage or an upload without graphics")
	}
}

func TestResumedSessionShowsAThumbnail(t *testing.T) {
	m, w := thumbModel(true, false)
	loadHistory(m, imageUserMsg("what is this", b64png(480, 320)))
	if w.count("a=T,U=1,f=100") != 1 {
		t.Fatalf("uploads: %d (%q)", w.count("a=T,U=1,f=100"), w.all())
	}
	raw := m.Render()
	if strings.Count(raw, "\U0010EEEE") < 20 {
		t.Fatalf("no placeholder cells on screen")
	}
	if !strings.Contains(ansi.Strip(raw), "[Image #1] image.png (480×320)") {
		t.Fatal("caption missing")
	}
}

func TestThumbnailFollowsItsMessageOffAndBackOnScreen(t *testing.T) {
	m, w := thumbModel(true, false)
	msgs := append([]string{imageUserMsg("look", b64png(200, 100))}, filler(80)...)
	loadHistory(m, msgs...)
	// the image is at the top, far above the newest messages: not visible, not uploaded
	if w.count("a=T,U=1") != 0 {
		t.Fatalf("uploaded an off-screen picture: %q", w.all())
	}
	m.list.ScrollToTop()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40}) // any update runs the sync
	if w.count("a=T,U=1") != 1 {
		t.Fatalf("not uploaded when scrolled into view: %d", w.count("a=T,U=1"))
	}
	firstID := idOf(w.seqs[0])
	m.list.ScrollToBottom()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if w.count("a=d,d=I,i="+firstID) != 1 {
		t.Fatalf("not deleted when scrolled away: %q", w.all())
	}
	m.list.ScrollToTop()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if w.count("a=T,U=1") != 2 {
		t.Fatalf("not uploaded again on return: %d", w.count("a=T,U=1"))
	}
	if idOf(w.seqs[len(w.seqs)-1]) != firstID {
		t.Error("the freed id should be reused from the pool")
	}
	if m.th.pool.InUse() != 1 {
		t.Fatalf("ids in use: %d", m.th.pool.InUse())
	}
}

func idOf(seq string) string {
	i := strings.Index(seq, "i=")
	if i < 0 {
		return ""
	}
	rest := seq[i+2:]
	if j := strings.IndexAny(rest, ",\x1b;"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func TestQuittingAndSwitchingSessionsDeleteEveryPicture(t *testing.T) {
	m, w := thumbModel(true, false)
	loadHistory(m, imageUserMsg("a", b64png(100, 80)), imageUserMsg("b", b64png(90, 90)))
	if w.count("a=T,U=1") != 2 {
		t.Fatalf("uploads %d", w.count("a=T,U=1"))
	}
	loadHistoryAgain := func() { m.resetList = true; loadHistory(m) }
	loadHistoryAgain()
	if w.count("a=d,d=I") != 2 || m.th.pool.InUse() != 0 {
		t.Fatalf("switch left pictures behind: deletes=%d inUse=%d", w.count("a=d,d=I"), m.th.pool.InUse())
	}
	loadHistory(m, imageUserMsg("c", b64png(70, 70)))
	before := w.count("a=d,d=I")
	cmd := m.quit()
	if cmd == nil {
		t.Fatal("no quit command")
	}
	if w.count("a=d,d=I") <= before {
		t.Fatal("quitting must delete the pictures before leaving")
	}
}

func TestInsideTmuxEverySequenceIsWrapped(t *testing.T) {
	m, w := thumbModel(true, true)
	loadHistory(m, imageUserMsg("x", b64png(120, 60)))
	if len(w.seqs) == 0 {
		t.Fatal("nothing sent")
	}
	for _, s := range w.seqs {
		if !strings.HasPrefix(s, "\x1bPtmux;") || !strings.HasSuffix(s, "\x1b\\") {
			t.Fatalf("unwrapped: %q", s)
		}
	}
}

func TestDraftAttachmentShowsAThumbnailStripAndDeletingTheMarkerRemovesIt(t *testing.T) {
	m, w := thumbModel(true, false)
	m.store = newTestStore(t)
	f := filepath.Join(t.TempDir(), "shot.png")
	_ = os.WriteFile(f, testPNG(300, 200), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	if m.stripRowsNow() != stripRows+1 {
		t.Fatalf("strip rows %d", m.stripRowsNow())
	}
	if w.count("a=T,U=1") != 1 {
		t.Fatalf("draft thumbnail not uploaded: %q", w.all())
	}
	if strings.Count(m.Render(), "\U0010EEEE") < 10 {
		t.Fatal("no thumbnail cells above the editor")
	}
	m.ed.SetValue("no image any more")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if w.count("a=d,d=I") != 1 || m.stripRowsNow() != 0 {
		t.Fatalf("strip not removed: deletes=%d rows=%d", w.count("a=d,d=I"), m.stripRowsNow())
	}
}

func TestDraftStripFallsBackToMarkersWithoutGraphics(t *testing.T) {
	m, w := thumbModel(false, false)
	m.store = newTestStore(t)
	f := filepath.Join(t.TempDir(), "shot.png")
	_ = os.WriteFile(f, testPNG(30, 20), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	if m.stripRowsNow() != 1 || !strings.Contains(screen(m), "[Image #1] shot.png") {
		t.Fatalf("marker strip:\n%s", screen(m))
	}
	if len(w.seqs) != 0 {
		t.Fatal("uploaded without graphics")
	}
}

func TestToolResultImageIsShownUnderItsRow(t *testing.T) {
	m, w := thumbModel(true, false)
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"screenshot","args":{}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"screenshot","result":{"content":[{"type":"text","text":"ok"},{"type":"image","data":"`+b64png(160, 90)+`","mimeType":"image/png"}]},"isError":false,"durationMs":3}`))
	if w.count("a=T,U=1") != 1 || !strings.Contains(screen(m), "[Image #1]") {
		t.Fatalf("uploads=%d\n%s", w.count("a=T,U=1"), screen(m))
	}
}

func TestOpenKeyOpensTheFullPictureInTheViewer(t *testing.T) {
	m, _ := thumbModel(false, false)
	m.store = newTestStore(t)
	loadHistory(m, imageUserMsg("x", b64png(50, 40)))
	var opened string
	old := opener
	opener = func(p string) error { opened = p; return nil }
	t.Cleanup(func() { opener = old })
	pressRun(m, "tab")
	for i := 0; i < 3 && func() bool { it, _ := m.list.CursorItem(); _, ok := it.(*chat.ImageItem); return !ok }(); i++ {
		pressRun(m, "K")
	}
	pressRun(m, "o")
	if opened == "" {
		t.Fatalf("viewer not started; the cursor is on %T", func() chat.Item { it, _ := m.list.CursorItem(); return it }())
	}
	if b, err := os.ReadFile(opened); err != nil || len(b) == 0 {
		t.Fatalf("opened path %s: %v", opened, err)
	}
}

func TestOpenKeyOnATextRowSaysWhatToDo(t *testing.T) {
	m, _ := thumbModel(false, false)
	loadHistory(m, `{"role":"user","content":"just text"}`)
	pressRun(m, "tab")
	pressRun(m, "o")
	if !strings.Contains(m.toast, "cursor on a picture") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestImageRowGolden(t *testing.T) {
	m, _ := thumbModel(false, false)
	loadHistory(m, imageUserMsg("describe it", b64png(1200, 800)))
	var lines []string
	for _, it := range m.list.Items() {
		lines = append(lines, ansi.Strip(strings.Join(it.Render(80, &m.styles, false), "\n")))
	}
	golden.RequireEqual(t, []byte(strings.Join(lines, "\n---\n")+"\n"))
	_ = kitty.MaxID
}

func newTestStore(t *testing.T) *images.Store { return images.NewStore(t.TempDir()) }
