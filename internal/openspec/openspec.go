// Package openspec reads OpenSpec state by running the openspec CLI. It never
// parses the repository's planning files itself, except tasks.md groups for
// the change dialog. Every call has a timeout, and a failed refresh keeps the
// last good data marked stale (design W3).
package openspec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Artifact is one planning artifact and its state: done, ready or blocked.
type Artifact struct {
	ID     string
	Status string
}

// Change is one active OpenSpec change.
type Change struct {
	Name       string
	Schema     string
	Status     string // from `list`: in-progress, complete, ...
	Done       int
	Total      int
	Complete   bool // every planning artifact is done
	Artifacts  []Artifact
	ChangeRoot string
	Err        string          // the status call for this change failed
	Raw        json.RawMessage // unparsed `status` output, for a debug view
}

// Blocked reports whether no artifact is ready and some are blocked.
func (c Change) Blocked() bool {
	ready, blocked := false, false
	for _, a := range c.Artifacts {
		switch a.Status {
		case "ready":
			ready = true
		case "blocked":
			blocked = true
		}
	}
	return blocked && !ready
}

// Snapshot is the result of one refresh.
type Snapshot struct {
	Dir     string    // the working folder this was read for
	RootAt  time.Time // when Root was last resolved by the CLI
	Root    string
	Changes []Change
	Taken   time.Time
	Stale   bool   // the last refresh failed; Changes are from an earlier one
	Err     string // why it failed
	Missing bool   // the openspec CLI is not installed (and a root exists)
	None    bool   // no OpenSpec root here: show nothing
}

// Shown reports whether the sidebar should show a section at all.
func (s *Snapshot) Shown() bool { return s != nil && !s.None && (s.Missing || s.Root != "") }

// Client runs the CLI. The zero value is not usable: use New.
type Client struct {
	Bin       string
	ContextTO time.Duration
	ListTO    time.Duration
	StatusTO  time.Duration
	Parallel  int
	GitBin    string
	RootTTL   time.Duration // how long a resolved root is reused for the same folder
}

// New returns a client with the design's timeouts: 5 s, 10 s, 10 s, 4 at once.
func New() *Client {
	return &Client{Bin: "openspec", ContextTO: 5 * time.Second, ListTO: 10 * time.Second,
		StatusTO: 10 * time.Second, Parallel: 4, GitBin: "git", RootTTL: 5 * time.Minute}
}

// ErrMissing is returned when the CLI cannot be started.
var ErrMissing = errors.New("openspec CLI not found")

// run executes the CLI in dir, killing the whole process group on timeout so a
// slow child never holds the pipe open. Output is returned even on exit 1,
// because the CLI prints its error as JSON.
func (c *Client) run(ctx context.Context, to time.Duration, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Bin, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 300 * time.Millisecond
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err != nil {
		var nf *exec.Error
		if errors.As(err, &nf) || errors.Is(err, os.ErrNotExist) {
			return nil, ErrMissing
		}
		if ctx.Err() != nil {
			return out.Bytes(), fmt.Errorf("openspec %s timed out after %s", args[0], to)
		}
		if out.Len() > 0 { // exit 1 with a JSON body: the body says why
			return out.Bytes(), nil
		}
		return nil, fmt.Errorf("openspec %s: %w", args[0], err)
	}
	return out.Bytes(), nil
}

type statusEntry struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type contextOut struct {
	Root *struct {
		Path string `json:"path"`
	} `json:"root"`
	Status []statusEntry `json:"status"`
}

type listOut struct {
	Changes []struct {
		Name           string `json:"name"`
		CompletedTasks int    `json:"completedTasks"`
		TotalTasks     int    `json:"totalTasks"`
		Status         string `json:"status"`
	} `json:"changes"`
	Root   *struct{ Path string } `json:"root"`
	Status []statusEntry          `json:"status"`
}

