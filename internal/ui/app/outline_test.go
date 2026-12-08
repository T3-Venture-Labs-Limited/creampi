package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// turnWith adds a prompt, the notes (each followed by two tool calls) and the answer to the chat.
func turnWith(m *Model, n int, prompt string, notes []string, answer string) {
	m.list.Append(chat.NewUser(fmt.Sprintf("u%d", n), prompt))
	for i, note := range notes {
		a := chat.NewAssistantText(fmt.Sprintf("n%d-%d", n, i), m.md)
		a.Finish(note)
		m.list.Append(a)
		for j := 0; j < 2; j++ {
			r := chat.NewToolRow(fmt.Sprintf("c%d-%d-%d", n, i, j), "read", m.clock, m.hl)
			r.Start()
			r.End("ok", false, 1000, nil)
			m.list.Append(r)
		}
	}
	a := chat.NewAssistantText(fmt.Sprintf("a%d", n), m.md)
	a.Finish(answer)
	m.list.Append(a)
}

func outlineModel(t *testing.T, w, h int) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	turnWith(m, 1, "why is the build slow?", []string{"I will read the build files first.", "Now the profile."}, "The build is slow because cgo is on.")
	turnWith(m, 2, "fix it", []string{"Turning cgo off."}, "Done: CGO_ENABLED=0 now.")
	turnWith(m, 3, "thanks", nil, "You are welcome.")
	m.Render()
	pressRun(m, "tab")
	if m.focus != keys.Chat {
		t.Fatal("the chat should have the keyboard")
	}
	return m
}

func outlineText(m *Model) string {
	var rows []string
	for _, it := range m.dialogs.Top().Items {
		rows = append(rows, it.Label)
	}
	return strings.Join(rows, "\n")
}

