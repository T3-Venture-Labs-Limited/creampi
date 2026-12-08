package chat

import (
	"strings"
	"time"
)

// OutlineRow is one entry of the conversation's outline: a prompt, an answer or, when asked for, a note.
type OutlineRow struct {
	ID   string
	Kind string    // "prompt", "answer" or "note"
	Text string    // the first line of the text
	At   time.Time // when a prompt was sent, when known
	// Hidden says the row is inside a folded summary: going there opens the summary first.
	Hidden bool
}

// Outline lists the conversation's prompts and answers in order, with the notes between them when notes is true. Rows inside a
// folded summary are listed too.
func (l *List) Outline(notes bool) []OutlineRow {
	var out []OutlineRow
	for i, it := range l.items {
		var kind, text string
		var at time.Time
		switch x := it.(type) {
		case *TextItem:
			if strings.TrimSpace(x.text) == "" {
				continue
			}
			kind, text, at = "answer", x.text, x.at
			if x.User {
				kind = "prompt"
			}
		case *AssistantText:
			if strings.TrimSpace(x.text) == "" {
				continue
			}
			kind, text = "answer", x.text
			if l.isNoteAt(i) {
				kind = "note"
			}
		default:
			continue
		}
		if kind == "note" && !notes {
			continue
		}
		out = append(out, OutlineRow{ID: it.ID(), Kind: kind, Text: firstLine(text), At: at, Hidden: l.hiddenAt(i)})
	}
	return out
}

// firstLine is the first line that has something in it, its words joined by single spaces.
func firstLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if f := strings.Join(strings.Fields(ln), " "); f != "" {
			return strings.TrimLeft(f, "#> ")
		}
	}
	return ""
}

// Goto puts the cursor on the first line of the item with this id, opening the folded summary it is in first, and shows it from
// its start (see showFromStart). It reports whether the item exists.
func (l *List) Goto(id string) bool {
	i, ok := l.byID[id]
	if !ok {
		return false
	}
	if sum, folded := l.fold[id]; folded && l.hiddenAt(i) {
		l.SetExpandedKeepView(sum, true)
	}
	if l.contentLines(i) == 0 {
		return false
	}
	l.onLine(lineRef{i, 0}, 0)
	l.wantCol = l.cursor.Col
	l.syncFollow()
	l.showFromStart()
	return true
}

// Turn is a prompt of the user, where it is in the conversation and what it was.
type Turn struct {
	PromptID string
	Number   int // its place among the prompts, counting from 1
	At       time.Time
	Line     string // the first line of the prompt
}

// TurnAt is the turn the item at index i belongs to: the last prompt at or before it. It is false when no prompt comes before.
func (l *List) TurnAt(i int) (Turn, bool) {
	n := 0
	var out Turn
	found := false
	for j, it := range l.items {
		t, ok := it.(*TextItem)
		if !ok || !t.User {
			continue
		}
		n++
		if j <= i {
			out, found = Turn{PromptID: t.id, Number: n, At: t.at, Line: firstLine(t.text)}, true
		}
	}
	return out, found
}

// LastTurn is the turn of the last prompt.
func (l *List) LastTurn() (Turn, bool) { return l.TurnAt(len(l.items) - 1) }

// MarkTurn puts the number of annotations on the line that closes the turn of this prompt, or takes the mark away with 0.
func (l *List) MarkTurn(promptID string, n int) {
	i, ok := l.byID[promptID]
	if !ok {
		return
	}
	var rule *ReplyRule
	for j := i + 1; j < len(l.items); j++ {
		if t, ok := l.items[j].(*TextItem); ok && t.User {
			break
		}
		if r, ok := l.items[j].(*ReplyRule); ok {
			rule = r
		}
	}
	if rule != nil && rule.marks != n {
		rule.marks = n
		l.Changed()
	}
}
