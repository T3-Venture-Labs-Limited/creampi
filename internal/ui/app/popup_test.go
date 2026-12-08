package app

import (
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
)

// popupRig is a chat with a long tool result and a reply, with the chat focused and the cursor on the
// tool row.
func popupRig(t *testing.T, w, h int) (*Model, *[]string) {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	var copied []string
	m.copier = clipRecorder(&copied)
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"count to forty"}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq 1 40"}}`))
	var out []string
	for i := 1; i <= 40; i++ {
		out = append(out, fmt.Sprint(i))
	}
	m.Update(ev("tool_execution_end", fmt.Sprintf(`{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":%q}]}}`, strings.Join(out, "\n"))))
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "g")
	pressRun(m, "g")
	for i := 0; i < 5; i++ { // onto the tool row
		pressRun(m, "J")
		if it, ok := m.list.CursorItem(); ok && it.ID() == "t:c" {
			break
		}
	}
	return m, &copied
}

func TestPOpensTheRowUnderTheCursorInAWindowOfItsOwn(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	pressRun(m, "p")
	if m.pp == nil || m.mode().Name != "MESSAGE" {
		t.Fatalf("popup %v mode %s", m.pp != nil, m.mode().Name)
	}
	out := screen(m)
	// the whole tool result is in it, which the folded row in the chat does not show
	for _, want := range []string{"$ seq 1 40", "↓", "enter quote", "/ search", "v select", "w wrap"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "question") {
		t.Error("the other items must not show in the window")
	}
	assertFits(t, m, 100, 30)
	pressRun(m, "G")
	m.Render()
	if out := screen(m); !strings.Contains(out, "40") || !strings.Contains(out, "↑") {
		t.Errorf("G goes to the end:\n%s", out)
	}
	pressRun(m, "esc")
	if m.pp != nil || m.mode().Name != "NORMAL" {
		t.Errorf("esc closes it and the chat has the keys again: %v %s", m.pp != nil, m.mode().Name)
	}
}

func TestInThePopupYCopiesTheWholeRowAndScrollKeysScroll(t *testing.T) {
	m, copied := popupRig(t, 100, 30)
	pressRun(m, "p")
	pressRun(m, "j")
	pressRun(m, "j")
	if m.pp.scroll != 2 {
		t.Errorf("scroll %d", m.pp.scroll)
	}
	pressRun(m, "ctrl+d")
	pressRun(m, "ctrl+u")
	pressRun(m, "g")
	if m.pp.scroll != 0 {
		t.Errorf("g: %d", m.pp.scroll)
	}
	pressRun(m, "y")
	if len(*copied) != 1 || !strings.Contains((*copied)[0], "seq 1 40") || !strings.Contains((*copied)[0], "\n40") {
		t.Errorf("copied %q", *copied)
	}
	if m.pp == nil {
		t.Error("copying does not close the window")
	}
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: 50, Y: 10, Button: tea.MouseWheelDown}))
	if m.pp.scroll == 0 {
		t.Error("the wheel scrolls it")
	}
}

func TestPOnAMessageShowsItAtFullWidthAndFollowsAStreamingReply(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"explain"}]}}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_update", `{"message":{"role":"assistant"},"assistantMessageEvent":{"type":"text_start","contentIndex":0}}`))
	m.Update(ev("message_update", `{"message":{"role":"assistant"},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"the first words"}}`))
	pressRun(m, "tab")
	pressRun(m, "G")
	pressRun(m, "p")
	if m.pp == nil || !strings.Contains(screen(m), "the first words") {
		t.Fatalf("\n%s", screen(m))
	}
	m.Update(ev("message_update", `{"message":{"role":"assistant"},"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":" and then more words"}}`))
	if !strings.Contains(screen(m), "the first words and then more words") {
		t.Errorf("a reply still being written keeps growing in the window:\n%s", screen(m))
	}
}

func TestPNeedsARowAndIsNotTypedIntoThePromptOrAVisualSelection(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	typeText(m, "p")
	if m.pp != nil || m.ed.Value() != "p" {
		t.Errorf("p in the prompt is a letter: popup %v prompt %q", m.pp != nil, m.ed.Value())
	}
	m2, _ := popupRig(t, 100, 30)
	pressRun(m2, "v")
	pressRun(m2, "p")
	if m2.pp != nil {
		t.Error("p while selecting must not open the window")
	}
}

