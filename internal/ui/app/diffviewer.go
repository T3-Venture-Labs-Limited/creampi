package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

// The diff viewer: a full-screen, read-only window over the chat. A list of changed files on the
// left, the selected file's diff on the right, and four scopes as tabs. It owns the keyboard like
// the subagent inspector does.

type dvScope int

const (
	dvAll dvScope = iota
	dvCommitted
	dvUncommitted
	dvLast
	dvScopes
)

var dvTabNames = [dvScopes]string{"All", "Committed", "Uncommitted", "Last turn"}

const (
	dvListWidth = 30  // columns of the file list
	dvSplitMin  = 100 // the diff pane is drawn side by side from this width
	dvListMin   = 100 // the file list shows by default from this terminal width
	dvBigDiff   = 3000
	dvScrollOff = 3 // rows kept around the cursor when the pane scrolls to it
)

// dvFile is one row of the file list.
type dvFile struct {
	name, path     string
	added, removed int
	binary         bool
	note           string
	git            gitdiff.File    // what to ask git for (git scopes)
	lines          []diffview.Line // the diff itself (Last turn, which git does not provide)
	local          bool
	isNew          bool
}

type dvList struct {
	files  []dvFile
	loaded bool
	err    string
}

// dvPatch is a file's parsed diff, or why there is none.
type dvPatch struct {
	fd      diffview.FileDiff
	err     string
	loading bool
}

type diffViewer struct {
	scope   dvScope
	dir     string
	notRepo bool
	lists   [dvScopes]dvList
	sel     [dvScopes]int
	listTop int
	patches map[string]*dvPatch
	scroll  int
	// hideList and listSet: the file list shows by default on a wide terminal; t overrides.
	hideList, listSet bool
	unified           bool   // v chose the one-column diff
	note              string // the last thing the viewer wants to say (why v did nothing)
	gen               int
	pending           string // "lasthunk": after the next file loads, go to its last hunk
	cursor            int    // the stop (diffview.Stop) the cursor is on
	words             bool   // changed words are highlighted (W)
	wrap              bool   // long lines wrap (w)
	// reviewing: see diffreview.go
	input    *dvInput          // the search or note being typed
	search   string            // the term every match of which is marked
	notes    []dvNote          // notes for the agent, for the prompt
	notesGen int               // changes whenever a note, the input or the search changes, so the rows are drawn again
	reviewed map[string]dvMark // files marked reviewed, by scope and path
	onlyOpen bool              // the list shows only files not yet reviewed (M)
	ask      string            // a question waiting for y or n
	top      string            // the repository's top level, to name files from the folder
	// render cache
	res     diffview.Result
	rowsKey string
	// geometry of the last draw, for keys and clicks
	bodyH, paneW, paneX int
	tabX                [dvScopes + 1]int
}

type dvFilesMsg struct {
	gen   int
	scope dvScope
	files []gitdiff.File
	err   error
}

// dvRootMsg carries the repository's top level, which names files from the folder in a draft.
type dvRootMsg struct {
	dv   *diffViewer
	root string
}

type dvPatchMsg struct {
	gen int
	key string
	fd  diffview.FileDiff
	err string
}

// openDiff opens the viewer on the All scope (Last turn outside a repository).
func (m *Model) openDiff() tea.Cmd {
	dv := &diffViewer{dir: m.cwd, patches: map[string]*dvPatch{}, reviewed: map[string]dvMark{}, words: true}
	dv.notRepo = m.ds.cwd == m.cwd && m.ds.notRepo
	m.dv = dv
	m.closeDialogsForViewer()
	m.dvBuildLast()
	if dv.notRepo {
		dv.scope = dvLast
		return m.dvEnsurePatch()
	}
	dir := m.cwd
	root := func() tea.Msg {
		top, _ := gitdiff.Root(context.Background(), dir)
		return dvRootMsg{dv: dv, root: top}
	}
	return tea.Batch(m.dvLoadScope(dvAll), root)
}

func (m *Model) closeDialogsForViewer() {
	m.palette = false
	for m.dialogs.Len() > 0 {
		m.closeDialog()
	}
	m.picker = ""
}

func (m *Model) closeDiff() { m.dv = nil }

