package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

type sessionsMsg struct {
	here, all []pi.Summary
	scan      *sessScan // files still being read, or nil
	err       string
}

// Sort orders of the session manager.
const (
	sortRecent = iota
	sortRelevance
	sortTree
)

var sortNames = []string{"recent", "relevance", "tree"}

// sessState is the manager's view state; it lives for as long as the picker.
type sessState struct {
	sort      int
	named     bool
	hits      map[string]*pi.Hit // message-search hits by session file
	query     string             // the filter the hits belong to
	tab       int
	gen       int // search generation: older results are dropped
	cancel    context.CancelFunc
	searching bool
	err       string            // a bad regex, shown in the preview
	last      map[string]string // latest user message by session file, read on demand
	lastBusy  map[string]bool   // reads in flight
}

// sessLastMsg carries the latest user message of one session.
type sessLastMsg struct{ file, text string }

// wantLast reads the latest user message of the highlighted session from the end
// of its file, off the UI goroutine, unless it is known or already being read.
func (m *Model) wantLast() tea.Cmd {
	s, ok := m.selectedSession()
	if !ok || s.Messages == 0 {
		return nil
	}
	if _, known := m.sess.last[s.File]; known || m.sess.lastBusy[s.File] {
		return nil
	}
	if m.sess.lastBusy == nil {
		m.sess.lastBusy = map[string]bool{}
	}
	m.sess.lastBusy[s.File] = true
	file := s.File
	return func() tea.Msg { return sessLastMsg{file: file, text: pi.LastUserMessage(file)} }
}

func (m *Model) onSessLast(msg sessLastMsg) {
	delete(m.sess.lastBusy, msg.file)
	if m.sess.last == nil {
		m.sess.last = map[string]string{}
	}
	m.sess.last[msg.file] = msg.text
	if top := m.dialogs.Top(); top != nil && m.picker == "sessions" {
		top.Preview = m.sessPreview(m.sessRows(top.Tab, top.Filter), top.Cursor)
	}
}

// sessHitMsg carries one streamed search hit; ok is false when the scan ended.
type sessHitMsg struct {
	gen int
	hit pi.Hit
	ok  bool
	ch  <-chan pi.Hit
}

// sessScan is a scan still reading session files: the browser is already open.
type sessScan struct {
	ch    <-chan pi.Summary
	cache pi.Cache
	dir   string // this folder's session directory
	total int    // files to read
	done  int
}

// sessBatchMsg carries the summaries read since the last one; last is true when
// the scan is over.
type sessBatchMsg struct {
	sc   *sessScan
	sums []pi.Summary
	last bool
}

// loadSessions lists the session files and takes what the index cache already
// knows, which is fast; the files that are new or changed are read in the
// background and arrive as batches, so the browser opens at once.
func (m *Model) loadSessions() tea.Cmd {
	agent, cwd := m.agentDir, m.cwd
	return func() tea.Msg {
		if agent == "" {
			return sessionsMsg{err: "Pi has no agent folder"}
		}
		cache := pi.LoadIndex(pi.IndexPath())
		dir := pi.SessionDir(pi.SessionDirOpts{AgentDir: agent, Cwd: cwd})
		files := pi.AllSessionFiles(agent)
		seen := map[string]bool{}
		for _, f := range files {
			seen[f] = true
		}
		for _, f := range pi.ListSessions(dir) { // a custom session dir may sit outside the root
			if !seen[f] {
				files = append(files, f)
			}
		}
		ready, todo := pi.Plan(files, cache)
		msg := sessionsMsg{all: ready}
		for _, s := range ready {
			if filepath.Dir(s.File) == dir {
				msg.here = append(msg.here, s)
			}
		}
		if len(todo) > 0 {
			msg.scan = &sessScan{ch: pi.ReadAll(todo, 0), cache: cache, dir: dir, total: len(todo)}
		} else {
			saveIndexSoon(cache)
		}
		return msg
	}
}

// saveIndexSoon writes the index cache; it is only a speed-up, so a failure is ignored.
func saveIndexSoon(cache pi.Cache) { _ = pi.SaveIndex(pi.IndexPath(), cache) }

