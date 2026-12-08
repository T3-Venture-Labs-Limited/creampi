package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/openable"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pane"
)

// Opening what the transcript points at: a file in the user's editor, a link in a
// browser, in a tmux pane beside creampi when there is tmux. Nothing the agent wrote is ever run: a
// name reaches the editor only as the file to open (see openable.Resolver and pane.Tmux).

// openState is what creampi remembers about the panes it opened for files and links.
type openState struct {
	pane string // the pane an editor was opened in for a file, while it lives
	nvim bool   // ... and that editor is Neovim
	sock string // Neovim's socket, so a later file goes to the same Neovim
	bin  string // Neovim's program, for talking to it
	seq  int
	list []openEntry // what O listed, for the picker

	// hooks for tests
	nvimRun func(args ...string) error
	exec    func(argv []string, dir string) tea.Cmd
	openURL func(url string) error
	tbRun   func(bin string, args ...string) ([]byte, error) // runs terminal-browser, for tests
}

type openPathMsg struct {
	t    openable.Target
	res  openable.Resolved
	err  error
	bare bool             // the word under the cursor was tried as a path though it did not look like one
	next *openable.Target // when a bare word is no file: the tool row's file, if its call names one
}

type openWatchMsg struct{ gone bool }

type fileEditorDoneMsg struct{ err error }

type linkOpenedMsg struct{ text string }

// ---- the editor's command line ----

// viFamily says the editor takes +line and -- the way vi does.
func viFamily(bin string) bool {
	switch filepath.Base(bin) {
	case "vi", "vim", "nvim", "view", "gvim", "vimx", "ex":
		return true
	}
	return false
}

// fileArgv is the editor's command line for opening abs: the program (resolved by the caller), the
// user's own flags, and then, for the vi family, +line and -- so the name can never be read as an
// option, and for any other editor just the name. abs is absolute, so it starts with "/". listen is
// a socket for Neovim to listen on, "" for none.
func fileArgv(ed, bin, abs string, line int, listen string) []string {
	parts := strings.Fields(ed)
	if len(parts) == 0 {
		return nil
	}
	argv := append([]string{bin}, parts[1:]...)
	if viFamily(parts[0]) {
		if listen != "" && filepath.Base(parts[0]) == "nvim" {
			argv = append(argv, "--listen", listen)
		}
		if line > 0 {
			argv = append(argv, "+"+strconv.Itoa(line))
		}
		argv = append(argv, "--")
	}
	return append(argv, abs)
}

// editorCommand is the editor command line: Pi's setting, $VISUAL, $EDITOR, else the first of nvim, vim, vi found.
func (m *Model) editorCommand() string { return m.secretsEditor() }

// ---- resolving, off the UI loop ----

func (m *Model) resolver(top string) openable.Resolver {
	r := openable.Resolver{Cwd: m.cwd, Top: top, State: m.stateDirPath()}
	r.Home, _ = os.UserHomeDir()
	if m.sec.vault != nil {
		r.Secrets = m.sec.vault.Path
	}
	return r
}

// openTarget finds the file a path names and then opens it.
func (m *Model) openTarget(t openable.Target, bare bool, next *openable.Target) tea.Cmd {
	cwd := m.cwd
	mk := func(top string) openable.Resolver { return m.resolver(top) }
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		top, _ := gitdiff.Root(ctx, cwd)
		res, err := mk(top).Resolve(t)
		return openPathMsg{t: t, res: res, err: err, bare: bare, next: next}
	}
}

func (m *Model) openPathDone(msg openPathMsg) tea.Cmd {
	switch {
	case msg.err == nil:
		return m.openInEditor(msg.res, msg.t.Line, msg.t.Text)
	case msg.bare && errorsIs(msg.err, openable.ErrNotFound):
		if msg.next != nil {
			return m.openTarget(*msg.next, false, nil)
		}
		return m.showToast(openNothingNotice)
	case errorsIs(msg.err, openable.ErrNotFound):
		return m.showToast(msg.t.Text + ": no such file or folder")
	case errorsIs(msg.err, openable.ErrProtected):
		return m.showToastKind(msg.t.Text+": "+openable.ErrProtected.Error(), "warning")
	}
	return m.showToastKind(msg.t.Text+": "+msg.err.Error(), "warning")
}

