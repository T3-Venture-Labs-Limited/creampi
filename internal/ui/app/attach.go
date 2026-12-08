package app

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/editor"
)

var markerRe = regexp.MustCompile(`\[Image #(\d+)\]`)

type attachedMsg struct {
	img images.Image
	err error
}

// attachClipboard reads an image from the clipboard in the background. When the
// clipboard holds text instead, the text is pasted as if the terminal had pasted it.
func (m *Model) attachClipboard() tea.Cmd {
	cb, store := m.clipboard, m.store
	return func() tea.Msg {
		b, err := cb.Read()
		if err != nil {
			if text := cb.ReadText(); text != "" {
				return tea.PasteMsg{Content: text}
			}
			return attachedMsg{err: err}
		}
		im, err := store.Add(b, "clipboard.png")
		return attachedMsg{img: im, err: err}
	}
}

// attachFile adds an image file (pasted path, typed path or @ choice).
func (m *Model) attachFile(path string) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		im, err := store.AddFile(path)
		return attachedMsg{img: im, err: err}
	}
}

func (m *Model) onAttached(msg attachedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast("image: " + msg.err.Error())
	}
	var why tea.Cmd
	if m.imageHint != "" { // thumbnails are off: say why, once, when it first matters
		why = m.announceOnce("warning", m.imageHint)
		m.imageHint = ""
	}
	m.nextImg++
	n := m.nextImg
	if m.attached == nil {
		m.attached = map[int]images.Image{}
	}
	m.attached[n] = msg.img
	m.ed.Insert(fmt.Sprintf("[Image #%d] ", n))
	m.syncCompl()
	return tea.Batch(why, m.showToast(fmt.Sprintf("attached %s (%d×%d)", msg.img.Name, msg.img.W, msg.img.H)))
}

// usedImages lists the attachments whose marker is still in the text, in order.
// A marker the user deleted drops its image.
func (m *Model) usedImages(text string) []images.Image {
	seen := map[int]bool{}
	var nums []int
	for _, sub := range markerRe.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(sub[1])
		if _, ok := m.attached[n]; ok && !seen[n] {
			seen[n] = true
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	out := make([]images.Image, 0, len(nums))
	for _, n := range nums {
		out = append(out, m.attached[n])
	}
	return out
}

func (m *Model) clearAttachments() {
	m.attached, m.nextImg, m.imgConfirmed = nil, 0, false
}

// sees reports whether the current model takes image input. Unknown counts as
// yes, so a missing field never nags.
func (m *Model) sees() bool {
	if !m.gotInput {
		return true
	}
	for _, in := range m.modelInput {
		if in == "image" {
			return true
		}
	}
	return false
}

// payloads prepares the model copies off the UI goroutine.
func payloads(imgs []images.Image) ([]map[string]any, error) {
	var out []map[string]any
	for _, im := range imgs {
		data, mime, err := images.ForModel(im.Original)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", im.Name, err)
		}
		out = append(out, images.Payload(data, mime))
	}
	return out, nil
}

// warnNoImages asks before sending an image to a model that cannot see it.
func (m *Model) warnNoImages(text string, alt bool) {
	m.pendingText, m.pendingAlt = text, alt
	m.picker = "imgwarn"
	m.OpenDialog(dialog.Frame{
		Title: "This model will not see the image",
		Items: []dialog.Item{{Label: "Send anyway"}, {Label: "Don't send"}},
		Help:  "enter choose · esc back",
	})
}

func (m *Model) imgWarnChoice() tea.Cmd {
	top := m.dialogs.Top()
	yes := top != nil && top.Cursor == 0
	m.picker = ""
	m.closeDialog()
	if !yes {
		return nil
	}
	m.imgConfirmed = true
	return m.submit(m.pendingText, m.pendingAlt)
}

// sendWithImages sends a prompt, steer or follow-up with its attachments.
func (m *Model) sendWithImages(typ, text string, imgs []images.Image) tea.Cmd {
	return m.sendTyped(typ, text, imgs, false)
}

// sendTyped sends a prompt; typed marks it first as typed by the user, waiting at most a second.
func (m *Model) sendTyped(typ, text string, imgs []images.Image, typed bool) tea.Cmd {
	be := m.be
	return func() tea.Msg {
		if tm, ok := be.(typedMarker); ok && typed {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = tm.MarkTyped(ctx, text) // best effort: the prompt goes either way
			cancel()
		}
		cmd := map[string]any{"type": typ, "message": text}
		if len(imgs) > 0 {
			ps, err := payloads(imgs)
			if err != nil {
				return errMsg{"image", err}
			}
			cmd["images"] = ps
		}
		if _, err := be.Call(context.Background(), cmd); err != nil {
			return errMsg{typ, err}
		}
		return nil
	}
}

// pathFromMention turns an @ image choice into an absolute path.
func (m *Model) mentionPath(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(m.cwd, strings.TrimPrefix(rel, "./"))
}

// isExtensionCommand is a /command an extension registered: Pi runs it, and it never becomes a turn.
func (m *Model) isExtensionCommand(text string) bool {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "/") {
		return false
	}
	name, _, _ := strings.Cut(t[1:], " ")
	return m.classify(name) == editor.Extension
}