func (m *Model) dvRoot(msg dvRootMsg) {
	if m.dv == msg.dv {
		m.dv.top = msg.root
	}
}

// dvBuildLast fills the Last turn list from the transcript.
func (m *Model) dvBuildLast() {
	dv := m.dv
	var files []dvFile
	for _, e := range chat.LastTurnEdits(m.list.Items()) {
		files = append(files, dvFile{name: e.Path, path: e.Path, added: e.Added, removed: e.Removed, lines: e.Lines, local: true, isNew: e.New, note: e.Note})
	}
	dv.lists[dvLast] = dvList{files: files, loaded: true}
	delete(dv.patches, dvKey(dvLast, ""))
}

func dvKey(s dvScope, path string) string { return fmt.Sprintf("%d|%s", s, path) }

// dvLoadScope lists a git scope's files off the UI loop.
func (m *Model) dvLoadScope(s dvScope) tea.Cmd {
	dv := m.dv
	if s == dvLast || dv.notRepo || dv.lists[s].loaded {
		return m.dvEnsurePatch()
	}
	dv.gen++
	gen, dir := dv.gen, dv.dir
	scope := gitdiff.Scope(s)
	return func() tea.Msg {
		files, err := gitdiff.Files(context.Background(), dir, scope)
		return dvFilesMsg{gen: gen, scope: s, files: files, err: err}
	}
}

func (m *Model) dvFiles(msg dvFilesMsg) tea.Cmd {
	dv := m.dv
	if dv == nil || msg.gen != dv.gen {
		return nil
	}
	switch {
	case errors.Is(msg.err, gitdiff.ErrNotRepo):
		dv.notRepo = true
		if dv.scope != dvLast {
			dv.scope = dvLast
		}
		return m.dvEnsurePatch()
	case msg.err != nil:
		dv.lists[msg.scope] = dvList{loaded: true, err: msg.err.Error()}
		return nil
	}
	var fs []dvFile
	for _, f := range msg.files {
		fs = append(fs, dvFile{name: f.Name(), path: f.Path, added: f.Added, removed: f.Removed, binary: f.Binary, note: f.Note, git: f})
	}
	dv.lists[msg.scope] = dvList{files: fs, loaded: true}
	if msg.scope == dv.scope {
		dv.sel[msg.scope] = 0
		return m.dvEnsurePatch()
	}
	return nil
}

// cur is the selected file of the current scope.
func (dv *diffViewer) cur() (dvFile, bool) {
	l := dv.lists[dv.scope]
	i := dv.sel[dv.scope]
	if i < 0 || i >= len(l.files) {
		return dvFile{}, false
	}
	return l.files[i], true
}

// dvEnsurePatch loads the selected file's diff if it is not cached.
func (m *Model) dvEnsurePatch() tea.Cmd {
	dv := m.dv
	f, ok := dv.cur()
	if !ok || f.local {
		return nil
	}
	key := dvKey(dv.scope, f.path)
	if p := dv.patches[key]; p != nil {
		return nil
	}
	dv.patches[key] = &dvPatch{loading: true}
	gen, dir, scope := dv.gen, dv.dir, gitdiff.Scope(dv.scope)
	gf := f.git
	return func() tea.Msg {
		patch, err := gitdiff.Patch(context.Background(), dir, scope, gf)
		if err != nil {
			return dvPatchMsg{gen: gen, key: key, err: err.Error()}
		}
		fds := diffview.ParseGit(patch)
		if len(fds) == 0 {
			return dvPatchMsg{gen: gen, key: key, fd: diffview.FileDiff{Old: gf.Path, New: gf.Path}}
		}
		return dvPatchMsg{gen: gen, key: key, fd: fds[0]}
	}
}

func (m *Model) dvPatchDone(msg dvPatchMsg) tea.Cmd {
	dv := m.dv
	if dv == nil || msg.gen != dv.gen {
		return nil
	}
	dv.patches[msg.key] = &dvPatch{fd: msg.fd, err: msg.err}
	if mk, ok := dv.reviewed[msg.key]; ok && mk.hash == 0 && msg.err == "" { // marked while it loaded
		mk.hash = fileHash(msg.fd.Lines)
		dv.reviewed[msg.key] = mk
	}
	if f, ok := dv.cur(); ok && dvKey(dv.scope, f.path) == msg.key && dv.pending == "lasthunk" {
		dv.pending = ""
		m.dvDraw() // the rows and the hunk positions of this file
		m.dvGoHunk(len(dv.res.HunkStops) - 1)
	}
	return nil
}

