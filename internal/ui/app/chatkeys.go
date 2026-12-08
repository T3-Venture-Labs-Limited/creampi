package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

// visualKind is the keyboard selection the chat is making.
type visualKind int

const (
	visualNone visualKind = iota
	visualChar            // v: from the cursor where it started to the cursor now, by character
	visualLine            // V: whole lines
)

// chatKey is the chat's keyboard: a cursor on the transcript's text that moves like nvim's, with
// visual selection and yank. vimkeys turns keys into actions; this applies them to the list.
func (m *Model) chatKey(k string) (tea.Model, tea.Cmd) {
	if k == "?" {
		m.helpFull = true
		return m, nil
	}
	m.vim.Selecting = m.visual != visualNone
	r := m.vim.Key(k)
	if r.Pending || r.Dropped { // a half-typed command waits, or was dropped without effect
		return m, nil
	}
	if r.Act.IsMotion() {
		m.list.MoveCursor(r.Act)
		m.extendVisual()
		return m, nil
	}
	selecting := m.visual != visualNone
	switch r.Act {
	case vimkeys.Visual:
		m.toggleVisual(visualChar)
	case vimkeys.VisualLine:
		m.toggleVisual(visualLine)
	case vimkeys.YankSelection:
		return m, m.yankSelection()
	case vimkeys.YankLine:
		return m, m.yankLine()
	case vimkeys.YankParagraph:
		return m, m.yankParagraph()
	case vimkeys.YankItem:
		m.endVisual()
		return m, m.yankItem()
	case vimkeys.ToggleFold:
		if !selecting {
			m.list.ToggleItem()
		}
	case vimkeys.ExpandAll:
		if selecting {
			break
		}
		if !m.list.ExpandAll() {
			m.list.ToggleExpandAll()
		}
		return m, m.showToast("every tool expanded · zM folds them back")
	case vimkeys.CollapseAll:
		if selecting {
			break
		}
		if m.list.ExpandAll() {
			m.list.ToggleExpandAll()
		}
		return m, m.showToast("tools folded to " + m.clock.Density.String())
	case vimkeys.Open:
		if !selecting {
			return m, m.openAtCursor(openAny)
		}
	case vimkeys.OpenLink:
		if !selecting {
			return m, m.openAtCursor(openLink)
		}
	case vimkeys.OpenFile:
		if !selecting {
			return m, m.openAtCursor(openFile)
		}
	case vimkeys.OpenList:
		if !selecting {
			return m, m.openListCursor()
		}
	case vimkeys.OpenPopup:
		if !selecting {
			return m, m.openPopup()
		}
	case vimkeys.Annotate:
		if !selecting {
			return m, m.annotateAtCursor()
		}
	case vimkeys.Outline:
		if !selecting {
			return m, m.openOutline()
		}
	case vimkeys.ToEditor:
		m.setFocus(keys.Editor) // ends a keyboard selection with it
	case vimkeys.Escape:
		return m.chatEsc()
	case vimkeys.FocusRight:
		return m, m.focusSide()
	}
	return m, nil
}

// chatEsc is Esc with the chat focused. It undoes the smallest thing first: a half-typed command,
// then a keyboard selection, then an open details panel, and only then leaves the chat.
func (m *Model) chatEsc() (tea.Model, tea.Cmd) {
	switch {
	case m.vim.Pending() != "":
		m.vim.Reset()
	case m.visual != visualNone:
		m.endVisual()
	case m.detailsOpen:
		m.detailsOpen, m.detailsByFocus = false, false
	default:
		m.setFocus(keys.Editor)
	}
	return m, nil
}

// focusSide is ctrl+w l: the sidebar, or in the header layout the details panel with its first block
// highlighted. It leaves the layout the user chose alone.
func (m *Model) focusSide() tea.Cmd { return m.focusDetails() }

// ---- visual mode ----

// toggleVisual starts a selection at the cursor, switches an active one to the other kind, or
// ends it when the same key is pressed again.
func (m *Model) toggleVisual(k visualKind) {
	cur, ok := m.list.Cursor()
	if !ok {
		return
	}
	switch {
	case m.visual == k:
		m.endVisual()
	case m.visual != visualNone:
		m.visual = k
		m.extendVisual()
	default:
		m.visual = k
		m.list.SetVisual(cur, cur, k == visualLine)
	}
}

// extendVisual carries the head of a keyboard selection to the cursor; its start stays.
func (m *Model) extendVisual() {
	if m.visual == visualNone {
		return
	}
	anchor, ok := m.list.SelectionAnchor()
	cur, has := m.list.Cursor()
	if !ok || !has {
		m.endVisual()
		return
	}
	m.list.SetVisual(anchor, cur, m.visual == visualLine)
}

// endVisual ends a keyboard selection without copying.
func (m *Model) endVisual() {
	m.visual = visualNone
	m.list.ClearVisual()
}

// ---- yank ----

// yank puts text on the clipboard and says how many lines.
func (m *Model) yank(text string) tea.Cmd {
	if strings.TrimSpace(text) == "" {
		return m.showToast("nothing to copy there")
	}
	c := m.copier
	lines := strings.Count(text, "\n") + 1
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text, lines: lines} }
}

// yankSelection is y while selecting: copy it and end it.
func (m *Model) yankSelection() tea.Cmd {
	text := m.list.SelectedText()
	m.endVisual()
	return m.yank(text)
}

// yankLines copies whole rendered lines first..last of an item, joined as a person reads them.
func (m *Model) yankLines(idx, first, last int) tea.Cmd {
	m.list.SetVisual(chat.Cell{Idx: idx, Line: first}, chat.Cell{Idx: idx, Line: last}, true)
	text := m.list.SelectedText()
	m.list.ClearVisual()
	return m.yank(text)
}

// yankLine is yy: the cursor's line, as one line however many rows it wrapped onto.
func (m *Model) yankLine() tea.Cmd {
	cur, ok := m.list.Cursor()
	if !ok {
		return nil
	}
	first, last := m.list.LogicalLine(cur.Idx, cur.Line)
	return m.yankLines(cur.Idx, first, last)
}

// yankParagraph is yip: the run of lines with text around the cursor, within its message.
func (m *Model) yankParagraph() tea.Cmd {
	cur, ok := m.list.Cursor()
	if !ok {
		return nil
	}
	first, last, ok := m.list.ParagraphAt(cur.Idx, cur.Line)
	if !ok {
		return m.showToast("no paragraph here")
	}
	return m.yankLines(cur.Idx, first, last)
}

// yankItem is Y: the whole message or tool row the cursor is in, as plain text, folded or not.
func (m *Model) yankItem() tea.Cmd {
	it, ok := m.list.CursorItem()
	if !ok {
		return nil
	}
	return m.yank(chat.PlainText(it, max(m.list.Width(), 20), &m.styles))
}

var _ = fmt.Sprint