// readMore waits for the next batch of summaries: the first one, then whatever
// else is ready, so the screen is redrawn a few times a second and not per file.
func (m *Model) readMore(sc *sessScan) tea.Cmd {
	return func() tea.Msg {
		first, ok := <-sc.ch
		if !ok {
			return sessBatchMsg{sc: sc, last: true}
		}
		out := []pi.Summary{first}
		deadline := time.After(60 * time.Millisecond)
		for len(out) < 200 {
			select {
			case s, ok := <-sc.ch:
				if !ok {
					return sessBatchMsg{sc: sc, sums: out, last: true}
				}
				out = append(out, s)
			case <-deadline:
				return sessBatchMsg{sc: sc, sums: out}
			}
		}
		return sessBatchMsg{sc: sc, sums: out}
	}
}

// onSessBatch merges summaries that were just read into the open browser.
func (m *Model) onSessBatch(msg sessBatchMsg) tea.Cmd {
	sc := msg.sc
	if sc == nil {
		return nil
	}
	current := sc == m.sessScan
	for _, s := range msg.sums {
		sc.cache.Put(s) // the index remembers it either way
		if !current {
			continue // a newer listing replaced this one: just finish reading
		}
		sc.done++
		m.allSessions = append(m.allSessions, s)
		if filepath.Dir(s.File) == sc.dir {
			m.sessions = append(m.sessions, s)
		}
	}
	var cmds []tea.Cmd
	if msg.last {
		if current {
			m.sessScan = nil
		}
		cache := sc.cache
		cmds = append(cmds, func() tea.Msg { saveIndexSoon(cache); return nil })
	} else {
		cmds = append(cmds, m.readMore(sc))
	}
	if current && m.picker == "sessions" {
		cmds = append(cmds, m.fillSessions())
	}
	return tea.Batch(cmds...)
}

func (m *Model) openSessions(here, all []pi.Summary) tea.Cmd {
	m.sessions, m.allSessions = here, all
	m.picker = "sessions"
	m.palette = false
	m.sess = sessState{hits: map[string]*pi.Hit{}}
	m.OpenDialog(m.sessionFrame(0, ""))
	return m.fillSessions()
}

func (m *Model) sessList(tab int) []pi.Summary {
	if tab == 1 {
		return m.allSessions
	}
	return m.sessions
}

func lowerMeta(s pi.Summary) string {
	return strings.ToLower(s.Name + "\n" + s.Cwd + "\n" + s.First)
}

// metaMatches tests a query against a session's name, folder and first message.
func metaMatches(s pi.Summary, q pi.Query) bool {
	low := lowerMeta(s)
	if q.Regex != nil {
		return q.Regex.MatchString(s.Name + "\n" + s.Cwd + "\n" + s.First)
	}
	for _, w := range q.Words {
		if !strings.Contains(low, w) {
			return false
		}
	}
	for _, p := range q.Phrases {
		if !strings.Contains(low, p) {
			return false
		}
	}
	return true
}

type sessRow struct {
	Sum   pi.Summary
	Depth int
	Hit   *pi.Hit
	Score int
}

// sessRows is the ordered list the dialog shows for a scope and filter text:
// sessions whose name, folder or first message match, plus sessions whose
// messages matched the search, narrowed by "named only" and ordered by the
// chosen sort.
func (m *Model) sessRows(tab int, filter string) []sessRow {
	q, err := pi.ParseQuery(filter)
	if err != nil {
		q = pi.Query{}
	}
	var rows []sessRow
	for _, s := range m.sessList(tab) {
		if m.sess.named && !s.Named {
			continue
		}
		r := sessRow{Sum: s}
		if !q.Empty() {
			meta := metaMatches(s, q)
			if h, ok := m.sess.hits[s.File]; ok {
				r.Hit = h
				r.Score += len(h.Snippets)
			}
			if !meta && r.Hit == nil {
				continue
			}
			if meta {
				r.Score += 10
			}
		}
		rows = append(rows, r)
	}
	switch m.sess.sort {
	case sortRelevance:
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].Score != rows[j].Score {
				return rows[i].Score > rows[j].Score
			}
			return rows[i].Sum.Mod.After(rows[j].Sum.Mod)
		})
	case sortTree:
		byFile := map[string]sessRow{}
		var sums []pi.Summary
		for _, r := range rows {
			byFile[r.Sum.File] = r
			sums = append(sums, r.Sum)
		}
		rows = rows[:0]
		for _, t := range pi.Tree(sums) {
			r := byFile[t.Sum.File]
			r.Depth = t.Depth
			rows = append(rows, r)
		}
	default:
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Sum.Mod.After(rows[j].Sum.Mod) })
	}
	if tab == 0 && m.sess.sort != sortTree && m.be != nil { // your own session comes first
		for i, r := range rows {
			if i > 0 && samePath(m.be.SessionFile(), r.Sum.File) {
				rows = append([]sessRow{r}, append(rows[:i:i], rows[i+1:]...)...)
				break
			}
		}
	}
	return rows
}