func TestPopupGoldens(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _ := popupRig(t, sz[0], sz[1])
			pressRun(m, "p")
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}

// ---- Grok Build's pop-up keys ----

func TestEnterOnAnEntryOpensItAndSpaceStillFolds(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	pressRun(m, "space")
	if m.pp != nil {
		t.Fatal("space folds, it does not open")
	}
	pressRun(m, "enter")
	if m.pp == nil || !strings.Contains(screen(m), "$ seq 1 40") {
		t.Fatalf("enter opens the entry under the cursor:\n%s", screen(m))
	}
}

func TestTheEntryUnderTheCursorIsFramedInTheMargin(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	out := screen(m)
	if !strings.Contains(out, "┌ ") || !strings.Contains(out, "└ ") || !strings.Contains(out, "│ ") {
		t.Fatalf("a tool row is framed from its first line to its last:\n%s", out)
	}
	pressRun(m, "v") // a selection replaces the frame: the highlight is the mark
	if strings.Contains(screen(m), "┌ ") {
		t.Error("the frame goes while a selection is made")
	}
	pressRun(m, "esc")
	pressRun(m, "i") // the prompt has the keyboard: no entry is selected
	if strings.Contains(screen(m), "┌ ") {
		t.Error("no frame while the prompt has the keyboard")
	}
}

func TestEnterInThePopupQuotesTheWholeEntryIntoThePrompt(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	m.ed.SetValue("my question")
	pressRun(m, "enter") // open
	pressRun(m, "enter") // quote
	if m.pp != nil || m.focus != keys.Editor {
		t.Fatalf("quoting closes the window and gives the prompt the keyboard: popup %v focus %v", m.pp != nil, m.focus)
	}
	v := m.ed.Value()
	if !strings.HasPrefix(v, "my question\n> ") || !strings.Contains(v, "> $ seq 1 40") || !strings.Contains(v, "> 40") {
		t.Errorf("prompt %q", v)
	}
}

func TestVSelectsLinesAndYCopiesOnlyThose(t *testing.T) {
	m, copied := popupRig(t, 100, 30)
	pressRun(m, "enter")
	pressRun(m, "v")
	pressRun(m, "j")
	pressRun(m, "j")
	if !strings.Contains(screen(m), "extend") {
		t.Errorf("the footer says how to extend:\n%s", screen(m))
	}
	pressRun(m, "y")
	if len(*copied) != 1 {
		t.Fatalf("copied %v", *copied)
	}
	got := strings.Split((*copied)[0], "\n")
	if len(got) != 3 || !strings.Contains(got[0], "$ seq 1 40") || strings.TrimSpace(got[1]) != "1" || strings.TrimSpace(got[2]) != "2" {
		t.Errorf("three lines, without the bars of the transcript: %q", got)
	}
	// quote the selection instead
	pressRun(m, "v")
	pressRun(m, "j")
	pressRun(m, "enter")
	if v := m.ed.Value(); !strings.Contains(v, "> ") || strings.Contains(v, "> 40") {
		t.Errorf("only the selected lines are quoted: %q", v)
	}
}

func TestSlashSearchesAndNAndShiftNMoveBetweenMatches(t *testing.T) {
	m, _ := popupRig(t, 100, 14) // short: line 33 and line 3 are not on screen together
	pressRun(m, "enter")
	typeText(m, "/")
	typeText(m, "3")
	if !strings.Contains(screen(m), "/3▌") {
		t.Errorf("the search field shows what is typed:\n%s", screen(m))
	}
	pressRun(m, "enter")
	if m.pp.search != "3" || len(m.popupMatches()) < 5 {
		t.Fatalf("search %q matches %d", m.pp.search, len(m.popupMatches()))
	}
	first := m.pp.hit
	pressRun(m, "n")
	if m.pp.hit != first+1 {
		t.Errorf("n goes to the next match: %d → %d", first, m.pp.hit)
	}
	pressRun(m, "N")
	pressRun(m, "N")
	if m.pp.hit != len(m.popupMatches())-1 {
		t.Errorf("N past the first wraps to the last: %d of %d", m.pp.hit, len(m.popupMatches()))
	}
	if !strings.Contains(screen(m), "/3 (") { // the title says how many (the footer does on a short screen)
		t.Errorf("the count of matches shows:\n%s", screen(m))
	}
	pressRun(m, "esc") // clears the search before it closes the window
	if m.pp == nil || m.pp.search != "" {
		t.Errorf("esc clears the search first: %+v", m.pp)
	}
	pressRun(m, "esc")
	if m.pp != nil {
		t.Error("then it closes")
	}
}

