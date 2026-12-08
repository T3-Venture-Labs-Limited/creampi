package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// textModel is a conversation of plain assistant lines, the chat focused, with a recording clipboard.
func textModel(w, h int, lines ...string) (*Model, *[]string) {
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	for i, ln := range lines {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("a%d", i), ln))
	}
	var copied []string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = append(copied, in); return nil },
	}
	m.Render()
	pressRun(m, "tab")
	return m, &copied
}

func cursorOf(m *Model) chat.Cell { c, _ := m.list.Cursor(); return c }

func keysTyped(m *Model, ks ...string) {
	for _, k := range ks {
		pressRun(m, k)
	}
}

// ---- the chat-transcript scenarios ----

func TestCursorMovesAlongLinesThenByWord(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta gamma", "delta epsilon zeta", "eta theta iota", "kappa lambda mu")
	keysTyped(m, "g", "g", "j", "j", "j") // the fourth line
	keysTyped(m, "k", "k", "k")           // and back up three
	if c := cursorOf(m); c.Idx != 0 {
		t.Fatalf("three k from the fourth line: %+v", c)
	}
	keysTyped(m, "j", "j", "j", "k", "k", "k", "w")
	if c := cursorOf(m); c.Idx != 0 || c.Col != 6 {
		t.Fatalf("k k k then w: %+v, want the start of the next word", c)
	}
	if m.list.HasSelection() {
		t.Fatal("moving selected something")
	}
	if !strings.Contains(screen(m), "┌ ") && !strings.Contains(screen(m), "▌ ") {
		t.Fatal("the entry the cursor is in is framed in the margin")
	}
}

func TestTheCursorNeverLandsOnTheMessageBar(t *testing.T) {
	m := chatWith(3)
	pressRun(m, "tab")
	keysTyped(m, "0", "h", "h")
	if c := cursorOf(m); c.Col != 2 {
		t.Fatalf("a user message's text starts after its bar: %+v", c)
	}
}

func TestCtrlDInTheChatPagesAndDoesNotToggleTheDetails(t *testing.T) {
	var lines []string
	for i := 0; i < 80; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m, _ := textModel(100, 30, lines...)
	m.sidebarShown = false
	m.Render()
	keysTyped(m, "g", "g")
	before := cursorOf(m).Idx
	pressRun(m, "ctrl+d")
	if got := cursorOf(m).Idx; got <= before+3 {
		t.Fatalf("ctrl+d moved the cursor from %d to %d: it should move half a page", before, got)
	}
	if m.detailsOpen {
		t.Fatal("ctrl+d in the chat opened the details panel")
	}
	// from the prompt it still toggles the details
	keysTyped(m, "esc")
	if m.focus != keys.Editor {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "ctrl+d")
	if !m.detailsOpen {
		t.Fatal("ctrl+d from the prompt still toggles the details")
	}
}

func TestSpaceFoldsAndUnfoldsTheToolRowUnderTheCursorWhichStaysOnIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq"}}`))
	var out strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&out, "%d\n", i)
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":`+fmt.Sprintf("%q", out.String())+`}]},"isError":false}`))
	m.Resize(100, 30)
	m.Render()
	pressRun(m, "tab")
	keysTyped(m, "g", "g")
	if it, _ := m.list.CursorItem(); it.ID() != "t:c" {
		t.Fatalf("the cursor is in %v", it.ID())
	}
	pressRun(m, "space")
	if !m.list.Expanded("t:c") {
		t.Fatal("space did not expand")
	}
	if it, _ := m.list.CursorItem(); it.ID() != "t:c" || !m.list.CursorVisible() {
		t.Fatal("the cursor must stay on the row, on the screen")
	}
	pressRun(m, "space")
	if m.list.Expanded("t:c") {
		t.Fatal("space did not fold")
	}
}

func TestReadingTenLinesAboveTheEndWhileAReplyStreamsMovesNothing(t *testing.T) {
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m, _ := textModel(100, 30, lines...)
	keysTyped(m, "G")
	for i := 0; i < 10; i++ {
		pressRun(m, "k")
	}
	cur := cursorOf(m)
	i0, l0 := m.list.Offset()
	m.Update(ev("agent_start", `{"type":"agent_start"}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[],"timestamp":1}}`))
	for i := 0; i < 5; i++ {
		m.Update(ev("message_update", fmt.Sprintf(`{"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"streamed words %d "},"message":{"role":"assistant","content":[{"type":"text","text":"streamed words"}],"timestamp":1}}`, i)))
		m.Render()
	}
	if cursorOf(m) != cur {
		t.Fatalf("the cursor moved from %+v to %+v", cur, cursorOf(m))
	}
	if i, l := m.list.Offset(); i != i0 || l != l0 {
		t.Fatalf("the view moved from %d:%d to %d:%d", i0, l0, i, l)
	}
}

