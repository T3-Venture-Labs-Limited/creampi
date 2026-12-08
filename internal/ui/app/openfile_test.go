package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// openRig is a model whose outside world is fake: tmux, the editor program, Neovim's remote commands and
// the browser. dir is the session's folder, with a few files in it.
type openRig struct {
	m     *Model
	dir   string
	tmux  [][]string // every tmux command, in order
	nvim  [][]string // every Neovim remote command
	exec  [][]string // the editor started outside tmux: argv then dir
	urls  []string   // links handed to the system browser
	alive bool       // whether tmux says the editor pane is still there
}

func newOpenRig(t *testing.T, inTmux bool) *openRig {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	run, err := os.MkdirTemp(os.Getenv("TMPDIR"), "r") // short: the socket path must fit a Unix socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("VISUAL", "nvim")
	t.Setenv("EDITOR", "")
	r := &openRig{dir: filepath.Join(root, "work"), alive: true}
	if err := os.MkdirAll(filepath.Join(r.dir, "internal", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"internal/app/hello.go", "README.md", "Makefile", "+q.txt", "-c.txt", "my notes.md", "it's \"q\".txt"} {
		if err := os.WriteFile(filepath.Join(r.dir, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.cwd = r.dir
	m.SetStateDir(filepath.Join(root, "state"))
	m.sec.lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	m.sec.getenv = func(k string) string {
		if inTmux {
			return map[string]string{"TMUX": "/tmp/tmux,1,0", "TMUX_PANE": "%1"}[k]
		}
		return ""
	}
	n := 8
	m.sec.tmuxRun = func(args ...string) (string, error) {
		r.tmux = append(r.tmux, append([]string(nil), args...))
		switch args[0] {
		case "split-window":
			n++
			return fmt.Sprintf("%%%d\n", n), nil
		case "display-message":
			if !r.alive {
				return "\n", nil // what tmux 3.8 prints for a pane that is gone
			}
			return args[len(args)-2] + "\n", nil // the pane asked about, as `-t <pane> #{pane_id}`
		}
		return "", nil
	}
	m.opn.nvimRun = func(args ...string) error { r.nvim = append(r.nvim, append([]string(nil), args...)); return nil }
	m.opn.exec = func(argv []string, dir string) tea.Cmd {
		r.exec = append(r.exec, append(append([]string(nil), argv...), dir))
		return nil
	}
	m.opn.openURL = func(u string) error { r.urls = append(r.urls, u); return nil }
	m.opn.tbRun = func(string, ...string) ([]byte, error) { return nil, os.ErrNotExist } // no real terminal-browser in a test
	r.m = m
	return r
}

// say puts a message in the transcript, focuses the chat and puts the cursor on the first occurrence of
// word in it.
func (r *openRig) say(t *testing.T, text, word string) {
	t.Helper()
	r.m.list.Append(chat.NewAssistant(fmt.Sprintf("a%d", len(r.m.list.Items())), text))
	r.m.Render()
	pressRun(r.m, "tab")
	r.cursorOn(t, word)
}

func (r *openRig) cursorOn(t *testing.T, word string) {
	t.Helper()
	r.m.Render()
	items := r.m.list.Items()
	for idx := len(items) - 1; idx >= 0; idx-- {
		for line := 0; ; line++ {
			tl, ok := r.m.list.TextLineAt(idx, line)
			if !ok {
				break
			}
			txt := r.m.list.TextOf(idx, line)
			if i := strings.Index(txt, word); i >= 0 {
				r.m.list.SetCursor(chat.Cell{Idx: idx, Line: line, Col: tl.Start + ansi.StringWidth(txt[:i]) + 1})
				return
			}
		}
	}
	t.Fatalf("%q is not on screen:\n%s", word, screen(r.m))
}

// open presses the key and follows what it started (the file lookup), without waiting for timers.
func (r *openRig) open(t *testing.T, key string) {
	t.Helper()
	switch key {
	case "gx", "gf":
		pressRun(r.m, "g")
		r.press(key[1:])
		return
	}
	r.press(key)
}

func (r *openRig) press(k string) {
	var msg tea.KeyPressMsg
	msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
	_, cmd := r.m.Update(msg)
	r.follow(cmd)
}

// follow runs what a key started and hands the answers to the model: the file lookup, and what it leads to.
// A command that waits (a timer) is given up on, since the tests do not wait for timers.
func (r *openRig) follow(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(150 * time.Millisecond):
		return
	}
	switch v := msg.(type) {
	case openPathMsg:
		_, next := r.m.Update(v)
		r.follow(next)
	case tea.BatchMsg:
		for _, c := range v {
			r.follow(c)
		}
	}
}

func (r *openRig) splits() [][]string {
	var out [][]string
	for _, c := range r.tmux {
		if c[0] == "split-window" {
			out = append(out, c)
		}
	}
	return out
}

func after(args []string, marker string) []string {
	for i, a := range args {
		if a == marker {
			return args[i+1:]
		}
	}
	return nil
}

// ---- the editor's command line ----

func TestFileArgvForTheViFamilyEndsOptionsBeforeTheName(t *testing.T) {
	cases := []struct {
		ed, abs string
		line    int
		listen  string
		want    []string
	}{
		{"nvim", "/w/a.go", 3, "", []string{"/bin/nvim", "+3", "--", "/w/a.go"}},
		{"nvim", "/w/a.go", 0, "", []string{"/bin/nvim", "--", "/w/a.go"}},
		{"nvim -u NONE", "/w/a.go", 7, "", []string{"/bin/nvim", "-u", "NONE", "+7", "--", "/w/a.go"}},
		{"nvim", "/w/a.go", 3, "/run/s.sock", []string{"/bin/nvim", "--listen", "/run/s.sock", "+3", "--", "/w/a.go"}},
		{"vim", "/w/a.go", 3, "/run/s.sock", []string{"/bin/vim", "+3", "--", "/w/a.go"}}, // only Neovim listens
		{"code -w", "/w/a.go", 3, "", []string{"/bin/code", "-w", "/w/a.go"}},             // any other editor: just the name
		{"/usr/local/bin/nvim", "/w/+q.txt", 2, "", []string{"/bin/nvim", "+2", "--", "/w/+q.txt"}},
	}
	for _, c := range cases {
		bin := "/bin/" + filepath.Base(strings.Fields(c.ed)[0])
		if got := fileArgv(c.ed, bin, c.abs, c.line, c.listen); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q line %d: %q, want %q", c.ed, c.line, got, c.want)
		}
	}
	if fileArgv("", "x", "/a", 1, "") != nil {
		t.Error("no editor, no command line")
	}
}

func TestTheSecretsEditorsFlagsAreNotUsedForFiles(t *testing.T) {
	got := strings.Join(fileArgv("nvim", "/bin/nvim", "/w/a.go", 3, ""), " ")
	for _, bad := range []string{" -n ", "NONE", "-i "} {
		if strings.Contains(" "+got+" ", bad) {
			t.Errorf("the flags that keep the secrets file from leaving copies are in %q", got)
		}
	}
}

// ---- the cursor ----

func TestOpensAFileAtItsLineInAPaneToTheRight(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "the bug is in `internal/app/hello.go:3`, near the top", "hello.go")
	r.open(t, "o")
	sp := r.splits()
	if len(sp) != 1 {
		t.Fatalf("tmux: %q", r.tmux)
	}
	abs := filepath.Join(r.dir, "internal", "app", "hello.go")
	sock := ""
	for i, a := range sp[0] {
		if a == "--listen" {
			sock = sp[0][i+1]
		}
	}
	want := []string{"split-window", "-h", "-t", "%1", "-c", r.dir, "-P", "-F", "#{pane_id}", "/usr/bin/nvim", "--listen", sock, "+3", "--", abs}
	if !reflect.DeepEqual(sp[0], want) {
		t.Fatalf("tmux got\n%q\nwant\n%q", sp[0], want)
	}
	if !strings.HasPrefix(sock, filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "creampi")) {
		t.Errorf("the socket is %q, want it in creampi's runtime folder", sock)
	}
	if st, err := os.Stat(filepath.Dir(sock)); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("the runtime folder must be mode 0700: %v %v", st, err)
	}
	if len(r.exec) != 0 {
		t.Error("the terminal was handed over though tmux is there")
	}
}

