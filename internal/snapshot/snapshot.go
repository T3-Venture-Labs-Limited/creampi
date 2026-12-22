// Package snapshot finds out what a shell command changed.
//
// Pi's edit and write tools say what they changed; a command that runs sed, a script or a code generator does not. A
// Tracker keeps the state of the git repositories a session works in: which files differ from the last commit, and what
// those files held. Taken before a command and again after it, the two states give the changes as text, old and new.
//
// It only reads. Git runs with GIT_OPTIONAL_LOCKS=0, so it never takes the index lock from a command the agent runs, and
// what the files held stays in memory. A folder outside any git repository is not tracked.
package snapshot

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits. A repository over them is not tracked: a wrong or a late answer is worse than none.
const (
	maxFile    = 256 << 10 // a larger file is known to have changed, but its text is not kept
	maxDirty   = 1500      // changed and untracked files in one repository
	maxRepos   = 6         // repositories followed at once; the one used longest ago makes room
	maxChanges = 60        // files reported for one command
	gitTimeout = 4 * time.Second
	slowTake   = 2 * time.Second // a repository this slow twice in a row is dropped
)

// Change is one file a command changed.
type Change struct {
	Path     string // absolute
	Old, New string
	Created  bool
	Deleted  bool
	Opaque   bool // binary or too large: Old and New are empty
}

type entry struct {
	text    []byte
	missing bool
	opaque  bool
	mod     time.Time
	size    int64
}

func (e entry) same(o entry) bool {
	if e.missing || o.missing {
		return e.missing == o.missing
	}
	if e.opaque || o.opaque {
		return e.opaque == o.opaque && e.size == o.size && e.mod.Equal(o.mod)
	}
	return bytes.Equal(e.text, o.text)
}

type state struct {
	at    time.Time
	head  string
	files map[string]entry // by path in the repository: only what differs from head
}

type repo struct {
	state
	used int // for making room
	slow int
}

// Tracker follows the repositories of one session. Its work runs on one goroutine in the order it was asked for, so a
// state taken before a command is never overtaken by the one taken after it.
type Tracker struct {
	mu    sync.Mutex
	repos map[string]*repo
	off   map[string]bool // repositories given up on
	clock int

	once sync.Once
	jobs chan func()
}

// New makes a tracker that follows nothing yet.
func New() *Tracker {
	return &Tracker{repos: map[string]*repo{}, off: map[string]bool{}, jobs: make(chan func(), 256)}
}

// queue runs f after everything queued before it; the channel closes when it is done.
func (t *Tracker) queue(f func()) <-chan struct{} {
	t.once.Do(func() {
		go func() {
			for j := range t.jobs {
				j()
			}
		}()
	})
	done := make(chan struct{})
	t.jobs <- func() { defer close(done); f() }
	return done
}

// Watch takes the state of the repositories holding dirs, unless they are followed already.
func (t *Tracker) Watch(dirs ...string) <-chan struct{} {
	return t.queue(func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, r := range roots(dirs) {
			t.clock++
			if have := t.repos[r]; have != nil {
				have.used = t.clock
				continue
			}
			t.add(r)
		}
	})
}

// Refresh takes the state of every followed repository again and reports nothing: what changed until now was not a command's.
func (t *Tracker) Refresh() <-chan struct{} {
	return t.queue(func() { t.compare(nil, false) })
}

// Collect reports what changed since the last state, leaving out the paths in skip, and keeps the new state.
func (t *Tracker) Collect(skip []string) <-chan []Change {
	out := make(chan []Change, 1)
	t.queue(func() { out <- t.compare(skip, true) })
	return out
}

func (t *Tracker) add(root string) {
	if t.off[root] {
		return
	}
	if len(t.repos) >= maxRepos {
		oldest := ""
		for r, x := range t.repos {
			if oldest == "" || x.used < t.repos[oldest].used {
				oldest = r
			}
		}
		delete(t.repos, oldest)
	}
	st, ok := take(root, state{})
	if !ok {
		t.off[root] = true
		return
	}
	t.repos[root] = &repo{state: st, used: t.clock}
}

func (t *Tracker) compare(skip []string, report bool) []Change {
	t.mu.Lock()
	defer t.mu.Unlock()
	drop := map[string]bool{}
	for _, p := range skip {
		drop[real(p)] = true
	}
	var names []string
	for r := range t.repos {
		names = append(names, r)
	}
	sort.Strings(names)
	var out []Change
	for _, root := range names {
		rp := t.repos[root]
		began := time.Now()
		now, ok := take(root, rp.state)
		if time.Since(began) > slowTake {
			rp.slow++
		} else {
			rp.slow = 0
		}
		if !ok || rp.slow >= 2 {
			delete(t.repos, root)
			if _, err := os.Stat(root); err == nil { // it is there but cannot be followed
				t.off[root] = true
			}
			continue
		}
		if report {
			for _, c := range diff(root, rp.state, now, maxChanges-len(out)) {
				if !drop[real(c.Path)] {
					out = append(out, c)
				}
			}
		}
		rp.state = now
	}
	return out
}