func TestWhileThePromptHasTheKeysTheChatFollowsNewOutput(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 30)
	for i := 0; i < 40; i++ {
		m.list.Append(chat.NewAssistant(fmt.Sprintf("a%d", i), fmt.Sprintf("line %02d", i)))
	}
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "esc")
	if m.focus != keys.Editor {
		t.Fatal("setup")
	}
	m.list.Append(chat.NewAssistant("late", "arrived last"))
	m.Render()
	if !strings.Contains(screen(m), "arrived last") {
		t.Fatalf("the prompt has the keys: the chat follows the end\n%s", screen(m))
	}
}

func TestEscInTheChatLeavesForThePromptHidesTheCursorAndShowsInsert(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta", "gamma delta")
	if got := m.mode().Name; got != "NORMAL" {
		t.Fatalf("mode %s", got)
	}
	if !strings.Contains(m.Render(), "\x1b[1;7m") && !strings.Contains(hilite(m.Render()), "⟦") {
		t.Fatalf("no cursor is drawn in the chat:\n%s", hilite(m.Render()))
	}
	pressRun(m, "esc")
	if m.focus != keys.Editor || m.mode().Name != "INSERT" {
		t.Fatalf("focus %v mode %s", m.focus, m.mode().Name)
	}
	if strings.Contains(hilite(m.Render()), "⟦") {
		t.Fatal("the chat cursor is still drawn")
	}
}

// ---- key routing (task 3.4) ----

func TestEscCancelsAPendingGThenASelectionThenLeavesTheChat(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta gamma", "delta epsilon")
	keysTyped(m, "g")
	if m.vim.Pending() != "g" {
		t.Fatalf("pending %q", m.vim.Pending())
	}
	keysTyped(m, "esc")
	if m.vim.Pending() != "" || m.focus != keys.Chat {
		t.Fatalf("esc cancels the half-typed command and stays: pending %q focus %v", m.vim.Pending(), m.focus)
	}
	keysTyped(m, "v", "l", "l")
	if m.visual == visualNone || !m.list.HasVisual() {
		t.Fatal("v should start a selection")
	}
	keysTyped(m, "esc")
	if m.visual != visualNone || m.list.HasSelection() || m.focus != keys.Chat {
		t.Fatalf("esc cancels the selection and stays: visual %v selection %v focus %v", m.visual, m.list.HasSelection(), m.focus)
	}
	keysTyped(m, "esc")
	if m.focus != keys.Editor {
		t.Fatalf("a third esc leaves the chat, focus %v", m.focus)
	}
}

func TestEscStillClosesTheDetailsPanelBeforeLeavingTheChat(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta")
	m.sidebarShown = false
	m.detailsOpen = true
	keysTyped(m, "esc")
	if m.detailsOpen || m.focus != keys.Chat {
		t.Fatalf("details %v focus %v", m.detailsOpen, m.focus)
	}
	keysTyped(m, "esc")
	if m.focus != keys.Editor {
		t.Fatalf("focus %v", m.focus)
	}
}

func TestAHalfTypedCommandIsForgottenWhenTheChatIsLeft(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta")
	keysTyped(m, "y")
	keysTyped(m, "tab")
	if m.vim.Pending() != "" {
		t.Fatalf("pending %q after leaving the chat", m.vim.Pending())
	}
}

func TestAKeyThatDoesNotCompleteACommandIsDroppedWithoutEffect(t *testing.T) {
	m, copied := textModel(100, 30, "alpha beta", "gamma")
	before := cursorOf(m)
	keysTyped(m, "y", "j")
	if cursorOf(m) != before || len(*copied) != 0 || m.vim.Pending() != "" {
		t.Fatalf("yj must do nothing: cursor %+v copied %v pending %q", cursorOf(m), *copied, m.vim.Pending())
	}
	keysTyped(m, "g", "x")
	if cursorOf(m) != before {
		t.Fatalf("gx must do nothing: %+v", cursorOf(m))
	}
}

// ---- visual mode and yank (task 3.6) ----