// current is the diff of the selected file: a patch, or the reason there is none.
func (dv *diffViewer) current() (fd diffview.FileDiff, msg string) {
	f, ok := dv.cur()
	if !ok {
		return fd, ""
	}
	if f.local {
		fd = diffview.FileDiff{Old: f.path, New: f.path, NewFile: f.isNew, Lines: f.lines, Added: f.added, Removed: f.removed}
		fd.Hunks = append(fd.Hunks, 0)
		for i, l := range f.lines {
			if l.Sign == diffview.Gap && i > 0 {
				fd.Hunks = append(fd.Hunks, i)
			}
		}
		return fd, ""
	}
	p := dv.patches[dvKey(dv.scope, f.path)]
	switch {
	case p == nil || p.loading:
		return fd, "loading…"
	case p.err != "":
		return fd, p.err
	}
	fd = p.fd
	if f.binary && len(fd.Lines) == 0 {
		fd.Binary = true
	}
	return fd, ""
}

// ---- keys ----

func (m *Model) dvKey(msg tea.KeyPressMsg) tea.Cmd {
	m.dvDraw() // the geometry and rows the key acts on are the ones on screen
	var cmd tea.Cmd
	switch {
	case m.dv.input != nil:
		cmd = m.dvInputKey(msg)
	case m.dv.ask != "":
		cmd = m.dvAskKey(msg)
	default:
		cmd = m.dvKeyInner(msg)
	}
	if m.dv != nil {
		m.dvDraw() // and the state it leaves is in range
		if m.dv.input != nil && m.dv.input.kind == "note" {
			m.dv.follow() // the note being typed stays in view
		}
	}
	return cmd
}

func (m *Model) dvKeyInner(msg tea.KeyPressMsg) tea.Cmd {
	dv := m.dv
	dv.note = ""
	k := msg.String()
	half := max(dv.bodyH/2, 1)
	switch k {
	case "esc":
		if dv.search != "" { // the first Esc clears the search, the second closes
			dv.search = ""
			return nil
		}
		return m.dvClose()
	case "q", "ctrl+c":
		return m.dvClose()
	case "Q":
		if n := len(dv.notes); n > 0 {
			dv.ask = fmt.Sprintf("drop %d note%s and close? y/n", n, plural(n))
			return nil
		}
		m.closeDiff()
		return nil
	case "/":
		dv.input = &dvInput{kind: "search"}
	case "n":
		m.dvSearchStep(1, false)
	case "N":
		m.dvSearchStep(-1, false)
	case "m":
		return m.dvMarkReviewed()
	case "M":
		return m.dvToggleOnlyOpen()
	case "a":
		m.dvOpenNote(false)
	case "A":
		m.dvOpenNote(true)
	case "d":
		m.dvDeleteNote()
	case "j", "down":
		dv.setCursor(dv.cursor + 1)
		dv.follow()
	case "k", "up":
		dv.setCursor(dv.cursor - 1)
		dv.follow()
	case "ctrl+d":
		dv.scroll += half
		dv.moveRows(half)
		dv.follow()
	case "ctrl+u":
		dv.scroll = max(dv.scroll-half, 0)
		dv.moveRows(-half)
		dv.follow()
	case "pgdown", "space":
		page := max(dv.bodyH-2, 1)
		dv.scroll += page
		dv.moveRows(page)
		dv.follow()
	case "pgup":
		page := max(dv.bodyH-2, 1)
		dv.scroll = max(dv.scroll-page, 0)
		dv.moveRows(-page)
		dv.follow()
	case "g", "home":
		dv.setCursor(0)
		dv.scroll = 0
	case "G", "end":
		dv.setCursor(len(dv.res.Stops) - 1)
		dv.follow()
	case "J":
		return m.dvFile(1, false)
	case "K":
		return m.dvFile(-1, false)
	case "]":
		return m.dvHunk(1)
	case "[":
		return m.dvHunk(-1)
	case "W":
		dv.words = !dv.words
		dv.note = "changed words " + onOff(dv.words)
	case "w":
		dv.wrap = !dv.wrap
		dv.note = "wrapping " + onOff(dv.wrap)
	case "l", "tab":
		return m.dvScope(1)
	case "h", "shift+tab":
		return m.dvScope(-1)
	case "t":
		dv.hideList, dv.listSet = dv.listShown(m.w), true
	case "v":
		m.dvToggleSplit()
	case "r":
		return m.dvReload()
	}
	return nil
}

