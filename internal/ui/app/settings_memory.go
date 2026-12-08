package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/memfiles"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// memState is what the Memory tab remembers.
type memState struct {
	dir      string // replaces the real memory folder in tests
	files    []memfiles.File
	injected InjectedMemory
	haveInj  bool
	noBridge bool // the companion extension is not there, so what was sent cannot be known
	rows     []memRow
	hits     []memfiles.Hit
	query    string
	viewFile string // the file the viewer shows
}

type memRow struct {
	kind string // toggle, injected, file, search
	file int
}

type memInjectedMsg struct {
	im  InjectedMemory
	err error
}

type memSearchMsg struct {
	query string
	hits  []memfiles.Hit
}

func (m *Model) memoryDir() string {
	if m.mem.dir != "" {
		return m.mem.dir
	}
	return memfiles.Dir(m.agentDir)
}

// loadMemory reads the injected block from the bridge (the last request's).
func (m *Model) loadMemory() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		im, err := be.MemoryInjected(context.Background())
		return memInjectedMsg{im: im, err: err}
	}
}

func (m *Model) memoryInjected(msg memInjectedMsg) tea.Cmd {
	m.mem.noBridge = msg.err != nil && errors.Is(msg.err, bridge.ErrNoBridge)
	if msg.err == nil {
		m.mem.injected, m.mem.haveInj = msg.im, true
	}
	m.refreshSettings()
	return nil
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return t.Format("2006-01-02")
}

func (m *Model) injectionLabel() (label, hint string) {
	st := m.over.memory
	switch {
	case st.Supported != nil && !*st.Supported:
		return "Memory injection", "unavailable: this provider's request format can't be adjusted (" + st.Shape + ")"
	case m.memoryOff():
		return "Memory injection", "paused for this session · enter to resume"
	}
	return "Memory injection", "on · enter to pause for this session"
}

// maxPaneLines bounds how much of a file the right-hand pane holds.
const maxPaneLines = 600

func (m *Model) memoryBody() tabBody {
	m.set.rows = nil
	m.mem.rows = nil
	m.mem.files = memfiles.List(m.memoryDir())
	var items []dialog.Item
	add := func(it dialog.Item, r memRow) {
		items = append(items, it)
		m.mem.rows = append(m.mem.rows, r)
		m.set.rows = append(m.set.rows, setRow{kind: "mem"})
	}
	items = append(items, dialog.Item{Label: "This session", Header: true})
	l, h := m.injectionLabel()
	add(dialog.Item{Label: l, Hint: h}, memRow{kind: "toggle"})
	add(dialog.Item{Label: "Injected in the last request", Hint: m.injectedHint()}, memRow{kind: "injected"})
	items = append(items, dialog.Item{Label: m.filesHeader(), Header: true})
	for i, f := range m.mem.files {
		add(dialog.Item{Label: f.Name, Hint: fmt.Sprintf("%s · %d B · %s", f.Kind, f.Size, ago(f.Modified))}, memRow{kind: "file", file: i})
	}
	return tabBody{Items: items, Preview: m.memoryPane(), Help: "enter open/toggle · / search files · [ ] scroll"}
}

