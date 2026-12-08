// Package pane opens things in a tmux pane beside creampi's own: an editor on a file, a browser on a
// page. It is the one place that builds tmux commands, so the rules that keep a name the agent chose
// from becoming a command are kept here and tested here.
//
// The rules: tmux always gets the command to run as two or more arguments, which it runs directly with
// no shell (a single argument would go through one); the folder given with -c is a tmux format, so every
// "#" in it is written "##" to keep it as named; and a command that starts with "-" is refused, so it can
// not be read as one of tmux's options.
package pane

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Side is where a new pane goes.
type Side int

const (
	Right Side = iota // beside the pane
	Below             // under the pane
)

// Errors a caller can tell apart.
var (
	ErrNotTmux     = errors.New("not running in tmux")
	ErrOneArgument = errors.New("a command of one word would go through a shell: pass two or more arguments")
	ErrOption      = errors.New("the command starts with a dash and could be read as an option")
)

// Tmux runs tmux. The zero value uses the process environment and the tmux program; tests set the fields.
type Tmux struct {
	Getenv func(string) string
	Run    func(args ...string) (string, error)
}

func (t Tmux) env(k string) string {
	if t.Getenv != nil {
		return t.Getenv(k)
	}
	return os.Getenv(k)
}

func (t Tmux) run(args ...string) (string, error) {
	if t.Run != nil {
		return t.Run(args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "tmux", args...).Output() // fixed program, arguments built in this package
	return string(b), err
}

// RunArgs runs tmux with the given arguments, for callers that need a command this package has no name for.
func (t Tmux) RunArgs(args ...string) (string, error) { return t.run(args...) }

// Here is the id of the pane creampi runs in, when it runs in tmux.
func (t Tmux) Here() (string, bool) {
	if t.env("TMUX") == "" || t.env("TMUX_PANE") == "" {
		return "", false
	}
	return t.env("TMUX_PANE"), true
}

// Escape writes a folder name for tmux's -c, which reads it as a format where "#" starts a variable.
func Escape(dir string) string { return strings.ReplaceAll(dir, "#", "##") }

// Split opens a pane beside the pane beside, in dir, running argv, and returns its id. The keyboard
// goes to the new pane. argv must be two or more words, the first of them not starting with "-".
func (t Tmux) Split(beside string, side Side, dir string, argv []string) (string, error) {
	if len(argv) < 2 {
		return "", ErrOneArgument
	}
	if strings.HasPrefix(argv[0], "-") {
		return "", ErrOption
	}
	if beside == "" {
		return "", ErrNotTmux
	}
	flag := "-h"
	if side == Below {
		flag = "-v"
	}
	args := []string{"split-window", flag, "-t", beside, "-c", Escape(dir), "-P", "-F", "#{pane_id}"}
	out, err := t.run(append(args, argv...)...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Alive says whether pane id still exists.
func (t Tmux) Alive(id string) bool {
	if id == "" {
		return false
	}
	// tmux 3.8 prints an empty line and exits 0 for a pane that is gone, so the answer must be the pane's own id
	out, err := t.run("display-message", "-p", "-t", id, "#{pane_id}")
	return err == nil && strings.TrimSpace(out) == id
}

// Select gives the keyboard to pane id.
func (t Tmux) Select(id string) error {
	_, err := t.run("select-pane", "-t", id)
	return err
}

// Close ends pane id.
func (t Tmux) Close(id string) error {
	_, err := t.run("kill-pane", "-t", id)
	return err
}