// room is how many rows of the diff the pane shows: the body without the title row.
func (dv *diffViewer) room() int { return max(dv.bodyH-1, 1) }

func (dv *diffViewer) maxScroll() int { return max(len(dv.res.Rows)-dv.room(), 0) }

// setCursor puts the cursor on stop i, or the nearest one there is.
func (dv *diffViewer) setCursor(i int) { dv.cursor = min(max(i, 0), max(len(dv.res.Stops)-1, 0)) }

// moveRows moves the cursor to the stop n rows below (or above, when n is negative) its own.
func (dv *diffViewer) moveRows(n int) {
	if len(dv.res.Stops) == 0 {
		return
	}
	dv.setCursor(max(dv.res.StopAtRow(dv.res.Stops[dv.cursor].Row+n), 0))
}

// follow scrolls the pane so the cursor's stop shows, with up to dvScrollOff rows around it.
func (dv *diffViewer) follow() {
	if len(dv.res.Stops) == 0 {
		return
	}
	s := dv.res.Stops[dv.cursor]
	room := dv.room()
	so := min(dvScrollOff, (room-1)/2)
	top, bottom := s.Row, s.Row+s.Rows+s.Extra
	if bottom-top > room-2*so { // a stop taller than the pane: show where it starts
		bottom = top + max(room-2*so, 1)
	}
	if top-so < dv.scroll {
		dv.scroll = max(top-so, 0)
	}
	if bottom+so > dv.scroll+room {
		dv.scroll = bottom + so - room
	}
	dv.scroll = min(max(dv.scroll, 0), dv.maxScroll())
}

// pullCursor moves the cursor into the pane when the view was scrolled away from it.
func (dv *diffViewer) pullCursor() {
	if len(dv.res.Stops) == 0 {
		return
	}
	s := dv.res.Stops[dv.cursor]
	room := dv.room()
	switch {
	case s.Row+s.Rows <= dv.scroll:
		for i, t := range dv.res.Stops {
			if t.Row >= dv.scroll {
				dv.setCursor(i)
				return
			}
		}
		dv.setCursor(len(dv.res.Stops) - 1)
	case s.Row >= dv.scroll+room:
		dv.setCursor(max(dv.res.StopAtRow(dv.scroll+room-1), 0))
	}
}

// hunkAt is the hunk the cursor is in.
func (dv *diffViewer) hunkAt() int {
	h := 0
	for i, st := range dv.res.HunkStops {
		if st <= dv.cursor {
			h = i
		}
	}
	return h
}

// listShown says whether the file list is on screen at terminal width w.
func (dv *diffViewer) listShown(w int) bool {
	if dv.listSet {
		return !dv.hideList
	}
	return w >= dvListMin
}

// split says whether the diff pane is drawn side by side at pane width pw.
func (dv *diffViewer) split(pw int) bool { return pw >= dvSplitMin && !dv.unified }

func (m *Model) dvToggleSplit() {
	dv := m.dv
	if dv.paneW < dvSplitMin {
		dv.note = fmt.Sprintf("side by side needs a diff pane of %d columns; this one is %d (t hides the file list)", dvSplitMin, dv.paneW)
		return
	}
	dv.unified = !dv.unified
}

