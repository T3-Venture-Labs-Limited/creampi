package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func attachModel(t *testing.T, be *fakeBackend) *Model {
	t.Helper()
	m := newModel(be)
	m.store = images.NewStore(t.TempDir())
	return m
}

func lastCall(be *fakeBackend, typ string) map[string]any {
	be.mu.Lock()
	defer be.mu.Unlock()
	for i := len(be.calls) - 1; i >= 0; i-- {
		if be.calls[i]["type"] == typ {
			return be.calls[i]
		}
	}
	return nil
}

func TestCtrlVPastesClipboardImageAsNumberedMarker(t *testing.T) {
	be := &fakeBackend{}
	m := attachModel(t, be)
	m.clipboard = images.Clipboard{
		LookPath: func(string) (string, error) { return "/bin/wl-paste", nil },
		Output:   func(string, ...string) ([]byte, error) { return testPNG(40, 30), nil },
	}
	typeText(m, "look: ")
	pressRunKey(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if m.ed.Value() != "look: [Image #1] " {
		t.Fatalf("editor %q", m.ed.Value())
	}
	pressRunKey(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if !strings.HasSuffix(m.ed.Value(), "[Image #2] ") {
		t.Fatalf("second marker: %q", m.ed.Value())
	}
}

func pressRunKey(m *Model, k tea.KeyPressMsg) {
	_, cmd := m.Update(k)
	run(m, cmd)
}

func TestNoClipboardImageToasts(t *testing.T) {
	m := attachModel(t, &fakeBackend{})
	m.clipboard = images.Clipboard{LookPath: func(string) (string, error) { return "", errors.New("none") }}
	pressRunKey(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if !strings.Contains(m.toast, "no image") || m.ed.Value() != "" {
		t.Fatalf("toast %q editor %q", m.toast, m.ed.Value())
	}
}

func TestCtrlVPastesClipboardTextWhenThereIsNoImage(t *testing.T) {
	// Omarchy's Super+V reaches creampi as ctrl+v in some terminal setups; text must still paste.
	m := attachModel(t, &fakeBackend{})
	m.clipboard = images.Clipboard{
		LookPath: func(string) (string, error) { return "/bin/wl-paste", nil },
		Output: func(_ string, args ...string) ([]byte, error) {
			if strings.Contains(strings.Join(args, " "), "image/png") {
				return nil, errors.New("no image/png")
			}
			return []byte("hello from the clipboard"), nil
		},
	}
	typeText(m, "say: ")
	pressRunKey(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if m.ed.Value() != "say: hello from the clipboard" {
		t.Fatalf("editor %q toast %q", m.ed.Value(), m.toast)
	}
}

func TestPastedImagePathBecomesAMarkerAndIsSentOnSubmit(t *testing.T) {
	be := &fakeBackend{}
	m := attachModel(t, be)
	f := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(f, testPNG(64, 48), 0o600); err != nil {
		t.Fatal(err)
	}
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	if m.ed.Value() != "[Image #1] " {
		t.Fatalf("editor %q (the path must not appear)", m.ed.Value())
	}
	typeText(m, "what is this?")
	pressRun(m, "enter")
	c := lastCall(be, "prompt")
	if c == nil {
		t.Fatalf("no prompt sent: %v", be.types())
	}
	imgs, _ := c["images"].([]map[string]any)
	if len(imgs) != 1 || imgs[0]["type"] != "image" || imgs[0]["mimeType"] != "image/png" || imgs[0]["data"] == "" {
		t.Fatalf("payload %+v", c["images"])
	}
	if c["message"] != "[Image #1] what is this?" {
		t.Fatalf("message %q", c["message"])
	}
	if m.attached != nil || m.nextImg != 0 {
		t.Fatal("attachments must reset after sending")
	}
}

func TestDeletingTheMarkerDropsTheImage(t *testing.T) {
	be := &fakeBackend{}
	m := attachModel(t, be)
	f := filepath.Join(t.TempDir(), "a.png")
	_ = os.WriteFile(f, testPNG(8, 8), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	m.ed.SetValue("no image any more")
	pressRun(m, "enter")
	if c := lastCall(be, "prompt"); c == nil || c["images"] != nil {
		t.Fatalf("a deleted marker still sent an image: %+v", c)
	}
}

func TestSteerCarriesImagesToo(t *testing.T) {
	be := &fakeBackend{}
	m := attachModel(t, be)
	f := filepath.Join(t.TempDir(), "a.png")
	_ = os.WriteFile(f, testPNG(8, 8), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	m.Update(ev("agent_start", `{}`))
	typeText(m, "see this")
	pressRun(m, "enter")
	if c := lastCall(be, "steer"); c == nil || c["images"] == nil {
		t.Fatalf("steer without images: %+v", c)
	}
}

func TestModelWithoutImageInputWarnsAndAsks(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_state" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"t","provider":"p","input":["text"]}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := attachModel(t, be)
	run(m, m.loadFacts())
	f := filepath.Join(t.TempDir(), "a.png")
	_ = os.WriteFile(f, testPNG(8, 8), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	typeText(m, "look")
	pressRun(m, "enter")
	if lastCall(be, "prompt") != nil {
		t.Fatal("sent without asking")
	}
	if !strings.Contains(screen(m), "will not see the image") || m.ed.Value() == "" {
		t.Fatalf("no warning or the draft was lost:\n%s", screen(m))
	}
	skipGraceNow(m)
	pressRun(m, "enter") // Send anyway
	if c := lastCall(be, "prompt"); c == nil || c["images"] == nil {
		t.Fatalf("not sent after confirming: %v", be.types())
	}
}

func skipGraceNow(m *Model) {}

func TestDecliningTheWarningKeepsTheDraft(t *testing.T) {
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_state" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"t","provider":"p","input":["text"]}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
	m := attachModel(t, be)
	run(m, m.loadFacts())
	f := filepath.Join(t.TempDir(), "a.png")
	_ = os.WriteFile(f, testPNG(8, 8), 0o600)
	_, cmd := m.Update(tea.PasteMsg{Content: f})
	run(m, cmd)
	typeText(m, "look")
	pressRun(m, "enter")
	pressRun(m, "j")
	pressRun(m, "enter") // Don't send
	if lastCall(be, "prompt") != nil || !strings.Contains(m.ed.Value(), "look") {
		t.Fatalf("declining must send nothing and keep the draft: %q", m.ed.Value())
	}
}

func TestAtImageChoiceAttachesInsteadOfInsertingThePath(t *testing.T) {
	m := attachModel(t, &fakeBackend{})
	dir := t.TempDir()
	m.cwd = dir
	_ = os.WriteFile(filepath.Join(dir, "logo.png"), testPNG(10, 10), 0o600)
	m.filesCache = []string{"logo.png", "main.go"}
	m.filesFor = dir
	typeText(m, "see @logo")
	pressRun(m, "enter")
	if m.ed.Value() != "see [Image #1] " {
		t.Fatalf("editor %q", m.ed.Value())
	}
}
