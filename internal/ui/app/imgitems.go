package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

type imgBlock struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Mime string `json:"mimeType"`
}

// imageItemsOf turns the image blocks of a message into transcript rows, one
// per picture. A block that cannot be decoded still shows as a marker.
func imageItemsOf(idPrefix string, content json.RawMessage, th *thumbs) []chat.Item {
	var blocks []imgBlock
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	var out []chat.Item
	n := 0
	for _, b := range blocks {
		if b.Type != "image" || b.Data == "" {
			continue
		}
		n++
		raw, err := base64.StdEncoding.DecodeString(b.Data)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		w, h := 0, 0
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
			w, h = cfg.Width, cfg.Height
		}
		ext := "png"
		if i := strings.IndexByte(b.Mime, '/'); i >= 0 {
			ext = strings.TrimPrefix(b.Mime[i+1:], "x-")
		}
		it := chat.NewImageItem(fmt.Sprintf("%s-img%d", idPrefix, n), hex.EncodeToString(sum[:]),
			fmt.Sprintf("Image #%d", n), "image."+ext, b.Mime, w, h, raw)
		if th != nil {
			it.Configure(th.on, th.look)
		}
		out = append(out, it)
	}
	return out
}