func TestFFiltersTheLinesToThoseWithTheText(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	pressRun(m, "enter")
	pressRun(m, "f")
	typeText(m, "17")
	pressRun(m, "enter")
	out := screen(m)
	if !strings.Contains(out, "17") || strings.Contains(out, "  16") || !strings.Contains(out, "filter: 17") {
		t.Errorf("only the lines holding 17 remain, and the title says so:\n%s", out)
	}
	pressRun(m, "f")
	typeText(m, "nothing-like-this")
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "no line holds") {
		t.Errorf("an empty result says why:\n%s", screen(m))
	}
	pressRun(m, "esc")
	if m.pp == nil || m.pp.filter != "" {
		t.Error("esc clears the filter first")
	}
}

func TestWWrapsOrCutsAndRSwitchesAMessageToItsRawText(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(60, 24)
	long := strings.Repeat("word ", 40)
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"go"}]}}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_update", `{"message":{"role":"assistant"},"assistantMessageEvent":{"type":"text_start","contentIndex":0}}`))
	m.Update(ev("message_update", `{"message":{"role":"assistant"},"assistantMessageEvent":{"type":"text_end","contentIndex":0,"content":"**bold** `+long+`"}}`))
	pressRun(m, "tab")
	pressRun(m, "G")
	pressRun(m, "enter")
	rows := func() int { _, p := m.popupLines(54); return len(p) }
	wrapped := rows()
	if wrapped < 4 {
		t.Fatalf("a long line wraps: %d rows", wrapped)
	}
	pressRun(m, "w")
	if cut := rows(); cut >= wrapped || !strings.Contains(screen(m), "…") {
		t.Errorf("w cuts long lines instead: %d → %d rows", wrapped, cut)
	}
	pressRun(m, "w")
	if strings.Contains(screen(m), "**bold**") {
		t.Error("a message is shown rendered, not as its markdown")
	}
	pressRun(m, "r")
	if !strings.Contains(screen(m), "**bold**") {
		t.Errorf("r shows the text as the model wrote it:\n%s", screen(m))
	}
	if !strings.Contains(m.popupHelp(), "r raw") || strings.Contains(m.popupHelp(), "copy path") {
		t.Errorf("a message offers raw, not a path: %q", m.popupHelp())
	}
}

func TestShiftYCopiesAToolCallsFilePath(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	var copied []string
	m.copier = clipRecorder(&copied)
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"read it"}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"r","toolName":"read","args":{"path":"/work/src/main.go"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"r","toolName":"read","result":{"content":[{"type":"text","text":"package main"}]}}`))
	pressRun(m, "tab")
	for i := 0; i < 4 && func() bool { it, _ := m.list.CursorItem(); return it == nil || it.ID() != "t:r" }(); i++ {
		pressRun(m, "K")
	}
	pressRun(m, "enter")
	if m.pp == nil || !strings.Contains(m.popupTitle(), "/work/src/main.go") || !strings.Contains(m.popupHelp(), "Y copy path") {
		t.Fatalf("title %q help %q", m.popupTitle(), m.popupHelp())
	}
	pressRun(m, "Y")
	if len(copied) != 1 || copied[0] != "/work/src/main.go" {
		t.Errorf("copied %v", copied)
	}
}

func TestThePopupGivesItsKeysToTheSearchFieldWhileTyping(t *testing.T) {
	m, _ := popupRig(t, 100, 30)
	pressRun(m, "enter")
	pressRun(m, "/")
	typeText(m, "yqwfvn") // letters that are commands elsewhere in the window
	if m.pp == nil || m.pp.input != "yqwfvn" || m.pp.visual || m.pp.nowrap {
		t.Errorf("typed letters are text: %+v", m.pp)
	}
	pressRun(m, "esc")
	if m.pp == nil || m.pp.typing != 0 || m.pp.input != "" {
		t.Error("esc cancels the field and keeps the window")
	}
}
