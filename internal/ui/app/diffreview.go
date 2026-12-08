package app

import (
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// Reviewing in the diff viewer: search, files marked reviewed, and notes for the agent. All of it
// lives in the viewer's memory; the notes leave it only as a draft in the prompt when it closes.

// dvInput is the one-line input of the viewer: a search term or a note.
type dvInput struct {
	kind string // "search" or "note"
	text []rune
	note dvNote // for a note: where it goes
}

// dvNote is a note for the agent. It belongs to the scope it was written in, because line numbers
// differ between scopes.
type dvNote struct {
	scope dvScope
	path  string
	side  byte   // '+' an added or unchanged line, '-' a removed line, 'f' the whole file
	num   string // the line's number on its side ("#n" when the diff has no numbers: its index)
	text  string // a removed line's text, which names it in the draft
	body  string // the note
}

func (n dvNote) sameSpot(o dvNote) bool {
	return n.scope == o.scope && n.path == o.path && n.side == o.side && n.num == o.num
}

// dvMark says a file was reviewed, and what its diff was then.
type dvMark struct {
	hash           uint64 // 0 until the file's diff has been read (a file can be marked while it loads)
	added, removed int
}

// ---- the input line ----

// dvInputKey handles a key while the input has the keyboard.
func (m *Model) dvInputKey(msg tea.KeyPressMsg) tea.Cmd {
	dv := m.dv
	in := dv.input
	switch k := msg.String(); k {
	case "esc", "ctrl+c":
		dv.input = nil
		dv.notesGen++
	case "enter":
		return m.dvInputDone()
	case "backspace":
		if len(in.text) > 0 {
			in.text = in.text[:len(in.text)-1]
		}
	case "ctrl+u":
		in.text = nil
	case "ctrl+w":
		s := strings.TrimRight(string(in.text), " ")
		if i := strings.LastIndex(s, " "); i >= 0 {
			in.text = []rune(s[:i+1])
		} else {
			in.text = nil
		}
	default:
		if msg.Text != "" {
			in.text = append(in.text, []rune(msg.Text)...)
		}
	}
	dv.notesGen++
	return nil
}

// dvPaste puts pasted text in the input, on one line.
func (m *Model) dvPaste(s string) {
	dv := m.dv
	if dv == nil || dv.input == nil {
		return
	}
	s = strings.Join(strings.Fields(s), " ")
	dv.input.text = append(dv.input.text, []rune(s)...)
	dv.notesGen++
}

// dvInputDone keeps what was typed.
func (m *Model) dvInputDone() tea.Cmd {
	dv := m.dv
	in := dv.input
	dv.input = nil
	dv.notesGen++
	switch in.kind {
	case "search":
		dv.search = strings.TrimSpace(string(in.text))
		m.dvDraw() // the matches of the new term
		if dv.search == "" {
			return nil
		}
		n := len(dv.res.Matches)
		m.dvSearchStep(1, true)
		if dv.note == "" {
			dv.note = fmt.Sprintf("%d match%s for %q", n, map[bool]string{true: "", false: "es"}[n == 1], dv.search)
		}
	case "note":
		n := in.note
		n.body = strings.TrimSpace(string(in.text))
		m.dvSetNote(n)
	}
	return nil
}

// dvSetNote adds a note, replaces the one at its spot, or deletes it when it is empty.
func (m *Model) dvSetNote(n dvNote) {
	dv := m.dv
	for i, o := range dv.notes {
		if o.sameSpot(n) {
			if n.body == "" {
				dv.notes = append(dv.notes[:i:i], dv.notes[i+1:]...)
			} else {
				dv.notes[i].body = n.body
			}
			dv.notesGen++
			return
		}
	}
	if n.body != "" {
		dv.notes = append(dv.notes, n)
		dv.notesGen++
	}
}

// ---- search ----

// dvSearchStep moves the cursor to the next (d >= 0) or previous match, wrapping round at the end
// and the start of the file and saying so. With fromCursor, a match on the cursor's own stop counts.
func (m *Model) dvSearchStep(d int, fromCursor bool) {
	dv := m.dv
	if dv.search == "" {
		dv.note = "no search yet: / to search"
		return
	}
	ms := dv.res.Matches
	if len(ms) == 0 {
		dv.note = fmt.Sprintf("no match for %q in this file", dv.search)
		return
	}
	cur, pick := dv.cursor, -1
	if d >= 0 {
		for _, s := range ms {
			if (fromCursor && s >= cur) || (!fromCursor && s > cur) {
				pick = s
				break
			}
		}
		if pick < 0 {
			pick = ms[0]
			dv.note = "search wrapped to the top"
		}
	} else {
		for i := len(ms) - 1; i >= 0; i-- {
			if ms[i] < cur {
				pick = ms[i]
				break
			}
		}
		if pick < 0 {
			pick = ms[len(ms)-1]
			dv.note = "search wrapped to the bottom"
		}
	}
	dv.setCursor(pick)
	dv.follow()
}

// ---- reviewed files ----

func fileHash(lines []diffview.Line) uint64 {
	h := fnv.New64a()
	for _, l := range lines {
		fmt.Fprintf(h, "%c\x00%s\x00%s\x00%s\n", l.Sign, l.Old, l.New, l.Text)
	}
	return h.Sum64()
}

// isReviewed says whether f, a file of scope s, is marked reviewed and its diff is still the one
// that was marked. A diff that has not been read yet counts as unchanged while its line counts are.
func (dv *diffViewer) isReviewed(s dvScope, f dvFile) bool {
	mk, ok := dv.reviewed[dvKey(s, f.path)]
	if !ok || mk.added != f.added || mk.removed != f.removed {
		return false
	}
	switch p := dv.patches[dvKey(s, f.path)]; {
	case f.local:
		return fileHash(f.lines) == mk.hash
	case mk.hash == 0:
		return true // marked before its diff was read: the counts are all there is to compare
	case p != nil && !p.loading && p.err == "":
		return fileHash(p.fd.Lines) == mk.hash
	}
	return true
}

func (dv *diffViewer) reviewedCount(s dvScope) int {
	n := 0
	for _, f := range dv.lists[s].files {
		if dv.isReviewed(s, f) {
			n++
		}
	}
	return n
}

// shown is the indexes of the files of scope s that the list shows: all of them, or only those not
// yet reviewed.
func (dv *diffViewer) shown(s dvScope) []int {
	l := dv.lists[s]
	out := make([]int, 0, len(l.files))
	for i, f := range l.files {
		if dv.onlyOpen && dv.isReviewed(s, f) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func indexOf(xs []int, v int) int {
	for i, x := range xs {
		if x == v {
			return i
		}
	}
	return -1
}

// dvMarkReviewed marks the selected file reviewed, or unmarks it, and selects the next file that is
// not reviewed.
func (m *Model) dvMarkReviewed() tea.Cmd {
	dv := m.dv
	f, ok := dv.cur()
	if !ok {
		return nil
	}
	key := dvKey(dv.scope, f.path)
	if dv.isReviewed(dv.scope, f) {
		delete(dv.reviewed, key)
		dv.note = f.name + " is not reviewed"
		return nil
	}
	mk := dvMark{added: f.added, removed: f.removed}
	if fd, msg := dv.current(); msg == "" {
		mk.hash = fileHash(fd.Lines)
	} else if p := dv.patches[key]; p != nil && p.err != "" {
		dv.note = "the diff could not be read: " + p.err
		return nil
	} // else it is still loading: the mark takes its fingerprint when the diff arrives (see dvPatchDone)
	dv.reviewed[key] = mk
	l := dv.lists[dv.scope]
	for off := 1; off <= len(l.files); off++ {
		i := (dv.sel[dv.scope] + off) % len(l.files)
		if !dv.isReviewed(dv.scope, l.files[i]) {
			dv.sel[dv.scope], dv.scroll, dv.cursor = i, 0, 0
			m.dvKeepVisible()
			return m.dvEnsurePatch()
		}
	}
	dv.note = "every file is reviewed"
	return nil
}

// dvToggleOnlyOpen switches between all files and only the files not yet reviewed.
func (m *Model) dvToggleOnlyOpen() tea.Cmd {
	dv := m.dv
	dv.onlyOpen = !dv.onlyOpen
	sh := dv.shown(dv.scope)
	if dv.onlyOpen && len(sh) > 0 && indexOf(sh, dv.sel[dv.scope]) < 0 {
		dv.sel[dv.scope], dv.scroll, dv.cursor = sh[0], 0, 0
		dv.listTop = 0
		return m.dvEnsurePatch()
	}
	dv.listTop = 0
	m.dvKeepVisible()
	return nil
}

// ---- notes ----

// lineSpot is how a line is told apart from the others of its file: its side and its number.
func lineSpot(l diffview.Line, idx int) (side byte, num string) {
	if l.Sign == diffview.Removed {
		side, num = '-', l.Old
	} else {
		side, num = '+', l.New
	}
	if num == "" {
		num = fmt.Sprintf("#%d", idx)
	}
	return
}

// noteAt is the note at spot n of the current file, if there is one.
func (dv *diffViewer) noteAt(n dvNote) (dvNote, bool) {
	for _, o := range dv.notes {
		if o.sameSpot(n) {
			return o, true
		}
	}
	return dvNote{}, false
}

// stopSpots are the spots a note on the cursor's stop may be at: the added line's, then the removed one's.
func (dv *diffViewer) stopSpots(fd diffview.FileDiff, f dvFile) []dvNote {
	if len(dv.res.Stops) == 0 {
		return nil
	}
	s := dv.res.Stops[dv.cursor]
	var out []dvNote
	if s.New >= 0 {
		side, num := lineSpot(fd.Lines[s.New], s.New)
		out = append(out, dvNote{scope: dv.scope, path: f.path, side: side, num: num})
	}
	if s.Old >= 0 && !(s.New >= 0 && s.Old == s.New) {
		side, num := lineSpot(fd.Lines[s.Old], s.Old)
		out = append(out, dvNote{scope: dv.scope, path: f.path, side: side, num: num, text: fd.Lines[s.Old].Text})
	}
	return out
}

// dvOpenNote opens the note input on the cursor's line, or on the whole file.
func (m *Model) dvOpenNote(file bool) {
	dv := m.dv
	f, ok := dv.cur()
	fd, msg := dv.current()
	if !ok || msg != "" {
		dv.note = "no diff to write a note on"
		return
	}
	n := dvNote{scope: dv.scope, path: f.path, side: 'f'}
	if !file {
		spots := dv.stopSpots(fd, f)
		if len(spots) == 0 {
			dv.note = "no line to write a note on"
			return
		}
		n = spots[0]
		for _, sp := range spots { // edit the note the stop already has
			if _, has := dv.noteAt(sp); has {
				n = sp
				break
			}
		}
	}
	in := &dvInput{kind: "note", note: n}
	if old, has := dv.noteAt(n); has {
		in.text = []rune(old.body)
	}
	dv.input = in
	dv.notesGen++
}

// dvDeleteNote deletes the note on the cursor's stop.
func (m *Model) dvDeleteNote() {
	dv := m.dv
	f, ok := dv.cur()
	fd, msg := dv.current()
	if !ok || msg != "" {
		return
	}
	gone := 0
	for _, sp := range dv.stopSpots(fd, f) {
		if _, has := dv.noteAt(sp); has {
			sp.body = ""
			m.dvSetNote(sp)
			gone++
		}
	}
	if gone == 0 {
		dv.note = "no note on this line"
	}
}

func (dv *diffViewer) noteCount(path string) int {
	n := 0
	for _, o := range dv.notes {
		if o.path == path {
			n++
		}
	}
	return n
}

// dvNoteRows works out the notes drawn in the pane for file f: those under their lines, and those
// that go at the top (the file's own, those written in another scope, and those whose line is no
// longer in the diff). The note being typed is drawn as it is typed.
func (dv *diffViewer) dvNoteRows(fd diffview.FileDiff, f dvFile) (map[int]string, []string) {
	at := map[[2]string]int{}
	for i, l := range fd.Lines {
		if l.Sign == diffview.Gap || l.Sign == diffview.Note {
			continue
		}
		side, num := lineSpot(l, i)
		at[[2]string{string(side), num}] = i
	}
	notes := map[int]string{}
	var top []string
	typing := dvNote{}
	typed := ""
	if in := dv.input; in != nil && in.kind == "note" && in.note.path == f.path {
		typing, typed = in.note, string(in.text)+"▏"
	}
	for _, n := range dv.notes {
		if n.path != f.path || (typing.path != "" && n.sameSpot(typing)) {
			continue
		}
		scope := dvTabNames[n.scope]
		switch {
		case n.side == 'f' && n.scope == dv.scope:
			top = append(top, "file: "+n.body)
		case n.side == 'f':
			top = append(top, fmt.Sprintf("file: %s (written in %s)", n.body, scope))
		case n.scope == dv.scope:
			if i, ok := at[[2]string{string(n.side), n.num}]; ok {
				notes[i] = n.body
			} else {
				top = append(top, fmt.Sprintf("%s (%s, no longer in this diff)", n.body, dvWhere(n)))
			}
		default:
			top = append(top, fmt.Sprintf("%s (written in %s, %s)", n.body, scope, dvWhere(n)))
		}
	}
	if typing.path != "" {
		if typing.side == 'f' {
			top = append(top, "file: "+typed)
		} else if i, ok := at[[2]string{string(typing.side), typing.num}]; ok {
			notes[i] = typed
		}
	}
	return notes, top
}

func dvWhere(n dvNote) string {
	switch {
	case n.side == '-':
		return "removed line " + strings.TrimPrefix(n.num, "#")
	case strings.HasPrefix(n.num, "#"):
		return "a line"
	}
	return "line " + n.num
}

// ---- the draft for the prompt ----

// dvRel names a file of the viewer the way the agent can open it: relative to the folder creampi runs in.
func (m *Model) dvRel(s dvScope, p string) string {
	dv := m.dv
	if filepath.IsAbs(p) {
		return m.relPath(p)
	}
	if s != dvLast && dv.top != "" && m.cwd != "" {
		abs := filepath.Join(dv.top, p)
		if rel, err := filepath.Rel(m.cwd, abs); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
		return abs
	}
	return p
}

// dvDraft is the notes as text for the prompt, grouped by the scope they were written in, and how
// many there are.
func (m *Model) dvDraft() (string, int) {
	dv := m.dv
	var groups []string
	count := 0
	for s := dvScope(0); s < dvScopes; s++ {
		var lines []string
		for _, n := range dv.notes {
			if n.scope != s {
				continue
			}
			p := m.dvRel(s, n.path)
			switch {
			case n.side == 'f':
				lines = append(lines, fmt.Sprintf("- @%s — %s", p, n.body))
			case n.side == '-':
				t := []rune(strings.ReplaceAll(n.text, "`", "'"))
				if len(t) > 60 {
					t = append(t[:60:60], '…')
				}
				lines = append(lines, fmt.Sprintf("- @%s (removed line %s: `%s`) — %s", p, strings.TrimPrefix(n.num, "#"), string(t), n.body))
			case strings.HasPrefix(n.num, "#"): // the diff had no line numbers
				lines = append(lines, fmt.Sprintf("- @%s — %s", p, n.body))
			default:
				lines = append(lines, fmt.Sprintf("- @%s:%s — %s", p, n.num, n.body))
			}
			count++
		}
		if len(lines) > 0 {
			groups = append(groups, fmt.Sprintf("Notes on the changes (%s):\n%s", dvTabNames[s], strings.Join(lines, "\n")))
		}
	}
	return strings.Join(groups, "\n\n"), count
}

// dvClose closes the viewer. With notes it puts them in the prompt as a draft, after a blank line
// when the prompt has text, and gives the prompt the keyboard. Nothing is sent.
func (m *Model) dvClose() tea.Cmd {
	text, n := m.dvDraft()
	m.dv = nil
	if n == 0 {
		return nil
	}
	cur := m.ed.Value()
	if cur != "" {
		cur = strings.TrimRight(cur, "\n") + "\n\n"
	}
	m.ed.SetValue(cur + text)
	m.setFocus(keys.Editor)
	return m.showToast(fmt.Sprintf("%d note%s added to the prompt", n, plural(n)))
}

// dvAskKey answers the question "drop the notes?".
func (m *Model) dvAskKey(msg tea.KeyPressMsg) tea.Cmd {
	dv := m.dv
	dv.ask = ""
	if msg.String() == "y" {
		dv.notes = nil
		m.dv = nil
	}
	return nil
}