// memoryPane is the right-hand pane: the text of the highlighted file (the whole
// file, read-only), the memory pi-memory injected into the last request, or what
// the switch does. With no memory files at all it explains how memory is kept.
func (m *Model) memoryPane() []string {
	r, ok := m.currentMemRow()
	if len(m.mem.files) == 0 {
		return []string{
			"Nothing remembered yet.",
			"",
			"pi-memory keeps notes in " + m.memoryDir() + ":",
			"  MEMORY.md       long-term facts and preferences",
			"  SCRATCHPAD.md   things to do or keep in mind",
			"  daily/DATE.md   a log for each day",
			"",
			"Ask the agent to remember something, or keep working: it writes notes as it goes. They are added to the start of each model request, which you can see under \"Injected in the last request\".",
		}
	}
	if !ok {
		return nil
	}
	switch r.kind {
	case "toggle":
		return []string{
			"Pause memory for this session.",
			"",
			"While it is paused the memory text is left out of every model request of this session, the rest of the prompt and the memory tools stay, and no memory file changes. It is remembered per session, also after Apply or a restart.",
		}
	case "injected":
		b := m.mem.injected.Block
		if !m.mem.haveInj || b == nil {
			switch {
			case m.mem.noBridge:
				return []string{"creampi's companion extension is needed to see what was sent.", "", "It is not connected here: run creampi install, then restart creampi."}
			case m.mem.haveInj && m.mem.injected.Shape == "":
				return []string{"Nothing has been sent yet in this session.", "", "Send a message, then look again."}
			case m.mem.haveInj && !m.hasMemoryExtension():
				return []string{"pi-memory is not loaded in this profile, so no memory is added to requests.", "", "creampi extensions install memory adds it."}
			}
			return []string{"No memory was sent in the last request.", "", "Send a message, then look again."}
		}
		head := fmt.Sprintf("%d characters sent in the last request", b.Chars)
		if b.Cut {
			head += " (cut by pi-memory's injection limit)"
		}
		return append([]string{head, ""}, strings.Split(strings.TrimRight(b.Text, "\n"), "\n")...)
	case "file":
		f := m.mem.files[r.file]
		lines, err := memfiles.Read(f.Path)
		if err != nil {
			return []string{"can't read " + f.Name + ": " + err.Error()}
		}
		out := []string{f.Name + " · read-only", ""}
		if len(lines) > maxPaneLines {
			out = append(out, lines[:maxPaneLines]...)
			return append(out, "", fmt.Sprintf("… %d more lines: press enter to read the whole file", len(lines)-maxPaneLines))
		}
		return append(out, lines...)
	}
	return nil
}

func (m *Model) currentMemRow() (memRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.mem.rows) {
		return memRow{}, false
	}
	return m.mem.rows[top.Cursor], true
}

func (m *Model) memoryKey(k string) (tea.Cmd, bool) {
	switch k {
	case "/":
		return m.askMemorySearch(), true
	case "enter", "space":
		r, ok := m.currentMemRow()
		if !ok {
			return nil, true
		}
		switch r.kind {
		case "toggle":
			if st := m.over.memory; st.Supported != nil && !*st.Supported {
				return m.showToast("memory injection can't be paused for this provider's request format"), true
			}
			return m.toggleMemoryOff(!m.memoryOff()), true
		case "injected":
			return m.viewInjected(), true
		case "file":
			return m.viewMemoryFile(m.mem.files[r.file].Path, m.mem.files[r.file].Name, 0), true
		}
		return nil, true
	}
	return nil, false
}

// viewLines shows lines read-only in a scrollable dialog above Settings.
func (m *Model) viewLines(title string, lines []string, line int) {
	m.picker = "setview"
	f := dialog.Frame{Title: title, Help: "↑↓ scroll · esc back"}
	for _, ln := range lines {
		f.Items = append(f.Items, dialog.Item{Label: ansi.Truncate(strings.ReplaceAll(ln, "\t", "    "), 78, "…")})
	}
	if line > 0 && line <= len(lines) {
		f.Cursor = line - 1
	}
	m.OpenDialog(f)
}

// viewMemoryFile opens a memory file in the reader, at the line of a search hit when it has one. The reader
// wraps every line and never cuts one; nothing here writes to the file.
func (m *Model) viewMemoryFile(path, name string, line int) tea.Cmd {
	lines, err := memfiles.Read(path)
	if err != nil {
		return m.showToast("can't read " + name + ": " + err.Error())
	}
	anchor := ""
	if line > 0 && line <= len(lines) {
		anchor = lines[line-1]
	}
	m.openDocument(name+" · read-only", strings.Join(lines, "\n"), path, anchor)
	return nil
}

