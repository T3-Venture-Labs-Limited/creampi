package packages

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// Op is one of Pi's package commands.
type Op struct {
	Verb   string // install, update, remove
	Source string // empty for update-all
	All    bool   // update every installed package, never Pi itself
	Local  bool   // -l: project settings instead of user settings
	// Self is Pi's own update (`pi update --self`). It is only ever built by `/update pi`, after the user's
	// confirmation: every other package command leaves Pi alone.
	Self bool
	// Prog and Raw make the op a plain command that is not Pi's: `git -C <folder> pull --ff-only` for a skill that
	// lives in a git checkout. Verb is "git" then, and Start runs Prog with Raw as its arguments.
	Prog string
	Raw  []string
}

// Args is the pi command line for the op. Update-all is `update --extensions`:
// a bare `pi update` would update Pi itself.
func (o Op) Args() ([]string, error) {
	var a []string
	switch o.Verb {
	case "git":
		if o.Prog == "" || len(o.Raw) == 0 {
			return nil, errors.New("a command is needed")
		}
		return o.Raw, nil
	case "install", "remove":
		if strings.TrimSpace(o.Source) == "" {
			return nil, errors.New("a package source is needed")
		}
		a = []string{o.Verb, o.Source}
	case "update":
		if o.Self {
			return []string{"update", "--self"}, nil
		}
		if o.All {
			a = []string{"update", "--extensions"}
		} else {
			if strings.TrimSpace(o.Source) == "" {
				return nil, errors.New("a package source is needed")
			}
			a = []string{"update", o.Source}
		}
	default:
		return nil, fmt.Errorf("unknown package command %q", o.Verb)
	}
	if o.Local && (o.Verb == "install" || o.Verb == "remove") {
		a = append(a, "-l")
	}
	return a, nil
}

// Label is the command as shown in the log pane.
func (o Op) Label() string {
	a, err := o.Args()
	if err != nil {
		return o.Verb
	}
	if o.Verb == "git" {
		return o.Prog + " " + strings.Join(a, " ")
	}
	return "pi " + strings.Join(a, " ")
}

// Run is a running package command whose output arrives line by line.
type Run struct {
	Op     Op
	Lines  chan string // closed when the process has ended
	cancel context.CancelFunc
	mu     sync.Mutex
	err    error
	done   bool
}

// Start launches pi in its own process. Output of both streams is read into
// Lines; the caller drains it and then calls Result.
func Start(bin string, env []string, dir string, op Op) (*Run, error) {
	args, err := op.Args()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := exec.CommandContext(ctx, bin, args...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c.Env = env
	c.Dir = dir
	pr, pw := io.Pipe()
	c.Stdout, c.Stderr = pw, pw
	r := &Run{Op: op, Lines: make(chan string, 256), cancel: cancel}
	if err := c.Start(); err != nil {
		cancel()
		return nil, err
	}
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			r.Lines <- sc.Text()
		}
		close(r.Lines)
	}()
	go func() {
		err := c.Wait()
		r.mu.Lock()
		r.err, r.done = err, true // the outcome is set before Lines closes
		r.mu.Unlock()
		_ = pw.Close()
	}()
	return r, nil
}

// Stop ends the process.
func (r *Run) Stop() { r.cancel() }

// Result is the process outcome once Lines has been closed.
func (r *Run) Result() (done bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done, r.err
}