const openNothingNotice = "nothing to open here: put the cursor on a picture, a file path or a link (O lists them all)"

// ---- a file in the editor ----

// openInEditor opens an existing, resolved file or folder in the user's editor: in a pane beside
// creampi in tmux, otherwise by handing the terminal to the editor.
func (m *Model) openInEditor(res openable.Resolved, line int, shown string) tea.Cmd {
	ed := m.editorCommand()
	if ed == "" {
		return m.showToastKind("no editor: set Pi's External editor, $VISUAL or $EDITOR, or install nvim, vim or vi", "warning")
	}
	name := strings.Fields(ed)[0]
	bin, err := m.lookPath(name)
	if err != nil {
		return m.showToastKind(fmt.Sprintf("editor %q not found", name), "warning")
	}
	cfg := config.Load(m.cfgPath()).Open
	side, where := pane.Right, "to the right"
	if cfg.Below() {
		side, where = pane.Below, "below"
	}
	label := shown
	if line > 0 && !strings.Contains(label, ":") {
		label += ":" + strconv.Itoa(line)
	}
	nvim := filepath.Base(name) == "nvim"

	tm := m.paneTmux()
	if here, ok := tm.Here(); ok {
		if m.opn.pane != "" && !tm.Alive(m.opn.pane) {
			m.forgetEditorPane()
		}
		if m.opn.pane != "" { // an editor pane of ours is still open
			if m.opn.nvim && m.opn.sock != "" {
				if err := m.nvimOpen(res.Path, line); err == nil {
					_ = tm.Select(m.opn.pane)
					return m.showToast("opened " + label + " in the editor pane")
				}
			} else if !m.opn.nvim {
				argv := fileArgv(ed, bin, res.Path, line, "")
				if id, err := tm.Split(m.opn.pane, pane.Below, m.cwd, argv); err == nil && id != "" {
					return m.showToast("opened " + label + " in a pane below the editor")
				}
			}
		}
		listen := ""
		if nvim {
			listen = m.nvimSocket()
		}
		argv := fileArgv(ed, bin, res.Path, line, listen)
		if id, err := tm.Split(here, side, m.cwd, argv); err == nil && id != "" {
			m.opn.pane, m.opn.nvim, m.opn.sock, m.opn.bin = id, nvim && listen != "", listen, bin
			return tea.Batch(m.showToast("opened "+label+" in a pane "+where), m.openTick())
		}
	}
	argv := fileArgv(ed, bin, res.Path, line, "")
	if m.opn.exec != nil {
		return m.opn.exec(argv, m.cwd)
	}
	// The user's own configured editor, opened on the one file they asked for: running it is the feature.
	c := exec.Command(argv[0], argv[1:]...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c.Dir = m.cwd
	return tea.ExecProcess(c, func(err error) tea.Msg { return fileEditorDoneMsg{err: err} })
}

func errorsIs(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// nvimSocket is where the next Neovim opened for a file listens: in creampi's runtime folder, which only
// the user can enter.
func (m *Model) nvimSocket() string {
	dir := m.runDirPath()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	m.opn.seq++
	sock := filepath.Join(dir, fmt.Sprintf("nvim-%d-%d.sock", os.Getpid(), m.opn.seq))
	if len(sock) > 100 { // a Unix socket path has room for about 104 bytes: Neovim could not listen on a longer one
		return ""
	}
	return sock
}

// runDirPath is creampi's runtime folder, beside the bridge's socket.
func (m *Model) runDirPath() string {
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		return filepath.Join(x, "creampi")
	}
	return filepath.Join(m.stateDirPath(), "run")
}

// nvimOpen adds a file to the Neovim of the editor pane. It sends no keys: the file is opened with
// --remote and the cursor placed with --remote-expr, so nothing can be typed into the user's file
// whatever mode Neovim is in.
func (m *Model) nvimOpen(abs string, line int) error {
	run := m.opn.nvimRun
	if run == nil {
		bin := m.opn.bin
		run = func(args ...string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, bin, args...).Run() // the editor creampi started, a fixed set of options
		}
	}
	if err := run("--server", m.opn.sock, "--remote", abs); err != nil {
		return err
	}
	if line > 0 {
		_ = run("--server", m.opn.sock, "--remote-expr", fmt.Sprintf("cursor(%d,1)", line))
	}
	return nil
}