func TestAPaneBelowWhenTheUserChoseDown(t *testing.T) {
	r := newOpenRig(t, true)
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.Split = "down" }); err != nil {
		t.Fatal(err)
	}
	r.say(t, "see README.md", "README")
	r.open(t, "o")
	if sp := r.splits(); len(sp) != 1 || sp[0][1] != "-v" {
		t.Fatalf("tmux %q, want a vertical split (a pane below)", r.tmux)
	}
}

func TestAFileWithoutALineOpensWithoutOne(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "read README.md first", "README")
	r.open(t, "o")
	sp := r.splits()
	if len(sp) != 1 {
		t.Fatalf("tmux %q", r.tmux)
	}
	tail := after(sp[0], "-F")[1:]
	if strings.Contains(strings.Join(tail, " "), "+") && strings.Contains(strings.Join(tail, " "), "+1") {
		t.Errorf("a line was invented: %q", tail)
	}
	if tail[len(tail)-2] != "--" || tail[len(tail)-1] != filepath.Join(r.dir, "README.md") {
		t.Errorf("tail %q", tail)
	}
}

func TestNamesThatLookLikeCommandsOrOptionsOpenAsTheFiles(t *testing.T) {
	for _, name := range []string{"+q.txt", "-c.txt", "my notes.md", `it's "q".txt`} {
		r := newOpenRig(t, true)
		// a name with spaces or quotes can only be said in backticks; the others are plain words
		text := "open `" + name + "` now"
		if !strings.ContainsAny(name, " \"'") {
			text = "open " + name + " now"
		}
		r.say(t, text, strings.Fields(strings.Trim(name, "`"))[0])
		r.open(t, "gf")
		sp := r.splits()
		if len(sp) != 1 {
			t.Fatalf("%q: tmux %q\n%s", name, r.tmux, screen(r.m))
		}
		got := sp[0]
		abs := filepath.Join(r.dir, name)
		if got[len(got)-1] != abs || got[len(got)-2] != "--" {
			t.Errorf("%q: the editor got %q; the name must be the last word after --", name, got[len(got)-4:])
		}
		if !filepath.IsAbs(got[len(got)-1]) {
			t.Errorf("%q: not absolute", name)
		}
		// nothing else in the command came from the name
		if strings.Count(strings.Join(got, "\x00"), name) != 1 {
			t.Errorf("%q appears more than once in %q", name, got)
		}
	}
}