// dvFile moves to the next or previous file. With toLast, the previous file opens at its last hunk.
func (m *Model) dvFile(d int, toLast bool) tea.Cmd {
	dv := m.dv
	sh := dv.shown(dv.scope)
	p := indexOf(sh, dv.sel[dv.scope])
	if p < 0 { // the selected file is hidden (it was just marked reviewed): start from the end it came from
		p = map[bool]int{true: -1, false: len(sh)}[d > 0]
	}
	np := p + d
	if np < 0 || np >= len(sh) {
		return nil
	}
	dv.sel[dv.scope], dv.scroll, dv.cursor = sh[np], 0, 0
	m.dvKeepVisible()
	if toLast {
		dv.pending = "lasthunk"
		if _, msg := dv.current(); msg == "" { // already cached
			dv.pending = ""
			m.dvDraw()
			m.dvGoHunk(len(dv.res.HunkStops) - 1)
		}
	}
	return m.dvEnsurePatch()
}

// dvHunk moves the cursor to the first line of the next or previous hunk, crossing into the next
// (previous) file at the end. Inside a hunk, [ goes to its start first.
func (m *Model) dvHunk(d int) tea.Cmd {
	dv := m.dv
	m.dvDraw()
	// the current hunk is worked out from the cursor: when the whole diff fits on screen there is
	// nothing to scroll, and ]/[ must still step through the hunks
	if hs := dv.res.HunkStops; len(hs) > 0 {
		cur := dv.hunkAt()
		next := cur + d
		if d < 0 && dv.cursor > hs[cur] {
			next = cur
		}
		if next >= 0 && next < len(hs) {
			m.dvGoHunk(next)
			return nil
		}
	}
	return m.dvFile(d, d < 0)
}

// dvGoHunk puts the cursor on the first line of hunk i and the hunk at the top of the pane (as far
// as the diff allows).
func (m *Model) dvGoHunk(i int) {
	dv := m.dv
	if i < 0 || i >= len(dv.res.HunkStops) {
		return
	}
	dv.cursor, dv.scroll = dv.res.HunkStops[i], dv.res.HunkRows[i]
}

func (m *Model) dvScope(d int) tea.Cmd {
	dv := m.dv
	next := dvScope((int(dv.scope) + d + int(dvScopes)) % int(dvScopes))
	return m.dvSetScope(next)
}

func (m *Model) dvSetScope(s dvScope) tea.Cmd {
	dv := m.dv
	dv.scope, dv.scroll, dv.listTop, dv.cursor = s, 0, 0, 0
	if s == dvLast {
		m.dvBuildLast()
	}
	return m.dvLoadScope(s)
}

// dvReload reads the current scope again.
func (m *Model) dvReload() tea.Cmd {
	dv := m.dv
	if dv.scope == dvLast {
		m.dvBuildLast()
		return nil
	}
	dv.lists[dv.scope] = dvList{}
	for k := range dv.patches {
		if strings.HasPrefix(k, fmt.Sprintf("%d|", dv.scope)) {
			delete(dv.patches, k)
		}
	}
	dv.rowsKey = ""
	return m.dvLoadScope(dv.scope)
}

// dvKeepVisible scrolls the file list so the selection shows.
func (m *Model) dvKeepVisible() {
	dv := m.dv
	rows := max(dv.bodyH, 1)
	i := indexOf(dv.shown(dv.scope), dv.sel[dv.scope])
	if i < 0 {
		return
	}
	if i < dv.listTop {
		dv.listTop = i
	}
	if i >= dv.listTop+rows {
		dv.listTop = i - rows + 1
	}
}

// ---- mouse ----

func (m *Model) dvMouse(msg tea.MouseMsg) tea.Cmd {
	dv := m.dv
	mo := msg.Mouse()
	switch msg.(type) {
	case tea.MouseWheelMsg:
		d := wheelDir(mo) * wheelLines
		if d == 0 {
			return nil
		}
		if dv.listShown(m.w) && mo.X < dvListWidth {
			dv.listTop = max(min(dv.listTop+d, max(len(dv.shown(dv.scope))-1, 0)), 0)
		} else {
			dv.scroll = min(max(dv.scroll+d, 0), dv.maxScroll())
			dv.pullCursor()
		}
	case tea.MouseClickMsg:
		if mo.Button != tea.MouseLeft || dv.input != nil {
			return nil
		}
		if mo.Y == 0 { // the tabs
			for s := dvScope(0); s < dvScopes; s++ {
				if mo.X >= dv.tabX[s] && mo.X < dv.tabX[s+1] {
					return m.dvSetScope(s)
				}
			}
			return nil
		}
		if dv.listShown(m.w) && mo.X < dvListWidth && mo.Y >= 1 && mo.Y <= dv.bodyH {
			k := dv.listTop + mo.Y - 1
			if sh := dv.shown(dv.scope); k >= 0 && k < len(sh) {
				dv.sel[dv.scope], dv.scroll, dv.cursor = sh[k], 0, 0
				return m.dvEnsurePatch()
			}
		}
		if mo.X >= dv.paneX && mo.Y >= 2 && mo.Y <= dv.bodyH { // a line of the diff: the cursor goes there
			if i := dv.res.StopAtRow(dv.scroll + mo.Y - 2); i >= 0 {
				dv.cursor = i
			}
		}
	}
	return nil
}