func (m *Model) forgetEditorPane() {
	if m.opn.sock != "" {
		_ = os.Remove(m.opn.sock)
	}
	m.opn.pane, m.opn.nvim, m.opn.sock, m.opn.bin = "", false, "", ""
}

// openTick checks every couple of seconds that the editor pane of ours still lives.
func (m *Model) openTick() tea.Cmd {
	id := m.opn.pane
	if id == "" {
		return nil
	}
	tm := m.paneTmux()
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return openWatchMsg{gone: !tm.Alive(id)} })
}

func (m *Model) openWatched(msg openWatchMsg) tea.Cmd {
	if m.opn.pane == "" {
		return nil
	}
	if msg.gone {
		m.forgetEditorPane()
		return nil
	}
	return m.openTick()
}

// ---- a link ----

// openLink opens a link in the browser the user chose. It is checked once more here: only an http or
// https address with a host and no user part ever reaches a browser.
func (m *Model) openLink(url string) tea.Cmd {
	t, ok := openable.Candidate(url)
	if !ok || t.Kind != openable.Link {
		return m.showToast("not a web address: " + url)
	}
	url = t.Text
	cfg := config.Load(m.cfgPath()).Open
	if !cfg.TerminalBrowser() {
		return m.openSystemLink(url, "")
	}
	tm := m.paneTmux()
	here, inTmux := tm.Here()
	if !inTmux {
		return m.openSystemLink(url, "terminal-browser needs tmux to open a pane: ")
	}
	bin, err := m.lookPath("terminal-browser")
	if err != nil {
		return m.openSystemLink(url, "terminal-browser was not found: ")
	}
	// a browser already open in this tmux window takes the page as a new tab (checked: terminal-browser
	// 0.15.3, from a child process with no terminal, inside tmux); otherwise the page gets a pane
	if key := m.openBrowserKey(bin); key != "" {
		if _, err := m.runTerminalBrowser(bin, "new-tab", "--browser", key, url); err == nil {
			return m.showToast("opened " + url + " in a new terminal-browser tab")
		}
	}
	side := pane.Right
	if cfg.Below() {
		side = pane.Below
	}
	if _, err := tm.Split(here, side, m.cwd, []string{bin, "open", url}); err != nil {
		return m.openSystemLink(url, "terminal-browser could not be started ("+err.Error()+"): ")
	}
	return m.showToast("opened " + url + " in terminal-browser")
}

// openSystemLink hands a link to the system's browser as a single argument, never through a shell.
func (m *Model) openSystemLink(url, why string) tea.Cmd {
	return func() tea.Msg {
		var err error
		if m.opn.openURL != nil {
			err = m.opn.openURL(url)
		} else {
			err = systemOpen(url)
		}
		if err != nil {
			return errMsg{"open link", err}
		}
		return linkOpenedMsg{text: why + "opened " + url + " in the system browser"}
	}
}

// openerFor is the program that opens a file or an address with the system's default application.
func openerFor(goos string) string {
	if goos == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// systemOpen starts the system's opener on one argument: open on macOS, xdg-open elsewhere.
func systemOpen(arg string) error {
	return exec.Command(openerFor(runtime.GOOS), arg).Start() // one argument, no shell
}

func (m *Model) runTerminalBrowser(bin string, args ...string) ([]byte, error) {
	if m.opn.tbRun != nil {
		return m.opn.tbRun(bin, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Output() // the program the user chose, a fixed set of words and one address
}

// openBrowserKey is the key of a terminal-browser already open in this tmux window, or "".
func (m *Model) openBrowserKey(bin string) string {
	out, err := m.runTerminalBrowser(bin, "ls", "--json")
	if err != nil {
		return ""
	}
	var doc struct {
		Browsers []struct {
			Key          string `json:"key"`
			InCurrentTab bool   `json:"inCurrentTab"`
		} `json:"browsers"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return ""
	}
	for _, b := range doc.Browsers {
		if b.InCurrentTab && b.Key != "" {
			return b.Key
		}
	}
	return ""
}