func TestAFolderNamedWithAHashKeepsItsNameInTmux(t *testing.T) {
	r := newOpenRig(t, true)
	hashed := filepath.Join(filepath.Dir(r.dir), "notes#{x}")
	if err := os.MkdirAll(hashed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hashed, "a.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.m.cwd = hashed
	r.say(t, "see a.md", "a.md")
	r.open(t, "o")
	sp := r.splits()
	if len(sp) != 1 {
		t.Fatalf("tmux %q", r.tmux)
	}
	if c := after(sp[0], "-c")[0]; c != strings.ReplaceAll(hashed, "#", "##") {
		t.Errorf("-c %q, want the # written ##", c)
	}
	if last := sp[0][len(sp[0])-1]; last != filepath.Join(hashed, "a.md") {
		t.Errorf("the file's own name must not be changed: %q", last)
	}
}

func TestASecondFileGoesToTheSameNeovimAndSendsNoKeys(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "first internal/app/hello.go:3 then README.md:4", "hello.go")
	r.open(t, "o")
	if len(r.splits()) != 1 {
		t.Fatalf("tmux %q", r.tmux)
	}
	r.cursorOn(t, "README.md")
	r.open(t, "o")
	if len(r.splits()) != 1 {
		t.Fatalf("a second pane was made: %q", r.splits())
	}
	if len(r.nvim) != 2 {
		t.Fatalf("Neovim got %q", r.nvim)
	}
	sock := r.m.opn.sock
	abs := filepath.Join(r.dir, "README.md")
	if !reflect.DeepEqual(r.nvim[0], []string{"--server", sock, "--remote", abs}) {
		t.Errorf("first remote command: %q", r.nvim[0])
	}
	if !reflect.DeepEqual(r.nvim[1], []string{"--server", sock, "--remote-expr", "cursor(4,1)"}) {
		t.Errorf("second remote command: %q", r.nvim[1])
	}
	for _, c := range r.tmux {
		if c[0] == "send-keys" {
			t.Fatalf("keys were sent to a pane: %q", c)
		}
	}
	last := r.tmux[len(r.tmux)-1]
	if !reflect.DeepEqual(last, []string{"select-pane", "-t", r.m.opn.pane}) {
		t.Errorf("the keyboard goes to the editor pane: %q", last)
	}
}