// take reads a repository's state. Files that have the time and size they had in prev are not read again.
func take(root string, prev state) (state, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	at := time.Now()
	head, _ := git(ctx, root, "rev-parse", "--verify", "-q", "HEAD") // empty before the first commit
	raw, err := git(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--ignore-submodules=all")
	if err != nil {
		return state{}, false
	}
	st := state{at: at, head: strings.TrimSpace(string(head)), files: map[string]entry{}}
	recs := strings.Split(string(raw), "\x00")
	if len(recs) > maxDirty {
		return state{}, false
	}
	for _, rec := range recs {
		if len(rec) < 4 {
			continue
		}
		rel := rec[3:]
		st.files[rel] = read(filepath.Join(root, rel), prev.files[rel])
	}
	return st, true
}

func read(path string, prev entry) entry {
	info, err := os.Lstat(path)
	if err != nil {
		return entry{missing: true}
	}
	e := entry{mod: info.ModTime(), size: info.Size()}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		e.opaque = true
		return e
	}
	if !prev.missing && !prev.mod.IsZero() && prev.mod.Equal(e.mod) && prev.size == e.size {
		return prev
	}
	b, err := os.ReadFile(path)
	if err != nil || binary(b) {
		e.opaque = true
		return e
	}
	e.text = b
	return e
}

func binary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

// diff is what is not the same in two states of a repository, at most limit files.
func diff(root string, before, after state, limit int) []Change {
	seen := map[string]bool{}
	var names []string
	for _, m := range []map[string]entry{before.files, after.files} {
		for n := range m {
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	for _, n := range committedSince(root, before, after) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var out []Change
	for _, n := range names {
		if len(out) >= limit {
			break
		}
		b, dirtyBefore := before.files[n]
		a, dirtyAfter := after.files[n]
		if dirtyBefore && dirtyAfter && b.same(a) {
			continue
		}
		if !dirtyBefore { // it was as committed
			b = committed(root, before.head, n)
		}
		path := filepath.Join(root, n)
		if !dirtyAfter { // it is as committed now: a commit, or a change taken back
			a = read(path, entry{})
		}
		if b.same(a) || (b.missing && a.missing) {
			continue
		}
		c := Change{Path: path, Created: b.missing, Deleted: a.missing}
		if b.opaque || a.opaque {
			c.Opaque = true
		} else {
			c.Old, c.New = string(b.text), string(a.text)
		}
		out = append(out, c)
	}
	return out
}

// committedSince lists the files in the commits a command made: it changed them and committed them in one go, so they never
// showed as changed. Commits that are older than the first state came from elsewhere (a pull, another branch) and are not the
// command's work.
func committedSince(root string, before, after state) []string {
	if before.head == "" || after.head == "" || before.head == after.head {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	raw, err := git(ctx, root, "log", "--format=%ct", "--max-count=100", before.head+".."+after.head)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	for _, f := range strings.Fields(string(raw)) {
		if sec, err := strconv.ParseInt(f, 10, 64); err != nil || sec < before.at.Unix() {
			return nil
		}
	}
	names, err := git(ctx, root, "diff", "--name-only", "--no-renames", "-z", before.head, after.head)
	if err != nil {
		return nil
	}
	return strings.FieldsFunc(string(names), func(r rune) bool { return r == 0 })
}

func committed(root, head, name string) entry {
	if head == "" {
		return entry{missing: true}
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	b, err := git(ctx, root, "show", head+":"+name)
	switch {
	case err != nil:
		return entry{missing: true}
	case len(b) > maxFile || binary(b):
		return entry{opaque: true, size: int64(len(b))}
	}
	return entry{text: b, size: int64(len(b))}
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	return cmd.Output()
}

// ---- which repositories a command works in ----

// pathRe finds what looks like an absolute path or one under the home folder.
var pathRe = regexp.MustCompile(`(?:^|[\s"'=(:<>|;&])((?:~|\$HOME|/)[\w.@%+,/-]*)`)

// cdRe finds the folder of a `cd` or a `git -C`.
var cdRe = regexp.MustCompile(`(?:\bcd|\bgit\s+-C|\bpushd)\s+["']?([^\s"';&|)]+)`)

// Dirs lists the folders a command names, besides the one it runs in: where it changes to, and the paths written in it.
func Dirs(command, cwd, home string) []string {
	var out []string
	add := func(p string) {
		switch {
		case p == "~" || strings.HasPrefix(p, "~/"):
			p = home + p[1:]
		case strings.HasPrefix(p, "$HOME"):
			p = home + p[len("$HOME"):]
		case !filepath.IsAbs(p):
			p = filepath.Join(cwd, p)
		}
		if len(out) < 24 {
			out = append(out, filepath.Clean(p))
		}
	}
	for _, m := range cdRe.FindAllStringSubmatch(command, -1) {
		add(m[1])
	}
	for _, m := range pathRe.FindAllStringSubmatch(command, -1) {
		if len(m[1]) > 1 {
			add(m[1])
		}
	}
	return out
}

// roots are the repositories holding dirs, each once. A path that does not exist counts by its nearest folder that does.
func roots(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if r := root(d); r != "" && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

func root(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	for d := real(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// real resolves links in the part of a path that exists.
func real(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for d := p; ; d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(r, rest)
		}
		if d == filepath.Dir(d) {
			return p
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}
