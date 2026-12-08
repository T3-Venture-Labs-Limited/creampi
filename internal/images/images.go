// Package images turns pasted or referenced pictures into what creampi needs:
// a private cache copy, a model copy small enough for the provider, and a
// thumbnail (design D13).
package images

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register the decoder
)

const (
	// MaxSide is the longest side of the copy sent to the model.
	MaxSide = 2000
	// MaxEncoded is the largest base64 payload sent for one image: 4.5 MB.
	MaxEncoded = 4_500_000
	// ThumbSide is the longest side of a thumbnail.
	ThumbSide = 480
	// KeepFor is how long cached originals live.
	KeepFor = 30 * 24 * time.Hour
)

// Image is one cached picture.
type Image struct {
	ID       string // sha256 of the original bytes
	Path     string // cached original
	Name     string // file name shown to the user
	W, H     int
	Mime     string
	Original []byte `json:"-"`
}

// Store is the cache directory (~/.cache/creampi/images).
type Store struct {
	Dir string
	Now func() time.Time
}

// NewStore places the cache under cacheHome (usually $XDG_CACHE_HOME).
func NewStore(cacheHome string) *Store {
	return &Store{Dir: filepath.Join(cacheHome, "creampi", "images"), Now: time.Now}
}

// DefaultStore uses the user cache directory.
func DefaultStore() *Store {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return NewStore(d)
}

var mimes = map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}

// Add stores image bytes (0600), named by their hash, and reports their size.
func (s *Store) Add(b []byte, name string) (Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return Image{}, fmt.Errorf("not an image: %w", err)
	}
	sum := sha256.Sum256(b)
	id := hex.EncodeToString(sum[:])
	ext := map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif", "webp": ".webp"}[format]
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return Image{}, err
	}
	p := filepath.Join(s.Dir, id+ext)
	if _, err := os.Stat(p); err != nil {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return Image{}, err
		}
	}
	if name == "" {
		name = "image" + ext
	}
	return Image{ID: id, Path: p, Name: name, W: cfg.Width, H: cfg.Height, Mime: mimes[format], Original: b}, nil
}

// AddFile reads an image file into the cache.
func (s *Store) AddFile(path string) (Image, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Image{}, err
	}
	return s.Add(b, filepath.Base(path))
}

// Prune removes cached originals older than KeepFor.
func (s *Store) Prune() int {
	ents, _ := os.ReadDir(s.Dir)
	n := 0
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		if s.Now().Sub(info.ModTime()) > KeepFor {
			if os.Remove(filepath.Join(s.Dir, e.Name())) == nil {
				n++
			}
		}
	}
	return n
}

func decode(b []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

func fit(src image.Image, side int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return src
	}
	scale := float64(side) / float64(max(w, h))
	nw, nh := max(int(float64(w)*scale), 1), max(int(float64(h)*scale), 1)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func flatten(img image.Image) image.Image {
	// JPEG has no alpha: draw on white so transparent areas are not black.
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(out, b, img, b.Min, draw.Over)
	return out
}

// ForModel returns the bytes and MIME type to send to the model: the original
// when it is already small enough, else a scaled copy that fits MaxSide and
// MaxEncoded (base64).
func ForModel(orig []byte) ([]byte, string, error) {
	img, err := decode(orig)
	if err != nil {
		return nil, "", err
	}
	_, format, _ := image.DecodeConfig(bytes.NewReader(orig))
	b := img.Bounds()
	if b.Dx() <= MaxSide && b.Dy() <= MaxSide && base64.StdEncoding.EncodedLen(len(orig)) <= MaxEncoded && format != "webp" && format != "gif" {
		return orig, mimes[format], nil
	}
	side := MaxSide
	for i := 0; i < 8; i++ {
		scaled := fit(img, side)
		var buf bytes.Buffer
		if err := png.Encode(&buf, scaled); err != nil {
			return nil, "", err
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) <= MaxEncoded {
			return buf.Bytes(), "image/png", nil
		}
		for q := 90; q >= 50; q -= 20 {
			buf.Reset()
			if err := jpeg.Encode(&buf, flatten(scaled), &jpeg.Options{Quality: q}); err != nil {
				return nil, "", err
			}
			if base64.StdEncoding.EncodedLen(buf.Len()) <= MaxEncoded {
				return buf.Bytes(), "image/jpeg", nil
			}
		}
		side = side * 3 / 4
	}
	return nil, "", errors.New("image cannot be made small enough")
}

// Thumbnail is a PNG of at most ThumbSide on the longest side, plus its size.
func Thumbnail(orig []byte) ([]byte, int, int, error) {
	img, err := decode(orig)
	if err != nil {
		return nil, 0, 0, err
	}
	t := fit(img, ThumbSide)
	var buf bytes.Buffer
	if err := png.Encode(&buf, t); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), t.Bounds().Dx(), t.Bounds().Dy(), nil
}

// Payload is one entry of the RPC `images` field.
func Payload(data []byte, mime string) map[string]any {
	return map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(data), "mimeType": mime}
}

// IsImagePath reports whether text is a single path to an existing image
// file (quotes and a file:// prefix are tolerated).
func IsImagePath(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if t == "" || strings.ContainsAny(t, "\n\r") {
		return "", false
	}
	t = strings.Trim(t, `"'`)
	t = strings.TrimPrefix(t, "file://")
	switch strings.ToLower(filepath.Ext(t)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return "", false
	}
	if st, err := os.Stat(t); err != nil || st.IsDir() {
		return "", false
	}
	return t, true
}

// Clipboard reads an image from the system clipboard.
type Clipboard struct {
	LookPath func(string) (string, error)
	Output   func(name string, args ...string) ([]byte, error)
}

// SystemClipboard uses wl-paste or xclip.
func SystemClipboard() Clipboard {
	return Clipboard{LookPath: exec.LookPath, Output: func(n string, a ...string) ([]byte, error) {
		return exec.Command(n, a...).Output()
	}}
}

// ErrNoClipboardImage means the clipboard holds no image or no tool exists.
var ErrNoClipboardImage = errors.New("no image on the clipboard")

// Read returns PNG (or other image) bytes from the clipboard.
func (c Clipboard) Read() ([]byte, error) {
	tools := []struct {
		name string
		args []string
	}{
		{"wl-paste", []string{"--type", "image/png"}},
		{"xclip", []string{"-selection", "clipboard", "-t", "image/png", "-o"}},
	}
	for _, t := range tools {
		if _, err := c.LookPath(t.name); err != nil {
			continue
		}
		b, err := c.Output(t.name, t.args...)
		if err == nil && len(b) > 0 {
			if _, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil {
				return b, nil
			}
		}
	}
	return nil, ErrNoClipboardImage
}

// ReadText returns the clipboard's text, or "" when it holds none or no tool exists.
// ctrl+v falls back to it: a terminal may send ctrl+v for its paste key (Omarchy's
// Super+V sends ctrl+shift+v, which some terminal configs turn into ctrl+v), and a
// paste key that pastes nothing because the clipboard held text is a broken paste.
func (c Clipboard) ReadText() string {
	tools := []struct {
		name string
		args []string
	}{
		{"wl-paste", []string{"--no-newline", "--type", "text"}},
		{"xclip", []string{"-selection", "clipboard", "-o"}},
		{"pbpaste", nil},
	}
	for _, t := range tools {
		if _, err := c.LookPath(t.name); err != nil {
			continue
		}
		if b, err := c.Output(t.name, t.args...); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}

var _ = gif.Decode // keep GIF decoding registered