func TestYipOnAWrappedParagraphCopiesOneLineWithoutTheMargin(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(60, 30)
	a := chat.NewAssistantText("a1", m.md)
	a.Finish(wrappedPara + "\n\nA second paragraph.")
	m.list.Append(a)
	var copied []string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/x", nil }, Run: func(_ string, _ []string, in string) error { copied = append(copied, in); return nil }}
	m.Render()
	pressRun(m, "tab")
	keysTyped(m, "g", "g", "j", "w", "y", "i", "p")
	if len(copied) != 1 || copied[0] != wrappedPara {
		t.Fatalf("copied %q\nwant   %q", copied, wrappedPara)
	}
	if !strings.Contains(m.toast, "copied 1 line") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestVisualLineAcrossMessagesCopiesNineLinesAndEnds(t *testing.T) {
	var lines []string
	for i := 0; i < 30; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m, copied := textModel(100, 30, lines...)
	keysTyped(m, "g", "g", "V")
	if got := m.mode(); got.Name != "V-LINE" {
		t.Fatalf("mode %v", got)
	}
	for i := 0; i < 8; i++ {
		pressRun(m, "j")
	}
	if !m.list.HasVisual() {
		t.Fatal("a motion key must not clear a keyboard selection")
	}
	pressRun(m, "y")
	want := "line 00\nline 01\nline 02\nline 03\nline 04\nline 05\nline 06\nline 07\nline 08"
	if len(*copied) != 1 || (*copied)[0] != want {
		t.Fatalf("copied %q\nwant   %q", *copied, want)
	}
	if m.visual != visualNone || m.list.HasSelection() || m.mode().Name != "NORMAL" || m.focus != keys.Chat {
		t.Fatalf("the selection should end in NORMAL: visual %v mode %s", m.visual, m.mode().Name)
	}
	if !strings.Contains(m.toast, "copied 9 lines") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestVisualByCharacterYanksWhatItCoversAndShowsVisual(t *testing.T) {
	m, copied := textModel(100, 30, "alpha beta gamma")
	keysTyped(m, "g", "g", "0", "w", "v")
	if m.mode().Name != "VISUAL" {
		t.Fatalf("mode %s", m.mode().Name)
	}
	keysTyped(m, "e") // not a chat key: nothing happens
	keysTyped(m, "l", "l", "l")
	if hl := hilite(m.Render()); !strings.Contains(hl, "alpha ⟦") {
		t.Fatalf("the selection is highlighted over text only:\n%s", hl)
	}
	keysTyped(m, "y")
	if len(*copied) != 1 || (*copied)[0] != "beta" {
		t.Fatalf("copied %q, want the four characters under the cursor's path", *copied)
	}
}

func TestVSwitchesKindAndPressedAgainEndsTheSelection(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta", "gamma")
	keysTyped(m, "v")
	if m.mode().Name != "VISUAL" {
		t.Fatal(m.mode().Name)
	}
	keysTyped(m, "V")
	if m.mode().Name != "V-LINE" {
		t.Fatalf("V switches to lines: %s", m.mode().Name)
	}
	keysTyped(m, "V")
	if m.visual != visualNone || m.mode().Name != "NORMAL" {
		t.Fatalf("V again ends it: %s", m.mode().Name)
	}
}

func TestEscCancelsTheSelectionWithoutCopyingAndTheChatKeepsTheKeys(t *testing.T) {
	m, copied := textModel(100, 30, "alpha beta gamma")
	keysTyped(m, "v", "l", "l", "esc")
	if len(*copied) != 0 || m.list.HasSelection() || m.focus != keys.Chat || m.mode().Name != "NORMAL" {
		t.Fatalf("copied %v selection %v focus %v mode %s", *copied, m.list.HasSelection(), m.focus, m.mode().Name)
	}
}

func TestIAndAEndAKeyboardSelectionAndGoToThePrompt(t *testing.T) {
	for _, k := range []string{"i", "a"} {
		m, copied := textModel(100, 30, "alpha beta gamma")
		keysTyped(m, "v", "l", k)
		if m.focus != keys.Editor || m.list.HasSelection() || len(*copied) != 0 || m.visual != visualNone {
			t.Fatalf("%s: focus %v selection %v copied %v", k, m.focus, m.list.HasSelection(), *copied)
		}
	}
}

func TestYYCopiesTheWholeWrappedLineAsOne(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(60, 30)
	a := chat.NewAssistantText("a1", m.md)
	a.Finish("Intro.\n\n" + wrappedPara)
	m.list.Append(a)
	var copied []string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/x", nil }, Run: func(_ string, _ []string, in string) error { copied = append(copied, in); return nil }}
	m.Render()
	pressRun(m, "tab")
	keysTyped(m, "G", "y", "y") // the last row of the wrapped paragraph
	if len(copied) != 1 || copied[0] != wrappedPara {
		t.Fatalf("copied %q\nwant   %q", copied, wrappedPara)
	}
}

func TestYankingAFoldedToolCallGivesItsCommandAndWholeOutput(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq 1 30"}}`))
	var out strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&out, "%d\n", i)
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":`+fmt.Sprintf("%q", out.String())+`}]},"isError":false}`))
	m.Resize(100, 30)
	var copied []string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/x", nil }, Run: func(_ string, _ []string, in string) error { copied = append(copied, in); return nil }}
	m.Render()
	if !strings.Contains(screen(m), "more lines") {
		t.Fatal("setup: the row is folded")
	}
	pressRun(m, "tab")
	pressRun(m, "Y")
	if len(copied) != 1 || !strings.HasPrefix(copied[0], "$ seq 1 30\n1\n2\n") || !strings.HasSuffix(copied[0], "\n30") {
		t.Fatalf("copied %q", copied)
	}
}

func TestYWithNothingTextualUnderTheCursorSaysSo(t *testing.T) {
	m, copied := textModel(100, 30, "")
	keysTyped(m, "Y")
	if len(*copied) != 0 {
		t.Fatalf("copied %v", *copied)
	}
}

func TestAVisualSelectionCanSpanMoreThanOneScreen(t *testing.T) {
	var lines []string
	for i := 0; i < 80; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m, copied := textModel(100, 30, lines...)
	keysTyped(m, "g", "g", "V", "G", "y")
	if len(*copied) != 1 || strings.Count((*copied)[0], "\n") != 79 {
		t.Fatalf("copied %d lines", strings.Count(firstOr(*copied), "\n")+1)
	}
}

func firstOr(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func TestTheModeLineShowsVisualInTheVisualColourAndPlainWhenNot(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta")
	keysTyped(m, "v")
	line := modeLineOf(m)
	if !strings.Contains(line, "VISUAL") {
		t.Fatalf("%q", line)
	}
	if m.modeColour(KindVisual) == m.modeColour(KindNormal) {
		t.Fatal("the visual modes have their own colour")
	}
}

// ---- the cursor drawn (task 3.3) ----

func TestCursorGoldensAtTheTwoSizesChangeNoRowAndNoWidth(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := newModel(&fakeBackend{})
			m.Resize(sz[0], sz[1])
			m.list.Append(chat.NewUser("u1", "what does the cursor look like?"))
			a := chat.NewAssistantText("a1", m.md)
			a.Finish("It is **one cell** on a character of the text.\n\n- a list item that is long enough that it wraps onto a second line here\n- second item")
			m.list.Append(a)
			m.Render()
			before := strings.Split(ansi.Strip(m.Render()), "\n")
			pressRun(m, "tab")
			keysTyped(m, "g", "g", "j", "w", "w")
			after := m.Render()
			plainAfter := strings.Split(ansi.Strip(after), "\n")
			if len(plainAfter) != len(before) {
				t.Fatalf("rows %d → %d", len(before), len(plainAfter))
			}
			for i := range plainAfter[:len(plainAfter)-1] { // the last row is the mode line: INSERT becomes NORMAL
				// the two-column margin takes the entry's frame: what is to the right of it must not move
				if ansi.StringWidth(plainAfter[i]) != ansi.StringWidth(before[i]) || ansi.Cut(plainAfter[i], 2, 400) != ansi.Cut(before[i], 2, 400) {
					t.Fatalf("row %d changed when the cursor appeared:\n%q\n%q", i, before[i], plainAfter[i])
				}
			}
			if hl := hilite(after); strings.Count(hl, "⟦") != 1 {
				t.Fatalf("the cursor must be exactly one cell:\n%s", hl)
			}
			golden.RequireEqual(t, []byte(hilite(after)))
		})
	}
}

func TestTheCursorIsGoneWhenThePromptHasTheKeysAndBackWhereItWasOnReturn(t *testing.T) {
	m, _ := textModel(100, 30, "alpha beta gamma", "delta epsilon")
	keysTyped(m, "g", "g", "w")
	was := cursorOf(m)
	keysTyped(m, "i")
	if strings.Contains(hilite(m.Render()), "⟦") {
		t.Fatal("the cursor is drawn while the prompt has the keys")
	}
	keysTyped(m, "tab")
	if cursorOf(m) != was {
		t.Fatalf("the cursor should be where it was: %+v, was %+v", cursorOf(m), was)
	}
	if strings.Count(hilite(m.Render()), "⟦") != 1 {
		t.Fatal("the cursor should be drawn again")
	}
}