func (m *Model) sessHelp() string {
	h := "enter resume · tab scope · s " + sortNames[m.sess.sort]
	if m.sess.named {
		h += " · n all"
	} else {
		h += " · n named"
	}
	return h + " · r rename · d delete · / search"
}

func (m *Model) sessionFrame(tab int, filter string) dialog.Frame {
	f := dialog.Frame{
		Title: "Sessions", Tabs: []string{"This folder", "All"}, Tab: tab,
		ShowFilter: true, Filter: filter, Help: m.sessHelp(), Large: true,
	}
	if sc := m.sessScan; sc != nil {
		f.Items = append(f.Items, dialog.Item{Label: fmt.Sprintf("reading sessions… %d/%d", sc.done, sc.total), Header: true})
	}
	for _, r := range m.sessRows(tab, filter) {
		s := r.Sum
		name := s.Name
		if name == "" {
			name = "(empty)"
		}
		hint := pi.Age(s.Mod, m.now())
		if s.Messages > 0 {
			hint = fmt.Sprintf("%s  %d", hint, s.Messages)
		}
		if o, pid := m.ownerOf(s); o != ownerNone {
			hint += "  " + ownerHint(o, pid)
		}
		label := name
		if tab == 1 {
			label = name + "  " + filepath.Base(s.Cwd)
		}
		if r.Depth > 0 {
			label = strings.Repeat("  ", r.Depth-1) + "└ " + label
		}
		f.Items = append(f.Items, dialog.Item{Label: label, Hint: strings.TrimSpace(hint)})
	}
	return f
}

// sessPreview describes the highlighted session: where it is, what it began
// with, how it relates to others, and the lines that matched the search.
func (m *Model) sessPreview(rows []sessRow, cursor int) []string {
	var out []string
	if m.sess.err != "" {
		out = append(out, m.sess.err)
	}
	if cursor < 0 || cursor >= len(rows) {
		if m.sess.searching {
			out = append(out, "searching messages…")
		}
		return out
	}
	r := rows[cursor]
	s := r.Sum
	out = append(out, fmt.Sprintf("%s · %d messages · %s", s.Cwd, s.Messages, pi.Age(s.Mod, m.now())))
	if s.Parent != "" {
		out = append(out, "forked from "+filepath.Base(s.Parent))
	}
	if s.First != "" && s.First != s.Name {
		out = append(out, "first: "+s.First)
	}
	if last := m.sess.last[s.File]; last != "" && last != s.First {
		out = append(out, "latest: "+last)
	}
	if o, pid := m.ownerOf(s); o != ownerNone {
		out = append(out, ownerExplain(o, pid)...)
	}
	if h := r.Hit; h != nil {
		for _, sn := range h.Snippets[:min(len(h.Snippets), 3)] {
			out = append(out, "› "+sn)
		}
		if h.Partial {
			out = append(out, "(scan stopped at the time limit)")
		}
	}
	if m.sess.searching {
		out = append(out, "searching messages…")
	}
	return out
}

// fillSessions rebuilds items and preview from the current state and starts a
// message search when the filter or scope changed. It returns that search.
func (m *Model) fillSessions() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || m.picker != "sessions" {
		return nil
	}
	next := m.sessionFrame(top.Tab, top.Filter)
	top.Items, top.Help = next.Items, next.Help
	if cur := top.Cursor; cur >= len(top.Selectable()) {
		top.Cursor = 0
	}
	cmd := m.restartSearch(top.Tab, top.Filter)
	// the search may have cleared hits: rebuild once more with the final state
	next = m.sessionFrame(top.Tab, top.Filter)
	top.Items = next.Items
	if top.Cursor >= len(top.Selectable()) {
		top.Cursor = 0
	}
	top.Preview = m.sessPreview(m.sessRows(top.Tab, top.Filter), top.Cursor)
	return tea.Batch(cmd, m.wantLast())
}

func (m *Model) refreshSessions() tea.Cmd { return m.fillSessions() }