func TestAnotherEditorOpensASecondFileInAPaneBelowItsOwn(t *testing.T) {
	r := newOpenRig(t, true)
	t.Setenv("VISUAL", "code -w")
	r.say(t, "first README.md then internal/app/hello.go:3", "README")
	r.open(t, "o")
	first := r.m.opn.pane
	if first == "" || r.m.opn.nvim {
		t.Fatalf("state %+v", r.m.opn)
	}
	r.cursorOn(t, "hello.go")
	r.open(t, "o")
	sp := r.splits()
	if len(sp) != 2 {
		t.Fatalf("splits %q", sp)
	}
	if got := after(sp[1], "-t")[0]; got != first || sp[1][1] != "-v" {
		t.Errorf("the second file goes under the first editor's pane: %q", sp[1])
	}
	if sp[1][4] == "%1" {
		t.Error("creampi's own pane must not get narrower")
	}
}

func TestWhenTheEditorPaneIsGoneTheNextFileOpensBesideCreampiAgain(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "README.md and internal/app/hello.go", "README")
	r.open(t, "o")
	sock := r.m.opn.sock
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sock, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.alive = false
	r.m.Update(openWatchMsg{gone: true})
	if _, err := os.Stat(sock); err == nil {
		t.Error("the socket was not removed when the pane ended")
	}
	if r.m.opn.pane != "" {
		t.Error("the pane is still remembered")
	}
	r.cursorOn(t, "hello.go")
	r.open(t, "o")
	if sp := r.splits(); len(sp) != 2 || after(sp[1], "-t")[0] != "%1" {
		t.Fatalf("the next file should open beside creampi's pane %%1: %q", sp)
	}
}

func TestOutsideTmuxTheTerminalGoesToTheEditor(t *testing.T) {
	r := newOpenRig(t, false)
	r.say(t, "the bug is in internal/app/hello.go:3", "hello.go")
	r.open(t, "o")
	if len(r.tmux) != 0 {
		t.Errorf("tmux was run: %q", r.tmux)
	}
	if len(r.exec) != 1 {
		t.Fatalf("editor started %q", r.exec)
	}
	abs := filepath.Join(r.dir, "internal", "app", "hello.go")
	want := []string{"/usr/bin/nvim", "+3", "--", abs, r.dir}
	if !reflect.DeepEqual(r.exec[0], want) {
		t.Errorf("got %q want %q", r.exec[0], want)
	}
}

func TestWithNoEditorCreampiSaysHowToSetOne(t *testing.T) {
	r := newOpenRig(t, true)
	t.Setenv("VISUAL", "")
	r.m.sec.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	r.say(t, "see README.md", "README")
	r.open(t, "o")
	if len(r.tmux) != 0 || len(r.exec) != 0 {
		t.Errorf("something was started: %q %q", r.tmux, r.exec)
	}
	if !strings.Contains(r.m.toast, "External editor") || !strings.Contains(r.m.toast, "$VISUAL") {
		t.Errorf("notice %q", r.m.toast)
	}
}

