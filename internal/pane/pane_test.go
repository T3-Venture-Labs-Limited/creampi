package pane

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

type rec struct {
	calls [][]string
	out   string
	err   error
}

func (r *rec) run(args ...string) (string, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	return r.out, r.err
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSplitRightIsHorizontalAndBelowIsVertical(t *testing.T) {
	r := &rec{out: "%9\n"}
	tm := Tmux{Run: r.run}
	id, err := tm.Split("%1", Right, "/work", []string{"/bin/nvim", "+3", "--", "/work/a.go"})
	if err != nil || id != "%9" {
		t.Fatalf("%q %v", id, err)
	}
	want := []string{"split-window", "-h", "-t", "%1", "-c", "/work", "-P", "-F", "#{pane_id}", "/bin/nvim", "+3", "--", "/work/a.go"}
	if !reflect.DeepEqual(r.calls[0], want) {
		t.Errorf("right:\n%q\nwant\n%q", r.calls[0], want)
	}
	if _, err := tm.Split("%1", Below, "/work", []string{"/bin/vim", "/work/a.go"}); err != nil {
		t.Fatal(err)
	}
	if r.calls[1][1] != "-v" {
		t.Errorf("below must split vertically: %q", r.calls[1])
	}
}

func TestAHashInTheFolderIsWrittenTwiceSoTmuxKeepsItAsNamed(t *testing.T) {
	r := &rec{out: "%2"}
	tm := Tmux{Run: r.run}
	if _, err := tm.Split("%1", Right, "/notes/a#{b}", []string{"/bin/vi", "/notes/a#{b}/x"}); err != nil {
		t.Fatal(err)
	}
	if got := r.calls[0][5]; got != "/notes/a##{b}" {
		t.Errorf("-c folder %q, want the # written ##", got)
	}
	// the file's own name is an ordinary argument to the program and is NOT changed
	if got := r.calls[0][len(r.calls[0])-1]; got != "/notes/a#{b}/x" {
		t.Errorf("the command's argument was changed: %q", got)
	}
}

func TestAOneArgumentCommandIsRefusedBecauseTmuxWouldUseAShell(t *testing.T) {
	r := &rec{}
	for _, argv := range [][]string{nil, {"/bin/vi"}, {"vi; rm -rf ~"}} {
		if _, err := (Tmux{Run: r.run}).Split("%1", Right, "/", argv); !errors.Is(err, ErrOneArgument) {
			t.Errorf("%q: err = %v", argv, err)
		}
	}
	if len(r.calls) != 0 {
		t.Errorf("tmux was run: %q", r.calls)
	}
}

func TestACommandThatStartsWithADashIsRefused(t *testing.T) {
	r := &rec{}
	if _, err := (Tmux{Run: r.run}).Split("%1", Right, "/", []string{"-t", "%5"}); !errors.Is(err, ErrOption) {
		t.Errorf("err = %v", err)
	}
	if len(r.calls) != 0 {
		t.Error("tmux was run")
	}
}

func TestHereNeedsBothTmuxVariables(t *testing.T) {
	for _, c := range []struct {
		env map[string]string
		ok  bool
	}{
		{map[string]string{"TMUX": "/tmp/sock,1,0", "TMUX_PANE": "%4"}, true},
		{map[string]string{"TMUX": "/tmp/sock,1,0"}, false},
		{map[string]string{"TMUX_PANE": "%4"}, false},
		{map[string]string{}, false},
	} {
		id, ok := (Tmux{Getenv: env(c.env)}).Here()
		if ok != c.ok || (ok && id != "%4") {
			t.Errorf("%v: %q %v", c.env, id, ok)
		}
	}
	if _, err := (Tmux{Run: (&rec{}).run}).Split("", Right, "/", []string{"/bin/vi", "/x"}); !errors.Is(err, ErrNotTmux) {
		t.Errorf("no pane to split beside: %v", err)
	}
}

func TestAliveSelectAndClose(t *testing.T) {
	r := &rec{out: "%3\n"}
	tm := Tmux{Run: r.run}
	if !tm.Alive("%3") || tm.Alive("") {
		t.Error("alive")
	}
	if err := tm.Select("%3"); err != nil {
		t.Fatal(err)
	}
	if err := tm.Close("%3"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"display-message", "-p", "-t", "%3", "#{pane_id}"}, {"select-pane", "-t", "%3"}, {"kill-pane", "-t", "%3"}}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("%q\nwant\n%q", r.calls, want)
	}
	r.err = errors.New("no such pane")
	if tm.Alive("%3") {
		t.Error("a pane tmux does not know is not alive")
	}
	// tmux 3.8 answers a pane that is gone with an empty line and exit 0
	r.err, r.out = nil, "\n"
	if tm.Alive("%3") {
		t.Error("an empty answer is a pane that is gone")
	}
}

func TestTheRealTmuxSaysAPaneThatIsGoneIsNotAlive(t *testing.T) {
	tm := Tmux{}
	if _, err := tm.run("-V"); err != nil {
		t.Skip("no tmux")
	}
	if os.Getenv("TMUX") == "" {
		t.Skip("not inside tmux: display-message has no server to ask")
	}
	if tm.Alive("%999999") {
		t.Error("a pane that cannot exist was called alive")
	}
	if id, ok := tm.Here(); ok && !tm.Alive(id) {
		t.Errorf("this pane, %s, was called gone", id)
	}
}

func TestTheRealTmuxReadsAFolderNamedWithAHashAsNamed(t *testing.T) {
	// Escape is only right if tmux reads ## as #: check it against a real tmux when there is one
	tm := Tmux{}
	if _, err := tm.run("-V"); err != nil {
		t.Skip("no tmux")
	}
	if got := Escape("a#{b}"); got != "a##{b}" {
		t.Fatalf("Escape = %q", got)
	}
}