// ---- drawing ----

// dvDraw computes the rows of the selected file at the current pane width (cached).
func (m *Model) dvDraw() {
	dv := m.dv
	listW := 0
	if dv.listShown(m.w) {
		listW = dvListWidth + 1
	}
	dv.paneX, dv.paneW, dv.bodyH = listW, max(m.w-listW, 10), max(m.h-2, 1)
	fd, msg := dv.current()
	split := dv.split(dv.paneW)
	f, _ := dv.cur()
	key := fmt.Sprintf("%s|%d|%v|%d|%s|%v|%v|%s|%d", dvKey(dv.scope, f.path), dv.paneW, split, len(fd.Lines), msg, dv.words, dv.wrap, dv.search, dv.notesGen)
	if key != dv.rowsKey {
		dv.rowsKey = key
		m.dvRows(fd, msg, split)
	}
	// the cursor and the scroll position stay inside the diff
	dv.setCursor(dv.cursor)
	dv.scroll = min(max(dv.scroll, 0), dv.maxScroll())
}

// dvPalette is what a diff is drawn with.
func (m *Model) dvPalette(path string, lines int) diffview.Palette {
	st := &m.styles
	t := st.T
	pal := diffview.Palette{Faint: st.Faint, Muted: st.Muted,
		Add: lipgloss.NewStyle().Foreground(t.DiffAdd), Del: lipgloss.NewStyle().Foreground(t.DiffDel),
		Note:    lipgloss.NewStyle().Foreground(t.Secondary),
		WordAdd: diffview.Mix(t.DiffAdd, t.Bg, 0.55), WordDel: diffview.Mix(t.DiffDel, t.Bg, 0.55),
		Match: diffview.Mix(t.Warning, t.Bg, 0.45)}
	if lines <= dvBigDiff { // colouring a very long diff line by line is too slow to do on a keypress
		pal.Hl = diffview.ColourFor(m.hl, path)
	}
	return pal
}

// dvRows draws a file's lines for the pane.
func (m *Model) dvRows(fd diffview.FileDiff, msg string, split bool) {
	dv := m.dv
	dv.res = diffview.Result{}
	if msg != "" || len(fd.Lines) == 0 {
		return
	}
	f, _ := dv.cur()
	notes, top := dv.dvNoteRows(fd, f)
	dv.res = diffview.Render(fd.Lines, dv.paneW, split, m.dvPalette(fd.Path(), len(fd.Lines)),
		diffview.Options{Words: dv.words, Wrap: dv.wrap, Search: dv.search, Notes: notes, Top: top}, fd.Hunks)
}

