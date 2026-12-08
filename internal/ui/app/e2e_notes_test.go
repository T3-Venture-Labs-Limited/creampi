package app

import (
	"strings"
	"testing"
)

// Real Pi, fake model: text written before a tool call arrives as a note, the turn's last text as its answer, and when the
// turn finishes the notes fold with the tool rows.
func TestE2ETextBeforeAToolCallIsANoteAndTheFinishedTurnFoldsItWithTheTools(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.say(`CALL SAY I will check the files first.;;bash {"command":"echo one"};;bash {"command":"echo two"}`)
	l.pump("the turn to finish", func() bool { return !l.m.working && strings.Contains(screen(l.m), "tools") })
	out := screen(l.m)
	if !strings.Contains(out, "2 tools · 1 note · bash 2") {
		t.Fatalf("the summary counts the note:\n%s", out)
	}
	if strings.Contains(out, "› I will check the files first.") { // the prompt itself holds the words, so look for the note's mark
		t.Errorf("the folded note is still on screen:\n%s", out)
	}
	// open the turn: the note is on the rail behind its mark, above the tools
	var sum string
	for _, it := range l.m.list.Items() {
		if strings.HasPrefix(it.ID(), "fold:") {
			sum = it.ID()
		}
	}
	if sum == "" {
		t.Fatal("no summary")
	}
	l.m.list.SetExpanded(sum, true)
	l.m.Render()
	open := screen(l.m)
	note := strings.Index(open, "│ › I will check the files first.")
	tool := strings.Index(open, "✓ $ echo one")
	if note < 0 || tool < 0 || note > tool {
		t.Fatalf("the opened turn shows the note above its tools:\n%s", open)
	}
	if !strings.Contains(open, "ok") {
		t.Errorf("the answer follows:\n%s", open)
	}
}