func (m *Model) viewInjected() tea.Cmd {
	b := m.mem.injected.Block
	if !m.mem.haveInj || b == nil {
		return m.showToast("no memory block was sent in the last request yet")
	}
	title := fmt.Sprintf("injected memory · %d chars", b.Chars)
	if b.Cut {
		title += " · CUT by the injection limit"
	}
	if b.Stripped {
		title += " · removed from the last request"
	}
	m.openDocument(title, strings.TrimRight(b.Text, "\n"), "", "")
	return nil
}

func (m *Model) askMemorySearch() tea.Cmd {
	m.followUp = "setinput"
	m.set.input = func(q string) tea.Cmd { return m.searchMemory(strings.TrimSpace(q)) }
	m.OpenDialog(dialog.Frame{Title: "Search memory", Input: true, Text: m.mem.query, Placeholder: "words (all must appear on a line)", Help: "enter search · esc cancel"})
	return nil
}

// searchMemory scans the files in the background.
func (m *Model) searchMemory(q string) tea.Cmd {
	m.mem.query = q
	files := memfiles.List(m.memoryDir())
	return func() tea.Msg { return memSearchMsg{query: q, hits: memfiles.Search(files, q)} }
}

func (m *Model) memorySearched(msg memSearchMsg) tea.Cmd {
	if msg.query != m.mem.query || !m.set.open {
		return nil
	}
	m.mem.hits = msg.hits
	if len(msg.hits) == 0 {
		return m.showToast("no memory line contains: " + msg.query)
	}
	m.picker = "memsearch"
	f := dialog.Frame{Title: fmt.Sprintf("memory search · %q · %d lines", msg.query, len(msg.hits)), Help: "enter open · esc back"}
	for _, h := range msg.hits {
		f.Items = append(f.Items, dialog.Item{Label: ansi.Truncate(fmt.Sprintf("%s:%d  %s", h.File, h.Line, h.Text), 78, "…")})
	}
	m.OpenDialog(f)
	return nil
}

// memoryHitOpened opens the file of the highlighted search hit at its line.
func (m *Model) memoryHitOpened() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.mem.hits) {
		return nil
	}
	h := m.mem.hits[top.Cursor]
	return m.viewMemoryFile(h.Path, h.File, h.Line)
}

// injectedHint says what was sent with the last request, or why it cannot be said: without the companion
// extension creampi cannot see requests (and it does not say nothing was sent), before the first request
// nothing has been sent yet, and without pi-memory nothing is added to a request.
func (m *Model) injectedHint() string {
	switch {
	case m.mem.noBridge:
		return "needs the companion extension"
	case !m.mem.haveInj:
		return "reading…"
	}
	b := m.mem.injected.Block
	switch {
	case b != nil:
		s := fmt.Sprintf("%d chars", b.Chars)
		if b.Cut {
			s += " · CUT by the injection limit"
		}
		if b.Stripped {
			s += " · removed from the last request"
		}
		return s
	case m.mem.injected.Shape == "": // the companion has seen no request
		return "nothing has been sent yet"
	case !m.hasMemoryExtension():
		return "pi-memory is not loaded"
	}
	return "none in the last request"
}

// hasMemoryExtension says whether pi-memory is among the extensions this profile loads.
func (m *Model) hasMemoryExtension() bool {
	for _, e := range m.exts {
		if strings.Contains(e.Name, "pi-memory") {
			return true
		}
	}
	return false
}

// filesHeader is the heading of the file list: how many files there are, and how large they are together.
func (m *Model) filesHeader() string {
	var total int64
	for _, f := range m.mem.files {
		total += int64(f.Size)
	}
	switch n := len(m.mem.files); n {
	case 0:
		return "Memory files · none"
	case 1:
		return "Memory files · 1 file · " + byteSize(total)
	default:
		return fmt.Sprintf("Memory files · %d files · %s", n, byteSize(total))
	}
}

// byteSize is a size as people write it: 812 B, 3.0 KB, 1.2 MB.
func byteSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
