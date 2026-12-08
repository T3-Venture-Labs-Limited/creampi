// Package worktree reads a repository's git worktrees and decides whether a
// session may move into one (design W4). Every git call has a timeout and runs
// off the UI goroutine.
package worktree

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Timeout bounds each git call; Parallel bounds how many run at once.
const (
	Timeout  = 3 * time.Second
	Parallel = 4
)

// Worktree is one entry of `git worktree list --porcelain`.
type Worktree struct {
	Path     string
	Head     string // commit hash
	Branch   string // short name; empty when detached
	Detached bool
	Bare     bool
	Main     bool // the first entry: the main worktree
	Locked   bool
	Prunable bool
}

// ParsePorcelain reads the output of `git worktree list --porcelain`. Entries
// are blocks separated by blank lines; the first is the main worktree.
func ParsePorcelain(r io.Reader) []Worktree {
	var out []Worktree
	var cur *Worktree
	flush := func() {
		if cur != nil && cur.Path != "" {
			out = append(out, *cur)
		}
		cur = nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			flush()
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		if key == "worktree" {
			flush()
			cur = &Worktree{Path: val}
			continue
		}
		if cur == nil {
			continue
		}
		switch key {
		case "HEAD":
			cur.Head = val
		case "branch":
			cur.Branch = strings.TrimPrefix(val, "refs/heads/")
		case "detached":
			cur.Detached = true
		case "bare":
			cur.Bare = true
		case "locked":
			cur.Locked = true
		case "prunable":
			cur.Prunable = true
		}
	}
	flush()
	if len(out) > 0 {
		out[0].Main = true
	}
	return out
}

// Status is what git says about one worktree.
type Status struct {
	Changed int // modified, staged, unmerged and untracked files
	// OnlySettings is true when the only change is an untracked .pi/settings.json
	// (creampi copies it into new worktrees, so it does not count as dirt).
	OnlySettings bool
	Untracked    []string // untracked entries as git printed them (a new folder is one entry)
	Ahead        int
	Behind       int
	Upstream     string
	LastCommit   time.Time
	Err          string
}

var abRe = regexp.MustCompile(`^# branch\.ab \+(\d+) -(\d+)`)

// ParseStatus reads `git status --porcelain=v2 -b`.
func ParseStatus(r io.Reader) Status {
	var st Status
	var untracked []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			if m := abRe.FindStringSubmatch(line); m != nil {
				st.Ahead, _ = strconv.Atoi(m[1])
				st.Behind, _ = strconv.Atoi(m[2])
			}
		case strings.HasPrefix(line, "1 "), strings.HasPrefix(line, "2 "), strings.HasPrefix(line, "u "):
			st.Changed++
		case strings.HasPrefix(line, "? "):
			path := strings.Trim(strings.TrimPrefix(line, "? "), `"`)
			if path == ".worktrees/" || strings.HasPrefix(path, ".worktrees/") {
				continue // where creampi keeps linked worktrees: not the user's change
			}
			st.Changed++
			untracked = append(untracked, path)
		}
	}
	st.Untracked = untracked
	if st.Changed == 1 && len(untracked) == 1 && untracked[0] == ".pi/settings.json" {
		st.OnlySettings = true
	}
	return st
}

// Info is a worktree with its status.
type Info struct {
	Worktree
	Status
	Current bool
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return gitT(ctx, Timeout, dir, args...)
}

func gitT(ctx context.Context, to time.Duration, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.WaitDelay = 200 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("git %s timed out after %s", args[0], to)
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", args[0], firstLine(msg))
	}
	return out.Bytes(), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ErrNotRepo means the folder is not inside a git repository.
var ErrNotRepo = fmt.Errorf("not a git repository")

// Worktrees lists the repository's worktrees from dir.
func Worktrees(ctx context.Context, dir string) ([]Worktree, error) {
	out, err := git(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, ErrNotRepo
		}
		return nil, err
	}
	return ParsePorcelain(bytes.NewReader(out)), nil
}

// CurrentIndex finds the worktree that contains dir (the longest matching path).
func CurrentIndex(list []Worktree, dir string) int {
	best, bestLen := -1, -1
	d := canon(dir)
	for i, w := range list {
		p := canon(w.Path)
		if (d == p || strings.HasPrefix(d, p+string(filepath.Separator))) && len(p) > bestLen {
			best, bestLen = i, len(p)
		}
	}
	return best
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Gather lists the worktrees and their status, at most Parallel git processes
// at a time. A status that fails is recorded in that entry's Err and does not
// fail the others. dir marks the current worktree.
func Gather(ctx context.Context, dir string) ([]Info, error) {
	list, err := Worktrees(ctx, dir)
	if err != nil {
		return nil, err
	}
	cur := CurrentIndex(list, dir)
	infos := make([]Info, len(list))
	sem := make(chan struct{}, Parallel)
	var wg sync.WaitGroup
	for i := range list {
		infos[i] = Info{Worktree: list[i], Current: i == cur}
		if list[i].Bare || list[i].Prunable {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(in *Info) {
			defer wg.Done()
			defer func() { <-sem }()
			out, err := git(ctx, in.Path, "status", "--porcelain=v2", "-b", "--untracked-files=normal")
			if err != nil {
				in.Err = err.Error()
				return
			}
			in.Status = ParseStatus(bytes.NewReader(out))
			// git prints a new .pi folder as one entry: look inside it
			if in.Changed == 1 && len(in.Untracked) == 1 && in.Untracked[0] == ".pi/" {
				if ents, err := os.ReadDir(filepath.Join(in.Path, ".pi")); err == nil && len(ents) == 1 && ents[0].Name() == "settings.json" {
					in.OnlySettings = true
				}
			}
			if ct, err := git(ctx, in.Path, "log", "-1", "--format=%ct"); err == nil {
				if sec, perr := strconv.ParseInt(strings.TrimSpace(string(ct)), 10, 64); perr == nil && sec > 0 {
					in.LastCommit = time.Unix(sec, 0)
				}
			}
		}(&infos[i])
	}
	wg.Wait()
	return infos, nil
}

// CanMoveTo says whether Pi trusts target. A worktree inside <main>/.worktrees/
// inherits the repository's decision; any other folder needs its own saved
// decision (Pi cannot show its trust prompt over RPC).
func CanMoveTo(agentDir, main, target string) (ok bool, why string) {
	tr := pi.TrustFor(agentDir, target)
	if inside(filepath.Join(main, ".worktrees"), target) {
		tr = pi.TrustFor(agentDir, main)
	}
	switch {
	case tr.Explicit && tr.Trusted:
		return true, ""
	case tr.Explicit:
		return false, fmt.Sprintf("Pi does not trust %s: open plain `pi` in it and trust it first", target)
	}
	return false, fmt.Sprintf("Pi has no trust decision for %s: open plain `pi` in it and trust it first", target)
}

func inside(parent, child string) bool {
	p, c := canon(parent), canon(child)
	return c != p && strings.HasPrefix(c, p+string(filepath.Separator))
}

var nameRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// Sanitize makes a worktree name: lowercase letters, digits, '.', '_' and '-'.
// Runs of anything else become one '-', and leading or trailing '-' and '.'
// are removed.
func Sanitize(name string) string {
	s := nameRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
	s = strings.Trim(s, "-.")
	return s
}