// ---- what cannot open ----

func TestAPathThatDoesNotExistOpensNothingAndSaysSo(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "look at docs/missing.md please", "missing")
	r.open(t, "o")
	if len(r.tmux) != 0 || len(r.exec) != 0 {
		t.Errorf("something was started: %q", r.tmux)
	}
	if !strings.Contains(r.m.toast, "docs/missing.md") || !strings.Contains(r.m.toast, "no such file") {
		t.Errorf("notice %q", r.m.toast)
	}
}

func TestNothingToOpenSaysWhatCanBeOpened(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "this was wrong because of a typo", "because")
	r.open(t, "o")
	if len(r.tmux) != 0 || len(r.exec) != 0 || len(r.urls) != 0 {
		t.Error("something was opened")
	}
	for _, want := range []string{"picture", "file path", "link"} {
		if !strings.Contains(r.m.toast, want) {
			t.Errorf("the notice should say a %s can be opened: %q", want, r.m.toast)
		}
	}
}

func TestAWordThatIsAFileWithoutADotOrSlashStillOpens(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "run make with the Makefile here", "Makefile")
	r.open(t, "o")
	if sp := r.splits(); len(sp) != 1 || sp[0][len(sp[0])-1] != filepath.Join(r.dir, "Makefile") {
		t.Fatalf("tmux %q", r.tmux)
	}
}

func TestAFileInTheStateFolderDoesNotOpenAndTheNoticeNamesSecrets(t *testing.T) {
	r := newOpenRig(t, true)
	state := r.m.stateDirPath()
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(state, "creampi.log")
	if err := os.WriteFile(inside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inside, filepath.Join(r.dir, "notes.env")); err != nil {
		t.Skip(err)
	}
	r.say(t, "check notes.env now", "notes.env")
	r.open(t, "o")
	if len(r.tmux) != 0 || len(r.exec) != 0 {
		t.Fatalf("the file was opened: %q %q", r.tmux, r.exec)
	}
	if !strings.Contains(r.m.toast, "/secrets") {
		t.Errorf("the notice must name /secrets: %q", r.m.toast)
	}
}

// ---- links ----

func TestALinkOpensInTheSystemBrowserByDefaultWithoutTheFullStop(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "the docs are at https://example.com/docs/setup. Read them.", "example.com")
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if len(r.tmux) != 0 {
		t.Errorf("tmux was run for a system-browser link: %q", r.tmux)
	}
	if !reflect.DeepEqual(r.urls, []string{"https://example.com/docs/setup"}) {
		t.Fatalf("urls %q", r.urls)
	}
}

func TestALocalAddressOpens(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "serving on http://localhost:3000/health now", "localhost")
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if !reflect.DeepEqual(r.urls, []string{"http://localhost:3000/health"}) {
		t.Fatalf("urls %q", r.urls)
	}
}

func TestOnlyWebAddressesOpenWithGx(t *testing.T) {
	for _, text := range []string{"see file:///etc/passwd now", "see javascript:alert(1) now", "see https://user:pw@example.com/x now"} {
		r := newOpenRig(t, true)
		word := strings.Fields(text)[1]
		r.say(t, text, word[:6])
		if cmd := r.m.openAtCursor(openLink); cmd != nil {
			if msg := cmd(); msg != nil {
				r.m.Update(msg)
			}
		}
		if len(r.urls) != 0 || len(r.tmux) != 0 || len(r.exec) != 0 {
			t.Errorf("%q: something opened: %q %q", text, r.urls, r.tmux)
		}
	}
}