type statusOut struct {
	SchemaName string `json:"schemaName"`
	ChangeRoot string `json:"changeRoot"`
	IsComplete bool   `json:"isPlanningComplete"`
	Artifacts  []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"artifacts"`
	Status []statusEntry `json:"status"`
}

func firstError(s []statusEntry) string {
	for _, e := range s {
		if e.Severity == "error" || e.Severity == "" {
			return e.Message
		}
	}
	return ""
}

// hasRoot reports whether dir looks like an OpenSpec root: openspec/changes.
func hasRoot(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "openspec", "changes"))
	return err == nil && st.IsDir()
}

// FindRoot resolves the root as the CLI does, then falls back to dir and then
// the git top level. It returns "" when there is no root, and ErrMissing when
// the CLI is absent (the root may still be a fallback).
func (c *Client) FindRoot(ctx context.Context, dir string) (string, error) {
	out, err := c.run(ctx, c.ContextTO, dir, "context", "--json")
	if err == nil {
		var o contextOut
		if json.Unmarshal(out, &o) == nil && o.Root != nil && o.Root.Path != "" {
			return o.Root.Path, nil
		}
	}
	if hasRoot(dir) {
		return dir, err
	}
	gc, cancel := context.WithTimeout(ctx, c.ContextTO)
	defer cancel()
	g := exec.CommandContext(gc, c.GitBin, "-C", dir, "rev-parse", "--show-toplevel")
	if b, gerr := g.Output(); gerr == nil {
		top := strings.TrimSpace(string(b))
		if top != "" && hasRoot(top) {
			return top, err
		}
	}
	if errors.Is(err, ErrMissing) {
		return "", ErrMissing
	}
	return "", nil
}

// Refresh reads the current state for dir. prev, if given, supplies the last
// good data to keep (marked stale) when this refresh fails.
func (c *Client) Refresh(ctx context.Context, dir string, prev *Snapshot) *Snapshot {
	// The root cannot change while the folder stays the same, and each CLI
	// start costs over a second, so reuse a resolved root for RootTTL.
	var root string
	var err error
	rootAt := time.Now()
	if prev != nil && prev.Dir == dir && prev.Root != "" && !prev.Missing && time.Since(prev.RootAt) < c.RootTTL {
		root, rootAt = prev.Root, prev.RootAt
	} else {
		root, err = c.FindRoot(ctx, dir)
	}
	if errors.Is(err, ErrMissing) {
		if root == "" {
			return &Snapshot{None: true, Dir: dir, Taken: time.Now()}
		}
		return &Snapshot{Root: root, Dir: dir, RootAt: rootAt, Missing: true, Taken: time.Now(), Err: ErrMissing.Error()}
	}
	if root == "" {
		return &Snapshot{None: true, Dir: dir, Taken: time.Now()}
	}
	stale := func(msg string) *Snapshot {
		if prev != nil && prev.Root == root && len(prev.Changes) > 0 {
			s := *prev
			s.Stale, s.Err = true, msg
			return &s
		}
		return &Snapshot{Root: root, Dir: dir, RootAt: rootAt, Taken: time.Now(), Stale: false, Err: msg}
	}
	out, err := c.run(ctx, c.ListTO, root, "list", "--json")
	if err != nil {
		return stale(err.Error())
	}
	var lo listOut
	if err := json.Unmarshal(out, &lo); err != nil {
		return stale("openspec list: unreadable output")
	}
	if lo.Root == nil {
		if m := firstError(lo.Status); m != "" {
			return stale(m)
		}
		return &Snapshot{None: true, Dir: dir, Taken: time.Now()}
	}
	snap := &Snapshot{Root: root, Dir: dir, RootAt: rootAt, Taken: time.Now(), Changes: make([]Change, len(lo.Changes))}
	for i, ch := range lo.Changes {
		snap.Changes[i] = Change{Name: ch.Name, Status: ch.Status, Done: ch.CompletedTasks, Total: ch.TotalTasks}
	}
	par := max(c.Parallel, 1)
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	for i := range snap.Changes {
		wg.Add(1)
		sem <- struct{}{}
		go func(ch *Change) {
			defer wg.Done()
			defer func() { <-sem }()
			c.fillStatus(ctx, root, ch, prev)
		}(&snap.Changes[i])
	}
	wg.Wait()
	return snap
}

func (c *Client) fillStatus(ctx context.Context, root string, ch *Change, prev *Snapshot) {
	out, err := c.run(ctx, c.StatusTO, root, "status", "--change", ch.Name, "--json")
	var so statusOut
	if err == nil {
		if jerr := json.Unmarshal(out, &so); jerr != nil {
			err = errors.New("unreadable status output")
		} else if len(so.Artifacts) == 0 {
			if m := firstError(so.Status); m != "" {
				err = errors.New(m)
			}
		}
	}
	if err != nil {
		ch.Err = err.Error()
		if prev != nil { // keep what we knew about this change
			for _, p := range prev.Changes {
				if p.Name == ch.Name {
					ch.Schema, ch.Artifacts, ch.Complete, ch.ChangeRoot = p.Schema, p.Artifacts, p.Complete, p.ChangeRoot
				}
			}
		}
		return
	}
	ch.Schema, ch.Complete, ch.ChangeRoot = so.SchemaName, so.IsComplete, so.ChangeRoot
	ch.Raw = append(json.RawMessage(nil), out...)
	for _, a := range so.Artifacts {
		ch.Artifacts = append(ch.Artifacts, Artifact{a.ID, a.Status})
	}
}

// Group is one "## n. Title" section of tasks.md with its checkbox counts.
type Group struct {
	Title string
	Done  int
	Total int
}

var (
	groupRe = regexp.MustCompile(`^##\s+(.*\S)\s*$`)
	taskRe  = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]\s`)
)

// ParseGroups reads tasks.md text into groups. Tasks before the first heading
// go into a group with an empty title.
func ParseGroups(r io.Reader) []Group {
	var out []Group
	cur := -1
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := groupRe.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, "###") {
			out = append(out, Group{Title: m[1]})
			cur = len(out) - 1
			continue
		}
		if m := taskRe.FindStringSubmatch(line); m != nil {
			if cur < 0 {
				out = append(out, Group{})
				cur = 0
			}
			out[cur].Total++
			if m[1] != " " {
				out[cur].Done++
			}
		}
	}
	return out
}

// LoadGroups reads <changeRoot>/tasks.md. A missing file gives no groups.
func LoadGroups(changeRoot string) []Group {
	f, err := os.Open(filepath.Join(changeRoot, "tasks.md"))
	if err != nil {
		return nil
	}
	defer f.Close()
	return ParseGroups(f)
}