// restartSearch starts a message search when the filter or scope changed.
func (m *Model) restartSearch(tab int, filter string) tea.Cmd {
	st := &m.sess
	if filter == st.query && tab == st.tab {
		return nil
	}
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.query, st.tab = filter, tab
	st.hits = map[string]*pi.Hit{}
	st.searching, st.err = false, ""
	st.gen++
	q, err := pi.ParseQuery(filter)
	if err != nil {
		st.err = err.Error()
		return nil
	}
	if q.Empty() {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.searching = true
	ch := pi.Search(ctx, m.sessList(tab), q)
	return waitHit(st.gen, ch)
}

func waitHit(gen int, ch <-chan pi.Hit) tea.Cmd {
	return func() tea.Msg {
		h, ok := <-ch
		return sessHitMsg{gen: gen, hit: h, ok: ok, ch: ch}
	}
}

// sessHit takes one streamed hit (or the end of the scan) into the list.
func (m *Model) sessHit(msg sessHitMsg) tea.Cmd {
	if msg.gen != m.sess.gen || m.picker != "sessions" {
		return nil
	}
	if !msg.ok {
		m.sess.searching = false
		m.fillSessions()
		return nil
	}
	h := msg.hit
	m.sess.hits[h.Sum.File] = &h
	top := m.dialogs.Top()
	if top != nil {
		keep := m.selectedKey(top)
		next := m.sessionFrame(top.Tab, top.Filter)
		top.Items = next.Items
		m.restoreCursor(top, keep)
		top.Preview = m.sessPreview(m.sessRows(top.Tab, top.Filter), top.Cursor)
	}
	return waitHit(msg.gen, msg.ch)
}

// selectedKey is the file under the cursor, so a growing list does not move it.
func (m *Model) selectedKey(top *dialog.Frame) string {
	rows := m.sessRows(top.Tab, top.Filter)
	if top.Cursor >= 0 && top.Cursor < len(rows) {
		return rows[top.Cursor].Sum.File
	}
	return ""
}

func (m *Model) restoreCursor(top *dialog.Frame, file string) {
	if file == "" {
		return
	}
	for i, r := range m.sessRows(top.Tab, top.Filter) {
		if r.Sum.File == file {
			top.Cursor = i
			return
		}
	}
}

// sessKey handles the manager's own keys. ok is false for other keys.
func (m *Model) sessKey(k string) (tea.Cmd, bool) {
	switch k {
	case "s":
		top := m.dialogs.Top()
		keep := ""
		if top != nil {
			keep = m.selectedKey(top)
		}
		m.sess.sort = (m.sess.sort + 1) % len(sortNames)
		cmd := m.fillSessions()
		if top != nil {
			m.restoreCursor(top, keep)
			top.Preview = m.sessPreview(m.sessRows(top.Tab, top.Filter), top.Cursor)
		}
		return cmd, true
	case "n":
		m.sess.named = !m.sess.named
		return m.fillSessions(), true
	case "d":
		return m.askDelete(), true
	case "r":
		return m.askRename(), true
	}
	return nil, false
}

// closeSessions stops any running search.
func (m *Model) closeSessions() {
	if m.sess.cancel != nil {
		m.sess.cancel()
		m.sess.cancel = nil
	}
	m.sess.searching = false
}

// selectedSession is the summary behind the highlighted row.
func (m *Model) selectedSession() (pi.Summary, bool) {
	top := m.dialogs.Top()
	if top == nil {
		return pi.Summary{}, false
	}
	rows := m.sessRows(top.Tab, top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return pi.Summary{}, false
	}
	return rows[top.Cursor].Sum, true
}

// ---- delete (task 2.3) ----

type sessDeletedMsg struct {
	file string
	how  string
	err  error
}

func (m *Model) openFile() string {
	if m.be == nil {
		return ""
	}
	return m.be.SessionFile()
}

func (m *Model) deleter() pi.Deleter {
	return pi.Deleter{AgentDir: m.agentDir, Open: m.openFile(), Trash: m.trash}
}

// askDelete checks the guards at once, so a session in use is refused before
// any question, then asks. Delete checks them again when it runs.
func (m *Model) askDelete() tea.Cmd {
	s, ok := m.selectedSession()
	if !ok {
		return nil
	}
	if err := pi.Guard(m.agentDir, s.File, s.ID, m.openFile()); err != nil {
		return m.showToast("can't delete: " + err.Error())
	}
	m.delTarget = s
	m.picker = "sessdel"
	m.OpenDialog(dialog.Frame{
		Title:   "Delete session?",
		Items:   []dialog.Item{{Label: "Cancel"}, {Label: "Move to trash"}},
		Preview: []string{sessionLabel(s), filepath.Base(s.File)},
		Help:    "enter choose · esc back",
	})
	return nil
}

func sessionLabel(s pi.Summary) string {
	if s.Name != "" {
		return s.Name
	}
	return "(empty)"
}

// confirmDelete runs the choice made in the "Delete session?" dialogs.
func (m *Model) confirmDelete(permanent bool) tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor != 1 { // Cancel
		m.backToSessions()
		return nil
	}
	s, d := m.delTarget, m.deleter()
	m.backToSessions()
	return func() tea.Msg {
		how, err := d.Delete(context.Background(), s.File, s.ID, permanent)
		return sessDeletedMsg{file: s.File, how: how, err: err}
	}
}

