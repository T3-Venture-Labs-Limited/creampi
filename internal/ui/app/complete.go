package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"
)

const complRows = 10

// complItem is one completion row.
type complItem struct {
	label string
	desc  string
	image bool
	local bool // a creampi command, not sent to Pi
}

// completion is the popup above the editor.
type completion struct {
	open   bool
	kind   string // "file" for @ paths, "args" for a command's arguments
	token  string // the text after @, or after the command name
	items  []complItem
	cursor int
	hint   string // a command's argument-hint, shown alone while no list is open
	cmd    string // the command an "args" list belongs to
}

// ArgSuggestion is one argument a command could take.
type ArgSuggestion struct{ Value, Desc string }

// CompletionSource offers argument suggestions for a Pi command. Complete
// returns what it knows for the argument text typed so far, or nothing. Pi 1.3.0 gives creampi
// no such source, so none is set and a command with no known arguments shows no list.
type CompletionSource interface {
	Complete(command, typed string) []ArgSuggestion
}

// SetCompletionSource sets where command argument suggestions come from (nil: none).
func (m *Model) SetCompletionSource(s CompletionSource) { m.argSource = s }

// argContext splits a prompt of the form "/name args" (one line) into the name and the
// argument text, when name is a Pi command creampi does not run itself.
func (m *Model) argContext(text string) (name, typed string, ok bool) {
	if !strings.HasPrefix(text, "/") || strings.Contains(text, "\n") {
		return "", "", false
	}
	name, typed, found := strings.Cut(text[1:], " ")
	if !found || name == "" || isLocalCommand(name) {
		return "", "", false
	}
	for _, c := range m.commands {
		if c.Name == name {
			return name, typed, true
		}
	}
	return "", "", false
}

// argCompletion is the popup for the command's arguments: the source's suggestions filtered by
// what is typed, or just the template's argument-hint while nothing is typed.
func (m *Model) argCompletion(name, typed string) completion {
	c := completion{kind: "args", cmd: name, token: typed}
	if m.argSource != nil {
		typedLower := strings.ToLower(typed)
		for _, s := range m.argSource.Complete(name, typed) {
			if typed != "" && !strings.HasPrefix(strings.ToLower(s.Value), typedLower) {
				continue
			}
			if s.Value == typed { // already complete: nothing left to offer
				continue
			}
			c.items = append(c.items, complItem{label: s.Value, desc: s.Desc})
			if len(c.items) == complRows {
				break
			}
		}
	}
	if len(c.items) > 0 {
		c.open = true
		return c
	}
	if typed == "" {
		for _, cmd := range m.commands {
			if cmd.Name == name {
				c.hint = cmd.ArgumentHint
			}
		}
	}
	return c
}

func (m *Model) syncCompl() {
	text := m.ed.Value()
	// only @ files complete inline: commands and skills live in the commands dialog (/ or ctrl+p)
	at := lastAt(text)
	if at < 0 {
		m.compl = completion{}
		if name, typed, ok := m.argContext(text); ok {
			keep := m.compl.cursor
			m.compl = m.argCompletion(name, typed)
			m.compl.cursor = keep
		}
	} else if tok := text[at+1:]; strings.ContainsAny(tok, " \n") {
		m.compl = completion{}
	} else {
		m.compl = completion{open: true, kind: "file", token: tok, items: fileItems(m.filesCache, tok)}
	}
	if m.compl.cursor >= len(m.compl.items) {
		m.compl.cursor = 0
	}
}

func lastAt(s string) int {
	i := strings.LastIndexByte(s, '@')
	if i < 0 {
		return -1
	}
	if i > 0 && !strings.ContainsAny(s[i-1:i], " \n") && s[i-1] != '\n' {
		// @ mid-token is still a mention if the char before is whitespace or start.
		// already handled: only accept if before is start or space.
	}
	if i > 0 {
		prev := s[i-1]
		if prev != ' ' && prev != '\n' && prev != '\t' {
			return -1
		}
	}
	return i
}

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

func fileItems(files []string, token string) []complItem {
	if len(files) == 0 {
		return nil
	}
	var picks []string
	if token == "" {
		picks = files
		if len(picks) > complRows {
			picks = picks[:complRows]
		}
	} else {
		for _, match := range fuzzy.Find(token, files) {
			picks = append(picks, match.Str)
			if len(picks) == complRows {
				break
			}
		}
	}
	var out []complItem
	for _, p := range picks {
		out = append(out, complItem{label: p, image: imageExt[strings.ToLower(filepath.Ext(p))]})
	}
	return out
}

func (m *Model) complView(width int) string {
	st := &m.styles
	if !m.compl.open && m.compl.hint != "" { // a template's argument-hint, with no list to choose from
		return st.Faint.Render(ansi.Truncate(m.compl.hint, max(width-2, 8), "…"))
	}
	if !m.compl.open || len(m.compl.items) == 0 {
		return ""
	}
	var lines []string
	for i, it := range m.compl.items {
		mark := ""
		if it.image {
			mark = " image"
		}
		line := it.label
		if it.desc != "" {
			line += "  " + it.desc
		}
		line += mark
		line = ansi.Truncate(line, max(width-2, 8), "…")
		if i == m.compl.cursor {
			lines = append(lines, st.Primary.Render(line))
		} else {
			lines = append(lines, st.Base.Render(it.label)+st.Faint.Render(strings.TrimPrefix(line, it.label)))
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) acceptCompl() {
	if !m.compl.open || len(m.compl.items) == 0 {
		return
	}
	it := m.compl.items[m.compl.cursor]
	text := m.ed.Value()
	switch m.compl.kind {
	case "file":
		if it.image {
			at := lastAt(text)
			if at >= 0 {
				m.ed.SetValue(text[:at])
			}
			m.compl.open = false
			m.pendingAttach = m.mentionPath(it.label)
			return
		}
		at := lastAt(text)
		if at < 0 {
			at = len(text)
			text += "@"
		}
		m.ed.SetValue(text[:at] + "@" + it.label + " ")
	case "args":
		m.ed.SetValue("/" + m.compl.cmd + " " + it.label)
	}
	m.compl.open = false
}

func (m *Model) refreshFiles() tea.Cmd {
	cwd := m.cwd
	if cwd == "" || cwd == m.filesFor && time.Since(m.filesAt) < 30*time.Second {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", "-C", cwd, "ls-files", "--cached", "--others", "--exclude-standard").Output()
		if err != nil {
			return filesMsg{cwd: cwd}
		}
		var files []string
		for _, ln := range strings.Split(string(out), "\n") {
			if ln = strings.TrimSpace(ln); ln != "" {
				files = append(files, ln)
			}
		}
		return filesMsg{cwd: cwd, files: files}
	}
}

type filesMsg struct {
	cwd   string
	files []string
}

func (m *Model) complKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.compl.open = false
		return m, nil
	case "up", "ctrl+p":
		if m.compl.cursor > 0 {
			m.compl.cursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.compl.cursor+1 < len(m.compl.items) {
			m.compl.cursor++
		}
		return m, nil
	case "tab", "enter":
		m.acceptCompl()
		if p := m.pendingAttach; p != "" {
			m.pendingAttach = ""
			return m, m.attachFile(p)
		}
		return m, nil
	}
	return m, nil
}
