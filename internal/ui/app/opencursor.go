package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/openable"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// What `o`, `gf`, `gx` and `O` open: the target under the chat cursor.

type openMode int

const (
	openAny  openMode = iota // o: a picture, a link, a file, a tool row's file
	openLink                 // gx: only a link
	openFile                 // gf: only a file or a folder
)

// openEntry is one thing `O` lists.
type openEntry struct {
	image bool
	t     openable.Target
}

func (e openEntry) label() string {
	switch {
	case e.image:
		return "picture"
	case e.t.Kind == openable.Link:
		return "link   " + e.t.Text
	}
	l := "file   " + e.t.Text
	if e.t.Line > 0 {
		l += ":" + strconv.Itoa(e.t.Line)
		if e.t.Col > 0 {
			l += ":" + strconv.Itoa(e.t.Col)
		}
	}
	return l
}

// openText is the text of an item laid out without wrapping, which is where its targets are looked
// for, so a link a row had to wrap is still one target.
func (m *Model) openText(it chat.Item) string {
	return chat.PlainText(it, 4000, &m.styles)
}

// cursorFragment is the run of non-space characters under the chat cursor on its row.
func (m *Model) cursorFragment() string {
	c, ok := m.list.Cursor()
	if !ok {
		return ""
	}
	tl, ok := m.list.TextLineAt(c.Idx, c.Line)
	if !ok || tl.Empty() {
		return ""
	}
	return openable.Fragment(m.list.TextOf(c.Idx, c.Line), c.Col-tl.Start)
}

// openAtCursor opens what is under the chat cursor, as far as mode allows.
func (m *Model) openAtCursor(mode openMode) tea.Cmd {
	it, ok := m.list.CursorItem()
	if !ok {
		return m.showToast(openNothingNotice)
	}
	if _, isImage := it.(*chat.ImageItem); isImage && mode == openAny {
		return m.openSelectedImage()
	}
	frag := m.cursorFragment()
	var matches []openable.Target
	for _, t := range openable.Find(m.openText(it)) {
		if mode == openLink && t.Kind != openable.Link || mode == openFile && t.Kind != openable.Path {
			continue
		}
		if t.Contains(frag) {
			matches = append(matches, t)
		}
	}
	switch {
	case len(matches) == 1:
		return m.openEntry(openEntry{t: matches[0]}, false)
	case len(matches) > 1:
		return m.openList(m.entriesOf(it, mode))
	}
	// the file a tool row's call names, which `o` falls back to
	var rowFile *openable.Target
	if mode == openAny {
		if row, ok := it.(*chat.ToolRow); ok {
			if f, ok := row.File(); ok {
				rowFile = &openable.Target{Kind: openable.Path, Raw: f, Text: f}
			}
		}
	}
	// the word under the cursor may name a file that has no dot or slash in it, such as Makefile
	if t, ok := openable.Candidate(frag); ok && !(mode == openLink && t.Kind != openable.Link) && !(mode == openFile && t.Kind != openable.Path) {
		bare := t.Kind == openable.Path && !strings.ContainsAny(t.Text, "/.")
		if t.Kind == openable.Path {
			return m.openTarget(t, bare, rowFile)
		}
		return m.openEntry(openEntry{t: t}, false)
	}
	if rowFile != nil {
		return m.openTarget(*rowFile, false, nil)
	}
	switch mode {
	case openLink:
		return m.showToast("no link under the cursor")
	case openFile:
		return m.showToast("no file path under the cursor")
	}
	return m.showToast(openNothingNotice)
}

// openEntry opens one thing. bare says it is a guess at a plain word.
func (m *Model) openEntry(e openEntry, bare bool) tea.Cmd {
	switch {
	case e.image:
		return m.openSelectedImage()
	case e.t.Kind == openable.Link:
		return m.openLink(e.t.Text)
	}
	return m.openTarget(e.t, bare, nil)
}

// entriesOf lists everything the item holds that can be opened, in reading order, each once.
func (m *Model) entriesOf(it chat.Item, mode openMode) []openEntry {
	var out []openEntry
	if _, ok := it.(*chat.ImageItem); ok && mode == openAny {
		out = append(out, openEntry{image: true})
	}
	for _, t := range openable.Find(m.openText(it)) {
		if mode == openLink && t.Kind != openable.Link || mode == openFile && t.Kind != openable.Path {
			continue
		}
		out = append(out, openEntry{t: t})
	}
	if row, ok := it.(*chat.ToolRow); ok && mode == openAny {
		if f, ok := row.File(); ok {
			dup := false
			for _, e := range out {
				dup = dup || e.t.Kind == openable.Path && (e.t.Text == f || e.t.Raw == f)
			}
			if !dup {
				out = append(out, openEntry{t: openable.Target{Kind: openable.Path, Raw: f, Text: f}})
			}
		}
	}
	return out
}

// openListCursor is `O`: a list of everything in the item under the cursor.
func (m *Model) openListCursor() tea.Cmd {
	it, ok := m.list.CursorItem()
	if !ok {
		return m.showToast("nothing here to open")
	}
	entries := m.entriesOf(it, openAny)
	if len(entries) == 0 {
		return m.showToast("nothing here to open: no picture, file path or link in this message")
	}
	return m.openList(entries)
}

func (m *Model) openList(entries []openEntry) tea.Cmd {
	m.opn.list = entries
	f := dialog.Frame{Title: "Open", Help: "j/k move · enter open · esc close"}
	for _, e := range entries {
		f.Items = append(f.Items, dialog.Item{Label: e.label()})
	}
	m.palette = false
	m.picker = "openlist"
	m.OpenDialog(f)
	return nil
}

// openListAccept opens the highlighted entry of the list.
func (m *Model) openListAccept() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.opn.list) {
		return nil
	}
	e := m.opn.list[top.Cursor]
	m.picker = ""
	m.closeDialog()
	return m.openEntry(e, false)
}