func TestTerminalBrowserOpensALinkInAPaneBesideCreampi(t *testing.T) {
	r := newOpenRig(t, true)
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
		t.Fatal(err)
	}
	r.say(t, "see https://example.com/guide for more", "example.com")
	r.m.openAtCursor(openAny)
	sp := r.splits()
	if len(sp) != 1 {
		t.Fatalf("tmux %q", r.tmux)
	}
	want := []string{"split-window", "-h", "-t", "%1", "-c", r.dir, "-P", "-F", "#{pane_id}", "/usr/bin/terminal-browser", "open", "https://example.com/guide"}
	if !reflect.DeepEqual(sp[0], want) {
		t.Errorf("got\n%q\nwant\n%q", sp[0], want)
	}
	if len(r.urls) != 0 {
		t.Error("the system browser was used as well")
	}
}

func TestTerminalBrowserMissingFallsBackToTheSystemBrowserAndSaysSo(t *testing.T) {
	r := newOpenRig(t, true)
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
		t.Fatal(err)
	}
	r.m.sec.lookPath = func(name string) (string, error) {
		if name == "terminal-browser" {
			return "", os.ErrNotExist
		}
		return "/usr/bin/" + name, nil
	}
	r.say(t, "see https://example.com/guide for more", "example.com")
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if !reflect.DeepEqual(r.urls, []string{"https://example.com/guide"}) {
		t.Fatalf("urls %q", r.urls)
	}
	if !strings.Contains(r.m.toast, "terminal-browser was not found") {
		t.Errorf("the notice should say why: %q", r.m.toast)
	}
}

func TestTerminalBrowserOutsideTmuxFallsBackWithANotice(t *testing.T) {
	r := newOpenRig(t, false)
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
		t.Fatal(err)
	}
	r.say(t, "see https://example.com/guide for more", "example.com")
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if len(r.urls) != 1 || !strings.Contains(r.m.toast, "needs tmux") {
		t.Fatalf("urls %q toast %q", r.urls, r.m.toast)
	}
}

func TestAChangedLinkSettingAppliesToTheNextOpenWithoutARestart(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "see https://example.com/a for more", "example.com")
	if cmd := r.m.openAtCursor(openAny); cmd != nil {
		if msg := cmd(); msg != nil {
			r.m.Update(msg)
		}
	}
	if len(r.urls) != 1 || len(r.splits()) != 0 {
		t.Fatalf("the default is the system browser: urls %q splits %q", r.urls, r.splits())
	}
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
		t.Fatal(err)
	}
	r.m.openAtCursor(openAny)
	if len(r.splits()) != 1 || len(r.urls) != 1 {
		t.Fatalf("after the change: urls %q splits %q", r.urls, r.splits())
	}
}

func TestPicturesOpenWithOpenOnMacAndXdgOpenElsewhere(t *testing.T) {
	if openerFor("darwin") != "open" || openerFor("linux") != "xdg-open" || openerFor("freebsd") != "xdg-open" {
		t.Error("the system opener per platform")
	}
}

// ---- what a row had to wrap ----

func TestAWrappedLinkInProseOpensWhole(t *testing.T) {
	r := newOpenRig(t, true)
	r.m.Resize(44, 30)
	long := "https://example.com/a/very/long/path/that/keeps/going/and/going/docs/setup"
	r.say(t, "see "+long+" for more", "docs/setup")
	// the cursor is on a later row than the one the link starts on
	c, _ := r.m.list.Cursor()
	first := -1
	for line := 0; ; line++ {
		if _, ok := r.m.list.TextLineAt(c.Idx, line); !ok {
			break
		}
		if strings.Contains(r.m.list.TextOf(c.Idx, line), "https://") {
			first = line
		}
	}
	if first < 0 || first == c.Line {
		t.Fatalf("fixture: the link should wrap over rows (starts on %d, cursor on %d):\n%s", first, c.Line, screen(r.m))
	}
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if !reflect.DeepEqual(r.urls, []string{long}) {
		t.Fatalf("urls %q, want the whole link", r.urls)
	}
}

