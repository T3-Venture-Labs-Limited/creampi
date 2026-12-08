// Package editor is the prompt editor: a Bubbles textarea behind our own type
// (design D6) with paste chips, history and submit routing.
package editor

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Paste-chip thresholds from the prompt-editor spec.
const (
	ChipMinLines = 10   // more than this many lines …
	ChipMinChars = 1000 // … or more than this many characters becomes a chip
	MaxRows      = 15
)

// Result describes what an Update did, for the owner to act on.
type Result struct {
	Submit  bool   // enter / alt+enter pressed with the text in Text
	Alt     bool   // submitted with alt+enter
	Text    string // expanded text (chips replaced by their content)
	Notice  string // a toast to show (chip turned into plain text)
	Changed bool   // the text changed
	Rows    int    // current number of text rows
}

// Editor is the prompt input.
type Editor struct {
	ta    textarea.Model
	chips map[string]string // token -> pasted content
	// KbdEnhanced reports that Shift+Enter is distinguishable from Enter.
	KbdEnhanced bool

	// marker is what the first row starts with: one cell wide, so the text never moves
	marker string

	history []string
	histIdx int // len(history) = not browsing
	draft   string
}

// New creates a focused editor.
func New(st *theme.Styles) *Editor {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.DynamicHeight = true
	ta.MinHeight = 1 // one row when empty, growing with the text
	ta.SetHeight(1)
	ta.Placeholder = ""
	// the box around it is drawn by the app: the marker (❯, or the spinner while a turn
	// runs) on the first row, the text aligned under it
	var e *Editor
	ta.SetPromptFunc(3, func(i textarea.PromptInfo) string {
		if i.LineNumber == 0 {
			return " " + e.marker + " "
		}
		return "   "
	})
	ta.MaxHeight = MaxRows
	ta.SetVirtualCursor(false)

	km := textarea.DefaultKeyMap()
	// Enter sends; ctrl+j (always) and shift+enter (when the terminal can tell)
	// insert a newline. Remove bindings that clash with creampi's key table.
	km.InsertNewline = key.NewBinding(key.WithKeys("ctrl+j", "shift+enter"))
	km.SelectAll = key.NewBinding(key.WithDisabled())
	km.CopySelection = key.NewBinding(key.WithDisabled())
	km.Paste = key.NewBinding(key.WithDisabled()) // paste arrives as tea.PasteMsg; ctrl+v is for images
	// alt+d is creampi's: the keyboard to the details. Deleting the next word stays on alt+delete.
	km.DeleteWordForward = key.NewBinding(key.WithKeys("alt+delete", "ctrl+delete"), key.WithHelp("alt+delete", "delete word forward"))
	km.PageUp = key.NewBinding(key.WithKeys("pgup"))
	km.PageDown = key.NewBinding(key.WithKeys("pgdown"))
	for _, b := range []*key.Binding{&km.CharacterForward, &km.CharacterBackward} {
		keys := b.Keys()
		kept := keys[:0:0]
		for _, k := range keys {
			if k != "ctrl+f" && k != "ctrl+b" { // ctrl+f: fleet (change 2), ctrl+b: /btw (change 4)
				kept = append(kept, k)
			}
		}
		b.SetKeys(kept...)
	}
	ta.KeyMap = km

	e = &Editor{ta: ta, chips: map[string]string{}, marker: DefaultMarker}
	e.SetStyles(st)
	e.ta.Focus()
	return e
}

// SetStyles applies theme styles.
func (e *Editor) SetStyles(st *theme.Styles) {
	s := textarea.DefaultDarkStyles()
	s.Focused.Text = st.Base
	s.Focused.Prompt = st.Primary
	s.Focused.Placeholder = st.Faint
	s.Focused.CursorLine = st.Base
	s.Blurred = s.Focused
	s.Blurred.Prompt = st.Faint
	e.ta.SetStyles(s)
}

// DefaultMarker is the prompt's marker while nothing runs.
const DefaultMarker = "❯"

// SetMarker changes the glyph the first row starts with. It must be one cell wide, so
// the text after it does not move; an empty string restores the default.
func (e *Editor) SetMarker(s string) {
	if s == "" {
		s = DefaultMarker
	}
	e.marker = s
}

// SetPlaceholder changes the text shown while the prompt is empty.
func (e *Editor) SetPlaceholder(s string) {
	if e.ta.Placeholder != s {
		e.ta.Placeholder = s
	}
}

// SetWidth sets the text width.
func (e *Editor) SetWidth(w int) { e.ta.SetWidth(max(w, 4)) }

// Focus and Blur follow the app's focus.
func (e *Editor) Focus() tea.Cmd { return e.ta.Focus() }
func (e *Editor) Blur()          { e.ta.Blur() }

// Rows is the number of visible text rows (1..MaxRows).
func (e *Editor) Rows() int { return min(max(e.ta.Height(), 1), MaxRows) }

// Value is the raw text as typed (chips unexpanded).
func (e *Editor) Value() string { return e.ta.Value() }

// Text is the text with chips expanded: what is sent.
func (e *Editor) Text() string { return e.expand(e.ta.Value()) }