// backToSessions closes a confirm dialog and returns to the manager.
func (m *Model) backToSessions() {
	m.closeDialog()
	m.picker = "sessions"
}

func (m *Model) sessDeleted(msg sessDeletedMsg) tea.Cmd {
	if errors.Is(msg.err, pi.ErrNoTrash) {
		for _, s := range append(append([]pi.Summary{}, m.sessions...), m.allSessions...) {
			if s.File == msg.file {
				m.delTarget = s
			}
		}
		if m.picker != "sessions" {
			return nil
		}
		m.picker = "sessdelperm"
		m.OpenDialog(dialog.Frame{
			Title:   "No trash tool found",
			Items:   []dialog.Item{{Label: "Cancel"}, {Label: "Delete permanently"}},
			Preview: []string{sessionLabel(m.delTarget), "install `trash-cli` to get a recoverable delete"},
			Help:    "enter choose · esc back",
		})
		return nil
	}
	if msg.err != nil {
		return m.showToast("delete: " + msg.err.Error())
	}
	drop := func(in []pi.Summary) []pi.Summary {
		out := in[:0:0]
		for _, s := range in {
			if s.File != msg.file {
				out = append(out, s)
			}
		}
		return out
	}
	m.sessions, m.allSessions = drop(m.sessions), drop(m.allSessions)
	delete(m.sess.hits, msg.file)
	cmd := m.fillSessions()
	return tea.Batch(cmd, m.showToast("session "+msg.how))
}

// ---- rename (task 2.4) ----

type sessRenamedMsg struct {
	file, name string
	err        error
}

// askRename opens a name prompt for the highlighted session. The open session
// is renamed over RPC; any other goes through the bridge (Pi's own writer),
// after the same claim and lock checks as delete.
func (m *Model) askRename() tea.Cmd {
	s, ok := m.selectedSession()
	if !ok {
		return nil
	}
	isOpen := m.openFile() != "" && s.File == m.openFile()
	if !isOpen {
		if err := pi.Guard(m.agentDir, s.File, s.ID, m.openFile()); err != nil {
			return m.showToast("can't rename: " + err.Error())
		}
		if m.be == nil || !m.be.CanRenameOther() {
			return m.showToast("renaming other sessions needs the creampi extension")
		}
	}
	m.renTarget = s
	m.followUp = "renamefile"
	text := ""
	if s.Named {
		text = s.Name
	}
	m.OpenDialog(dialog.Frame{Title: "Rename session", Input: true, Text: text, Placeholder: "name", Help: "enter save · esc cancel"})
	return nil
}

func (m *Model) doRenameFile(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	if name == "" {
		return m.showToast("a name is needed")
	}
	s, be, d := m.renTarget, m.be, m.deleter()
	open := m.openFile()
	return func() tea.Msg {
		if s.File == open {
			return sessRenamedMsg{file: s.File, name: name, err: be.Rename(context.Background(), name)}
		}
		// the claims may have changed while the prompt was open
		if err := pi.Guard(d.AgentDir, s.File, s.ID, open); err != nil {
			return sessRenamedMsg{file: s.File, name: name, err: err}
		}
		return sessRenamedMsg{file: s.File, name: name, err: be.RenameFile(context.Background(), s.File, name)}
	}
}

func (m *Model) sessRenamed(msg sessRenamedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToast("rename: " + msg.err.Error())
	}
	set := func(in []pi.Summary) {
		for i := range in {
			if in[i].File == msg.file {
				in[i].Name, in[i].Named = msg.name, true
			}
		}
	}
	set(m.sessions)
	set(m.allSessions)
	if msg.file == m.openFile() {
		m.sessionName = msg.name
	}
	cmd := m.fillSessions()
	return tea.Batch(cmd, m.showToast("renamed"))
}