func TestGOListsPromptsAndAnswersAndEnterGoesToTheChosenOne(t *testing.T) {
	m := outlineModel(t, 100, 30)
	pressRun(m, "g")
	pressRun(m, "O")
	if m.picker != "outline" || m.dialogs.Top() == nil {
		t.Fatalf("gO opened %q", m.picker)
	}
	text := outlineText(m)
	for _, want := range []string{"❯ why is the build slow?", "◆ The build is slow because cgo is on.", "❯ fix it", "◆ Done: CGO_ENABLED=0 now.", "❯ thanks", "◆ You are welcome."} {
		if !strings.Contains(text, want) {
			t.Errorf("the outline lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "I will read") {
		t.Errorf("notes are not listed until n:\n%s", text)
	}
	if mode := m.mode().Name; mode != "OUTLINE" {
		t.Errorf("the mode line says %q", mode)
	}
	// the third answer: go there
	rows := m.outlineRows("")
	third := -1
	for i, r := range rows {
		if r.Text == "The build is slow because cgo is on." {
			third = i
		}
	}
	m.dialogs.Top().Cursor = third
	pressRun(m, "enter")
	if m.dialogs.Len() != 0 || m.focus != keys.Chat {
		t.Fatalf("Enter closes the window and returns to the chat (dialogs %d, focus %v)", m.dialogs.Len(), m.focus)
	}
	c, _ := m.list.Cursor()
	if got := m.list.Items()[c.Idx].ID(); got != "a1" || c.Line != 0 {
		t.Errorf("the cursor is on %s line %d", got, c.Line)
	}
}

func TestNShowsNotesUnderTheirTurnAndFilterNarrowsTheRows(t *testing.T) {
	m := outlineModel(t, 100, 30)
	pressRun(m, "g")
	pressRun(m, "O")
	pressRun(m, "n")
	text := outlineText(m)
	if !strings.Contains(text, "    › I will read the build files first.") || !strings.Contains(text, "    › Turning cgo off.") {
		t.Fatalf("n lists the notes, indented:\n%s", text)
	}
	if order := []string{"❯ why is the build slow?", "› I will read", "› Now the profile.", "◆ The build is slow", "❯ fix it"}; !inOrder(text, order) {
		t.Errorf("the notes are under their turn:\n%s", text)
	}
	pressRun(m, "n")
	if strings.Contains(outlineText(m), "I will read") {
		t.Error("n again hides them")
	}
	pressRun(m, "/")
	for _, r := range "cgo" {
		pressRun(m, string(r))
	}
	got := outlineText(m)
	if !strings.Contains(got, "The build is slow because cgo is on.") || strings.Contains(got, "thanks") {
		t.Errorf("the filter keeps what holds the text:\n%s", got)
	}
}

func inOrder(text string, parts []string) bool {
	at := 0
	for _, p := range parts {
		i := strings.Index(text[at:], p)
		if i < 0 {
			return false
		}
		at += i + len(p)
	}
	return true
}

func TestEnterOnANoteOfAFoldedTurnOpensTheTurnFirst(t *testing.T) {
	m := outlineModel(t, 100, 30)
	m.list.FoldTurns()
	m.Render()
	if strings.Contains(screen(m), "I will read the build files first.") {
		t.Fatal("fixture: the note should be folded away")
	}
	pressRun(m, "g")
	pressRun(m, "O")
	pressRun(m, "n")
	rows := m.outlineRows("")
	i := -1
	for k, r := range rows {
		if r.Text == "Now the profile." {
			i = k
			if !r.Hidden {
				t.Error("the row says it is inside a fold")
			}
		}
	}
	m.dialogs.Top().Cursor = i
	pressRun(m, "enter")
	c, _ := m.list.Cursor()
	if got := m.list.Items()[c.Idx].ID(); got != "n1-1" || c.Line != 0 {
		t.Fatalf("the cursor is on %s line %d", got, c.Line)
	}
	if out := screen(m); !strings.Contains(out, "Now the profile.") || !strings.Contains(out, "▾") {
		t.Errorf("the turn's summary is open and shows the note:\n%s", out)
	}
}

func TestEscClosesTheOutlineWithoutMovingTheCursor(t *testing.T) {
	m := outlineModel(t, 100, 30)
	before, _ := m.list.Cursor()
	pressRun(m, "g")
	pressRun(m, "O")
	m.dialogs.Top().Cursor = 0
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 || m.picker != "" {
		t.Fatalf("esc closes the window: %d %q", m.dialogs.Len(), m.picker)
	}
	if after, _ := m.list.Cursor(); after != before {
		t.Errorf("the cursor moved from %+v to %+v", before, after)
	}
}

func TestTheOutlineFitsA40By10TerminalAndKeepsTheModeLine(t *testing.T) {
	m := outlineModel(t, 40, 10)
	pressRun(m, "g")
	pressRun(m, "O")
	out := screen(m)
	lines := strings.Split(out, "\n")
	if len(lines) != 10 {
		t.Fatalf("%d rows, want 10:\n%s", len(lines), out)
	}
	for i, ln := range lines {
		if w := len([]rune(ln)); w > 40 {
			t.Errorf("row %d is %d wide: %q", i, w, ln)
		}
	}
	if !strings.Contains(out, "OUTLINE") || !strings.Contains(out, "esc close") {
		t.Errorf("the mode line and the help line's end are visible:\n%s", out)
	}
}

func TestTheJumpKeysMoveTheChatCursorAndExtendASelection(t *testing.T) {
	m := outlineModel(t, 100, 30)
	pressRun(m, "g")
	pressRun(m, "g") // the top: the first prompt
	pressRun(m, "]")
	if c, _ := m.list.Cursor(); m.list.Items()[c.Idx].ID() != "a1" {
		t.Fatalf("] goes to the answer: %s", m.list.Items()[c.Idx].ID())
	}
	pressRun(m, "}")
	if c, _ := m.list.Cursor(); m.list.Items()[c.Idx].ID() != "u2" {
		t.Fatalf("} goes to the next prompt: %s", m.list.Items()[c.Idx].ID())
	}
	pressRun(m, "(")
	if c, _ := m.list.Cursor(); m.list.Items()[c.Idx].ID() != "a1" {
		t.Fatalf("( goes back one piece of text: %s", m.list.Items()[c.Idx].ID())
	}
	// while selecting, the jump extends the selection
	pressRun(m, "g")
	pressRun(m, "g")
	pressRun(m, "v")
	pressRun(m, "]")
	if m.visual == visualNone {
		t.Fatal("v starts a selection")
	}
	cur, _ := m.list.Cursor()
	if m.list.Items()[cur.Idx].ID() != "a1" {
		t.Errorf("the selection reaches the next answer: %s", m.list.Items()[cur.Idx].ID())
	}
	if !m.list.HasVisual() {
		t.Error("the selection is still there")
	}
}
