package images

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func pngOf(w, h int, noisy bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if noisy {
				img.Set(x, y, color.RGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), 255})
			} else {
				img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestAddStoresPrivatelyByHashAndReportsSize(t *testing.T) {
	s := NewStore(t.TempDir())
	im, err := s.Add(pngOf(30, 20, false), "shot.png")
	if err != nil {
		t.Fatal(err)
	}
	if im.W != 30 || im.H != 20 || im.Mime != "image/png" || im.Name != "shot.png" || len(im.ID) != 64 {
		t.Fatalf("%+v", im)
	}
	st, err := os.Stat(im.Path)
	if err != nil || st.Mode().Perm() != 0o600 || filepath.Base(im.Path) != im.ID+".png" {
		t.Fatalf("cache file %v %v", st, err)
	}
	again, _ := s.Add(pngOf(30, 20, false), "other.png")
	if again.Path != im.Path {
		t.Fatal("same bytes should reuse the cache file")
	}
	if _, err := s.Add([]byte("not an image"), "x"); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestPruneRemovesOnlyOldFiles(t *testing.T) {
	s := NewStore(t.TempDir())
	old, _ := s.Add(pngOf(5, 5, false), "")
	fresh, _ := s.Add(pngOf(6, 6, false), "")
	past := time.Now().Add(-31 * 24 * time.Hour)
	_ = os.Chtimes(old.Path, past, past)
	if n := s.Prune(); n != 1 {
		t.Fatalf("pruned %d", n)
	}
	if _, err := os.Stat(old.Path); !os.IsNotExist(err) {
		t.Fatal("old file kept")
	}
	if _, err := os.Stat(fresh.Path); err != nil {
		t.Fatal("fresh file removed")
	}
}

func TestSmallImageIsSentAsIs(t *testing.T) {
	orig := pngOf(100, 80, false)
	got, mime, err := ForModel(orig)
	if err != nil || !bytes.Equal(got, orig) || mime != "image/png" {
		t.Fatalf("%v %s", err, mime)
	}
}

func TestLargeImageIsScaledToTwoThousandPixels(t *testing.T) {
	got, mime, err := ForModel(pngOf(4000, 1000, false))
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(got))
	if cfg.Width != 2000 || cfg.Height != 500 || mime != "image/png" {
		t.Fatalf("%dx%d %s", cfg.Width, cfg.Height, mime)
	}
}

func TestHeavyImageIsShrunkUnderTheEncodedLimit(t *testing.T) {
	orig := pngOf(1900, 1900, true) // noise barely compresses: well over 4.5 MB as PNG
	if base64.StdEncoding.EncodedLen(len(orig)) <= MaxEncoded {
		t.Skip("test image was not heavy enough")
	}
	got, mime, err := ForModel(orig)
	if err != nil {
		t.Fatal(err)
	}
	if n := base64.StdEncoding.EncodedLen(len(got)); n > MaxEncoded {
		t.Fatalf("encoded %d bytes", n)
	}
	if _, _, err := image.Decode(bytes.NewReader(got)); err != nil {
		t.Fatalf("result does not decode (%s): %v", mime, err)
	}
}

func TestThumbnailIsAtMost480(t *testing.T) {
	th, w, h, err := Thumbnail(pngOf(1200, 800, false))
	if err != nil || w != 480 || h != 320 {
		t.Fatalf("%d x %d %v", w, h, err)
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(th))
	if cfg.Width != 480 {
		t.Fatalf("decoded %d", cfg.Width)
	}
	_, w, h, _ = Thumbnail(pngOf(40, 30, false))
	if w != 40 || h != 30 {
		t.Fatal("small images must not be enlarged")
	}
}

func TestJPEGKeepsItsFormatWhenSmall(t *testing.T) {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 50, 50)), nil)
	_, mime, err := ForModel(b.Bytes())
	if err != nil || mime != "image/jpeg" {
		t.Fatalf("%s %v", mime, err)
	}
}

func TestPayloadShape(t *testing.T) {
	p := Payload([]byte("abc"), "image/png")
	if p["type"] != "image" || p["mimeType"] != "image/png" || p["data"] != "YWJj" {
		t.Fatalf("%v", p)
	}
}

func TestIsImagePath(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "shot.png")
	_ = os.WriteFile(f, pngOf(4, 4, false), 0o600)
	txt := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(txt, []byte("x"), 0o600)
	for _, in := range []string{f, "  " + f + "\n", `"` + f + `"`, "file://" + f} {
		if p, ok := IsImagePath(in); !ok || p != f {
			t.Errorf("%q -> %q %v", in, p, ok)
		}
	}
	for _, in := range []string{txt, filepath.Join(dir, "missing.png"), "a.png\nb.png", "", dir} {
		if _, ok := IsImagePath(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestClipboardPrefersWlPasteThenXclipThenFails(t *testing.T) {
	img := pngOf(8, 8, false)
	have := map[string]bool{}
	var used []string
	c := Clipboard{
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("missing")
		},
		Output: func(n string, _ ...string) ([]byte, error) { used = append(used, n); return img, nil },
	}
	have["wl-paste"], have["xclip"] = true, true
	if b, err := c.Read(); err != nil || used[0] != "wl-paste" || len(b) == 0 {
		t.Fatalf("%v %v", used, err)
	}
	have["wl-paste"] = false
	used = nil
	if _, err := c.Read(); err != nil || used[0] != "xclip" {
		t.Fatalf("%v %v", used, err)
	}
	have["xclip"] = false
	if _, err := c.Read(); !errors.Is(err, ErrNoClipboardImage) {
		t.Fatalf("%v", err)
	}
	have["wl-paste"] = true
	c.Output = func(string, ...string) ([]byte, error) { return []byte("text, not an image"), nil }
	if _, err := c.Read(); !errors.Is(err, ErrNoClipboardImage) {
		t.Fatalf("text on the clipboard: %v", err)
	}
	if got := c.ReadText(); got != "text, not an image" {
		t.Fatalf("ReadText %q", got)
	}
	have["wl-paste"] = false
	if got := c.ReadText(); got != "" {
		t.Fatalf("no tool: ReadText %q", got)
	}
}