// dvLayer draws the viewer over the whole screen.
func (m *Model) dvLayer() *lipgloss.Layer {
	dv := m.dv
	if dv == nil {
		return nil
	}
	st := &m.styles
	w, h := m.w, m.h
	m.dvDraw()
	bodyH := dv.bodyH
	add := lipgloss.NewStyle().Foreground(st.T.DiffAdd)
	del := lipgloss.NewStyle().Foreground(st.T.DiffDel)

	// header: the tabs, then the totals of the current list
	var head strings.Builder
	x := 0
	put := func(s string) { head.WriteString(s); x += ansi.StringWidth(s) }
	put(st.Primary.Bold(true).Render(" Diff "))
	for s := dvScope(0); s < dvScopes; s++ {
		dv.tabX[s] = x
		label := " " + dvTabNames[s] + " "
		if s == dv.scope {
			put(st.Primary.Bold(true).Underline(true).Render(label))
		} else {
			put(st.Muted.Render(label))
		}
	}
	dv.tabX[dvScopes] = x
	l := dv.lists[dv.scope]
	var ta, tr int
	for _, f := range l.files {
		ta += f.added
		tr += f.removed
	}
	// the totals of the list, in full if they fit, then with fewer words, else just the counts, else
	// nothing: a total cut short would read as a different number
	totals := ""
	if len(l.files) > 0 {
		counts := add.Render("+"+shortCount(ta)) + " " + del.Render("−"+shortCount(tr)) + " "
		files := fmt.Sprintf("%d file%s", len(l.files), plural(len(l.files)))
		review := ""
		switch rv := dv.reviewedCount(dv.scope); {
		case dv.onlyOpen:
			review = fmt.Sprintf("only not reviewed · %d/%d reviewed", rv, len(l.files))
		case rv > 0:
			review = fmt.Sprintf("%d/%d reviewed", rv, len(l.files))
		}
		noteText := ""
		if n := len(dv.notes); n > 0 {
			noteText = fmt.Sprintf("%d note%s", n, plural(n))
		}
		join := func(parts ...string) string {
			var keep []string
			for _, p := range parts {
				if p != "" {
					keep = append(keep, p)
				}
			}
			if len(keep) == 0 {
				return ""
			}
			return st.Faint.Render(strings.Join(keep, " · ")+" ") + ""
		}
		for _, cand := range []string{join(files, review, noteText) + counts, join(review, noteText) + counts, counts} {
			if ansi.StringWidth(head.String())+ansi.StringWidth(cand) <= w {
				totals = cand
				break
			}
		}
	}
	headline := padTo(head.String(), w-ansi.StringWidth(totals)) + totals

	// the file list
	var listRows []string
	if dv.listShown(w) {
		m.dvKeepVisible()
		sh := dv.shown(dv.scope)
		for r := 0; r < bodyH; r++ {
			k := dv.listTop + r
			if k >= len(sh) {
				listRows = append(listRows, strings.Repeat(" ", dvListWidth))
				continue
			}
			i := sh[k]
			f := l.files[i]
			listRows = append(listRows, m.dvFileRow(f, i == dv.sel[dv.scope], dv.isReviewed(dv.scope, f), dv.noteCount(f.path), add, del))
		}
	}

	// the diff pane
	fd, msg := dv.current()
	f, haveFile := dv.cur()
	var pane []string
	switch {
	case dv.scope != dvLast && dv.notRepo:
		pane = append(pane, st.Faint.Render("not a git repository"))
	case l.err != "":
		pane = append(pane, st.Err.Render(l.err))
	case !l.loaded:
		pane = append(pane, st.Faint.Render("loading…"))
	case !haveFile && dv.scope == dvLast:
		pane = append(pane, st.Faint.Render("the agent's last turn did not edit or write a file"))
	case !haveFile:
		pane = append(pane, st.Faint.Render("no changes"))
	default:
		title := st.Primary.Bold(true).Render(f.name)
		switch {
		case fd.NewFile || f.isNew:
			title += st.Faint.Render(" · new file")
		case fd.Deleted:
			title += st.Faint.Render(" · deleted")
		case fd.Renamed:
			title += st.Faint.Render(" · renamed")
		}
		title += "  " + add.Render(fmt.Sprintf("+%d", f.added)) + " " + del.Render(fmt.Sprintf("−%d", f.removed))
		if n := len(dv.res.HunkStops); n > 1 {
			title += st.Faint.Render(fmt.Sprintf("  hunk %d/%d", min(dv.hunkAt()+1, n), n))
		}
		pane = append(pane, ansi.Truncate(title, dv.paneW, "…"))
		switch {
		case msg != "":
			pane = append(pane, st.Faint.Render(msg))
		case fd.Binary || f.binary:
			why := f.note
			if why == "" {
				why = fd.Note
			}
			if why == "" {
				why = "binary file"
			}
			pane = append(pane, st.Faint.Render(why))
		case len(dv.res.Rows) == 0:
			pane = append(pane, st.Faint.Render("no line changes (a mode change or an empty file)"))
		default:
			room := max(bodyH-1, 1)
			dv.scroll = min(max(dv.scroll, 0), max(len(dv.res.Rows)-room, 0))
			end := min(dv.scroll+room, len(dv.res.Rows))
			rows := append([]string(nil), dv.res.Rows[dv.scroll:end]...)
			if len(dv.res.Stops) > 0 { // the cursor's rows are drawn on a background and in bold
				cs := dv.res.Stops[min(dv.cursor, len(dv.res.Stops)-1)]
				for r := cs.Row; r < cs.Row+cs.Rows; r++ {
					if r >= dv.scroll && r < end {
						rows[r-dv.scroll] = diffview.Underlay(rows[r-dv.scroll], dv.paneW, st.T.BgSel, true)
					}
				}
			}
			pane = append(pane, rows...)
		}
	}

	rule := st.Faint.Render("│")
	out := []string{headline}
	for r := 0; r < bodyH; r++ {
		line := ""
		if dv.listShown(w) {
			line = listRows[r] + rule
		}
		p := ""
		if r < len(pane) {
			p = pane[r]
		}
		out = append(out, padTo(ansi.Truncate(line+ansi.Truncate(p, dv.paneW, ""), w, ""), w))
	}
	input := ""
	switch {
	case dv.input != nil && dv.input.kind == "search":
		input = st.Primary.Render("/") + string(dv.input.text) + st.Primary.Render("▏") + st.Faint.Render("   enter search · esc cancel")
	case dv.input != nil:
		input = st.Faint.Render("writing a note under the line: enter keeps it · esc cancels · empty deletes it")
	case dv.ask != "":
		input = st.Warn.Render(dv.ask)
	}
	help := "j/k move · ctrl+d/u half page · J/K file · ]/[ hunk · / search · m reviewed · a note · W words · w wrap · h/l scope · v split · t files · r reload · esc close"
	if input != "" {
		out = append(out, padTo(ansi.Truncate(input, w, "…"), w))
	} else if dv.note != "" {
		out = append(out, padTo(ansi.Truncate(st.Warn.Render(dv.note), w, "…"), w))
	} else {
		out = append(out, padTo(st.Faint.Render(dialog.FitHelp(help, w)), w))
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return lipgloss.NewLayer(strings.Join(out[:h], "\n")).X(0).Y(0).Z(25)
}

func (m *Model) dvFileRow(f dvFile, selected, reviewed bool, notes int, add, del lipgloss.Style) string {
	st := &m.styles
	counts := ""
	switch {
	case f.binary:
		counts = "bin"
	case f.added+f.removed > 0:
		counts = "+" + shortCount(f.added) + " −" + shortCount(f.removed)
	}
	prefix := "  "
	name := st.Subtle
	if selected {
		prefix, name = "▸ ", st.Primary
	}
	if reviewed {
		name = st.Faint
	}
	var marks string // what the file has: notes and the reviewed mark
	if notes > 0 {
		marks += fmt.Sprintf("▎%d ", notes)
	}
	if reviewed {
		marks += "✓ "
	}
	counts = marks + counts
	room := dvListWidth - 2 - ansi.StringWidth(counts) - 1
	label := tailTruncate(f.name, max(room, 4))
	pad := strings.Repeat(" ", max(dvListWidth-2-ansi.StringWidth(label)-ansi.StringWidth(counts), 1))
	var cs string
	switch {
	case f.binary:
		cs = st.Faint.Render(counts)
	case f.added+f.removed > 0:
		cs = st.Muted.Render(marks) + add.Render("+"+shortCount(f.added)) + " " + del.Render("−"+shortCount(f.removed))
	case counts != "":
		cs = st.Muted.Render(counts)
	}
	return ansi.Truncate(name.Render(prefix+label)+pad+cs, dvListWidth, "")
}

// tailTruncate keeps the end of a path, which is the part that tells files apart.
func tailTruncate(s string, n int) string {
	if ansi.StringWidth(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && ansi.StringWidth("…"+string(r)) > n {
		r = r[1:]
	}
	return "…" + string(r)
}

// padTo pads s with spaces to width w (and never cuts it).
func padTo(s string, w int) string {
	if d := w - ansi.StringWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}