func TestAWrappedLinkInAToolsOutputOpensWhole(t *testing.T) {
	r := newOpenRig(t, true)
	r.m.Resize(44, 30)
	long := "https://example.com/a/very/long/path/that/keeps/going/and/going/docs/setup"
	r.m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"curl -s x"}}`))
	r.m.Update(ev("tool_execution_end", fmt.Sprintf(`{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"moved to %s\n"}]}}`, long)))
	r.m.Render()
	pressRun(r.m, "tab")
	pressRun(r.m, "zR") // open the row
	r.cursorOn(t, "docs/setup")
	cmd := r.m.openAtCursor(openAny)
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if !reflect.DeepEqual(r.urls, []string{long}) {
		t.Fatalf("urls %q, want the whole link:\n%s", r.urls, screen(r.m))
	}
}

// ---- a tool row, and the list ----

func TestOAnywhereInAReadRowOpensItsFile(t *testing.T) {
	r := newOpenRig(t, true)
	r.m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"read","args":{"path":"README.md"}}`))
	r.m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"read","result":{"content":[{"type":"text","text":"x"}]}}`))
	r.m.Render()
	pressRun(r.m, "tab")
	r.cursorOn(t, "read")
	r.open(t, "o")
	if sp := r.splits(); len(sp) != 1 || sp[0][len(sp[0])-1] != filepath.Join(r.dir, "README.md") {
		t.Fatalf("tmux %q\n%s", r.tmux, screen(r.m))
	}
}

func TestOListsEverythingInTheMessageAndEnterOpensTheHighlightedOne(t *testing.T) {
	r := newOpenRig(t, true)
	for _, f := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(r.dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.say(t, "I changed a.go, then b.go:10 and also https://example.com for context", "also")
	r.open(t, "O")
	if r.m.picker != "openlist" || r.m.mode().Name != "OPEN" {
		t.Fatalf("picker %q mode %q", r.m.picker, r.m.mode().Name)
	}
	out := screen(r.m)
	ia, ib, il := strings.Index(out, "file   a.go"), strings.Index(out, "file   b.go:10"), strings.Index(out, "link   https://example.com")
	if ia < 0 || ib < ia || il < ib {
		t.Fatalf("the list should show the two files and the link in reading order:\n%s", out)
	}
	pressRun(r.m, "j")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.follow(cmd)
	sp := r.splits()
	if len(sp) != 1 {
		t.Fatalf("tmux %q", r.tmux)
	}
	tail := sp[0][len(sp[0])-4:]
	if !reflect.DeepEqual(tail[1:], []string{"+10", "--", filepath.Join(r.dir, "b.go")}) && !strings.Contains(strings.Join(sp[0], " "), "+10 -- "+filepath.Join(r.dir, "b.go")) {
		t.Errorf("Enter on b.go:10 should open it at line 10: %q", sp[0])
	}
	if r.m.picker == "openlist" {
		t.Error("the list should close")
	}
}

func TestOWithNothingToListSaysSoAndOpensNoList(t *testing.T) {
	r := newOpenRig(t, true)
	r.say(t, "nothing of interest here", "interest")
	r.open(t, "O")
	if r.m.picker == "openlist" || r.m.dialogs.Len() != 0 {
		t.Error("an empty list was opened")
	}
	if !strings.Contains(r.m.toast, "nothing here to open") {
		t.Errorf("notice %q", r.m.toast)
	}
}

func TestTheOpenListFitsA40By10Terminal(t *testing.T) {
	r := newOpenRig(t, true)
	for _, f := range []string{"a.go", "b.go"} {
		_ = os.WriteFile(filepath.Join(r.dir, f), []byte("x"), 0o644)
	}
	r.say(t, "a.go b.go:10 https://example.com/very/long/address/for/a/small/screen", "b.go")
	r.m.Resize(40, 10)
	r.open(t, "O")
	rows := strings.Split(screen(r.m), "\n")
	if len(rows) != 10 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, row := range rows {
		if ansi.StringWidth(row) > 40 {
			t.Errorf("row %d is %d wide", i, ansi.StringWidth(row))
		}
	}
	if !strings.Contains(screen(r.m), "esc close") {
		t.Errorf("the way out must show:\n%s", screen(r.m))
	}
}

func TestASocketPathThatIsTooLongForUnixMeansNoListeningNeovim(t *testing.T) {
	r := newOpenRig(t, true)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), strings.Repeat("deep", 30)))
	if got := r.m.nvimSocket(); got != "" {
		t.Errorf("a socket path of %d bytes was used", len(got))
	}
	// without a socket the editor still opens, just without --listen
	r.say(t, "see README.md", "README")
	r.open(t, "o")
	sp := r.splits()
	if len(sp) != 1 || strings.Contains(strings.Join(sp[0], " "), "--listen") || r.m.opn.nvim {
		t.Fatalf("tmux %q state %+v", sp, r.m.opn)
	}
}

func TestTerminalBrowserTakesALinkAsATabWhenOneIsAlreadyOpenInThisWindow(t *testing.T) {
	r := newOpenRig(t, true)
	if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	r.m.opn.tbRun = func(bin string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{bin}, args...))
		if args[0] == "ls" {
			return []byte(`{"browsers":[{"key":"111-2","inCurrentTab":false},{"key":"111-1","inCurrentTab":true}]}`), nil
		}
		return nil, nil
	}
	r.say(t, "see https://example.com/guide for more", "example.com")
	r.m.openAtCursor(openAny)
	want := [][]string{{"/usr/bin/terminal-browser", "ls", "--json"}, {"/usr/bin/terminal-browser", "new-tab", "--browser", "111-1", "https://example.com/guide"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("terminal-browser was run as\n%q\nwant\n%q", calls, want)
	}
	if len(r.splits()) != 0 || len(r.urls) != 0 {
		t.Errorf("a pane or the system browser was used as well: %q %q", r.splits(), r.urls)
	}
}

func TestTerminalBrowserGetsAPaneWhenNoBrowserIsOpenHereOrTheListFails(t *testing.T) {
	for name, ls := range map[string]func() ([]byte, error){
		"none here":  func() ([]byte, error) { return []byte(`{"browsers":[{"key":"9-1","inCurrentTab":false}]}`), nil },
		"ls fails":   func() ([]byte, error) { return nil, os.ErrInvalid },
		"unreadable": func() ([]byte, error) { return []byte("not json"), nil },
		"empty":      func() ([]byte, error) { return []byte(`{"browsers":[]}`), nil },
	} {
		r := newOpenRig(t, true)
		if err := config.Update(r.m.cfgPath(), func(f *config.File) { f.Open.URLs = "terminal-browser" }); err != nil {
			t.Fatal(err)
		}
		r.m.opn.tbRun = func(bin string, args ...string) ([]byte, error) {
			if args[0] == "ls" {
				return ls()
			}
			t.Errorf("%s: terminal-browser %q was run", name, args)
			return nil, nil
		}
		r.say(t, "see https://example.com/guide for more", "example.com")
		r.m.openAtCursor(openAny)
		sp := r.splits()
		if len(sp) != 1 || sp[0][len(sp[0])-2] != "open" {
			t.Errorf("%s: tmux %q, want a pane running terminal-browser open", name, r.tmux)
		}
	}
}

func TestAWrappedLinkInACodeBlockOpensWhole(t *testing.T) {
	r := newOpenRig(t, true)
	r.m.Resize(44, 30)
	long := "https://example.com/a/very/long/path/that/keeps/going/and/going/docs/setup"
	r.say(t, "run it:\n\n```sh\ncurl -s "+long+"\n```\n", "docs/setup")
	cmd := r.m.openAtCursor(openAny)
	if cmd == nil {
		t.Fatalf("nothing happened:\n%s", screen(r.m))
	}
	if msg := cmd(); msg != nil {
		r.m.Update(msg)
	}
	if !reflect.DeepEqual(r.urls, []string{long}) {
		t.Fatalf("urls %q, want the whole link:\n%s", r.urls, screen(r.m))
	}
}