// SetValue replaces the content (extension set_editor_text, abort restore).
func (e *Editor) SetValue(s string) {
	e.chips = map[string]string{}
	e.ta.SetValue(s)
	e.ta.CursorEnd()
}

// Insert types text at the cursor (an image marker, for example).
func (e *Editor) Insert(s string) { e.ta.InsertString(s) }

// Clear empties the editor.
func (e *Editor) Clear() { e.SetValue(""); e.histIdx = len(e.history) }

// View renders the text area.
func (e *Editor) View() string { return e.ta.View() }

// Cursor returns the real cursor position inside the editor, or nil.
func (e *Editor) Cursor() *tea.Cursor { return e.ta.Cursor() }

// SetHistory sets earlier prompts (oldest first).
// History returns the prompt history, oldest first.
func (e *Editor) History() []string { return append([]string(nil), e.history...) }

func (e *Editor) SetHistory(h []string) { e.history, e.histIdx = append([]string(nil), h...), len(h) }

func (e *Editor) expand(v string) string {
	for tok, content := range e.chips {
		v = strings.ReplaceAll(v, tok, content)
	}
	return v
}

func (e *Editor) onFirstLine() bool { return e.ta.Line() == 0 && e.ta.LineInfo().RowOffset == 0 }
func (e *Editor) onLastLine() bool {
	li := e.ta.LineInfo()
	return e.ta.Line() == e.ta.LineCount()-1 && li.RowOffset == li.Height-1
}

// Update handles one message.
func (e *Editor) Update(msg tea.Msg) (Result, tea.Cmd) {
	before := e.ta.Value()
	var res Result

	switch m := msg.(type) {
	case tea.PasteMsg:
		// Handled here only: forwarding it to the textarea would insert it again.
		e.paste(m.Content)
		res.Notice = e.reconcileChips(before)
		res.Changed = e.ta.Value() != before
		res.Rows = e.Rows()
		return res, nil
	case tea.KeyPressMsg:
		switch m.String() {
		case "enter", "alt+enter":
			if txt := e.Text(); strings.TrimSpace(txt) != "" {
				res.Submit, res.Alt, res.Text = true, m.String() == "alt+enter", txt
				e.remember(txt)
			}
			res.Rows = e.Rows()
			return res, nil
		case "up":
			if e.onFirstLine() && e.browse(-1) {
				return Result{Changed: true, Rows: e.Rows()}, nil
			}
		case "down":
			if e.onLastLine() && e.histIdx < len(e.history) && e.browse(+1) {
				return Result{Changed: true, Rows: e.Rows()}, nil
			}
		}
		var cmd tea.Cmd
		e.ta, cmd = e.ta.Update(msg)
		res.Notice = e.reconcileChips(before)
		res.Changed = e.ta.Value() != before
		res.Rows = e.Rows()
		return res, cmd
	}
	var cmd tea.Cmd
	e.ta, cmd = e.ta.Update(msg)
	res.Notice = e.reconcileChips(before)
	res.Changed = e.ta.Value() != before
	res.Rows = e.Rows()
	return res, cmd
}

// paste inserts pasted text, as a chip when it is large. Large pastes never
// enter the textarea, which re-renders its whole content on every key.
func (e *Editor) paste(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Count(s, "\n") + 1
	if lines <= ChipMinLines && len(s) <= ChipMinChars {
		e.ta.InsertString(s)
		return
	}
	tok := fmt.Sprintf("[pasted %s lines]", commas(lines))
	for n := 2; ; n++ {
		if _, taken := e.chips[tok]; !taken {
			break
		}
		tok = fmt.Sprintf("[pasted %s lines #%d]", commas(lines), n)
	}
	e.chips[tok] = s
	e.ta.InsertString(tok)
}

// reconcileChips drops the buffers of chips that are no longer intact. If the
// token was removed cleanly (the whole token deleted) nothing is said; if it
// was edited, the rest is now plain text and the user is told.
func (e *Editor) reconcileChips(before string) string {
	after := e.ta.Value()
	if after == before {
		return ""
	}
	notice := ""
	for tok := range e.chips {
		if strings.Contains(after, tok) {
			continue
		}
		delete(e.chips, tok)
		if strings.Contains(before, tok) && strings.Replace(before, tok, "", 1) != after {
			notice = "paste chip edited — it is now plain text"
		}
	}
	return notice
}

func (e *Editor) remember(txt string) {
	if len(e.history) == 0 || e.history[len(e.history)-1] != txt {
		e.history = append(e.history, txt)
	}
	e.histIdx = len(e.history)
}

// browse moves through history; dir -1 = older, +1 = newer.
func (e *Editor) browse(dir int) bool {
	if len(e.history) == 0 {
		return false
	}
	if e.histIdx == len(e.history) {
		e.draft = e.ta.Value()
	}
	n := e.histIdx + dir
	if n < 0 || n > len(e.history) {
		return false
	}
	e.histIdx = n
	if n == len(e.history) {
		e.SetValue(e.draft)
	} else {
		e.SetValue(e.history[n])
	}
	return true
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
