package packages

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Status is what is known about whether a package has a newer version.
type Status struct {
	Kind   string // npm, pinned (npm:name@version: Pi leaves it alone), other (git or a folder)
	Latest string // the newest version the registry reports; empty when not known
	Newer  bool   // Latest is newer than the installed version
	Err    string // why the check could not be made; empty when it was
}

// Checked reports whether the registry answered for this package.
func (s Status) Checked() bool { return s.Kind == "npm" && s.Err == "" && s.Latest != "" }

// UpdateOptions are how CheckUpdates asks. The zero value is usable: `npm`, four at a
// time, 15 seconds each, no cache.
type UpdateOptions struct {
	NPM       []string      // the npm command and its leading arguments; empty means ["npm"]
	CacheFile string        // where answers are remembered between runs; empty means no cache
	TTL       time.Duration // how long an answer is trusted
	Force     bool          // ask again whatever the cache says
	Parallel  int           // at most this many npm processes at once
	Timeout   time.Duration // for each one
	Now       func() time.Time
}

// DefaultTTL is how long a registry answer is reused: the window creampi checks no more
// often than.
const DefaultTTL = 6 * time.Hour

// NPMName reads the registry name out of a package source such as
// "npm:@scope/name" or "npm:name@1.2.3". pinned is true when a version is given, because
// Pi does not update a package installed at a fixed version. ok is false for any other
// kind of source (git, a folder).
func NPMName(source string) (name string, pinned, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(source), "npm:")
	if !found || rest == "" {
		return "", false, false
	}
	// the version follows the last "@" that is not the scope's leading one
	if i := strings.LastIndex(rest, "@"); i > 0 {
		return rest[:i], true, true
	}
	return rest, false, true
}

type cacheEntry struct {
	Latest string    `json:"latest"`
	At     time.Time `json:"at"`
}

func readCache(path string) map[string]cacheEntry {
	out := map[string]cacheEntry{}
	if path == "" {
		return out
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func writeCache(path string, c map[string]cacheEntry) {
	if path == "" {
		return
	}
	b, err := json.Marshal(c)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".updates-*.tmp")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Chmod(tmp.Name(), 0o600) != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// CheckUpdates asks the npm registry for the newest version of each npm package and
// compares it with the installed one. It only reads: `npm view <name> version`. Answers
// younger than the TTL come from the cache, so a window opened twice makes no second
// round of requests. The result is keyed by package identity. A package from git or a
// folder, and one installed at a fixed version, is not asked about. A failed question
// leaves the installed version in place and says why in Status.Err.
func CheckUpdates(ctx context.Context, pkgs []Pkg, o UpdateOptions) map[string]Status {
	if len(o.NPM) == 0 {
		o.NPM = []string{"npm"}
	}
	if o.Parallel < 1 {
		o.Parallel = 4
	}
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	cache := readCache(o.CacheFile)
	out := map[string]Status{}

	type job struct{ identity, name, installed string }
	var jobs []job
	latest := map[string]string{} // registry name -> newest version, from the cache or the registry
	failed := map[string]string{}
	for _, p := range pkgs {
		name, pinned, ok := NPMName(p.Source)
		switch {
		case !ok:
			out[p.Identity] = Status{Kind: "other"}
			continue
		case pinned:
			out[p.Identity] = Status{Kind: "pinned"}
			continue
		}
		if e, hit := cache[name]; hit && !o.Force && o.Now().Sub(e.At) < o.TTL && e.Latest != "" {
			latest[name] = e.Latest
		} else if _, queued := latest[name]; !queued {
			latest[name] = "" // asked once even when two entries name it
			jobs = append(jobs, job{p.Identity, name, p.Version})
		}
	}

	// Workers only ask; this goroutine alone writes the maps.
	type answer struct {
		name, version string
		err           error
	}
	answers := make(chan answer, len(jobs))
	sem := make(chan struct{}, o.Parallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(name string) {
			defer wg.Done()
			defer func() { <-sem }()
			v, err := npmLatest(ctx, o, name)
			answers <- answer{name: name, version: v, err: err}
		}(j.name)
	}
	wg.Wait()
	close(answers)
	for a := range answers {
		if a.err != nil {
			failed[a.name] = a.err.Error()
			continue
		}
		latest[a.name] = a.version
		cache[a.name] = cacheEntry{Latest: a.version, At: o.Now()}
	}
	if len(jobs) > 0 {
		writeCache(o.CacheFile, cache)
	}

	for _, p := range pkgs {
		name, pinned, ok := NPMName(p.Source)
		if !ok || pinned {
			continue
		}
		st := Status{Kind: "npm", Latest: latest[name]}
		if msg, bad := failed[name]; bad {
			st.Err = msg
		}
		if st.Latest != "" && p.Version != "" {
			st.Newer = Newer(st.Latest, p.Version)
		}
		out[p.Identity] = st
	}
	return out
}

// Count is how many packages in a result have a newer version.
func Count(res map[string]Status) int {
	n := 0
	for _, s := range res {
		if s.Newer {
			n++
		}
	}
	return n
}

func npmLatest(ctx context.Context, o UpdateOptions, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	args := append(append([]string(nil), o.NPM[1:]...), "view", name, "version")
	// o.NPM is the user's own npmCommand setting; name comes from their package list.
	cmd := exec.CommandContext(ctx, o.NPM[0], args...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	// Cancelling kills npm itself, but a process it started can keep the output pipe open
	// and hold Output() back; WaitDelay closes the pipe shortly after the deadline instead.
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", errors.New("the registry did not answer in time")
	case errors.Is(err, exec.ErrNotFound):
		return "", errors.New(o.NPM[0] + " was not found")
	case err != nil:
		return "", errors.New("npm view failed")
	}
	v := strings.TrimSpace(string(out))
	if v == "" || strings.ContainsAny(v, " \t\n") {
		return "", errors.New("npm view gave no version")
	}
	return v, nil
}

// Newer reports whether version a is newer than b by semantic-version ordering: numbers
// compared as numbers, and a prerelease (1.2.0-rc.1) older than its release (1.2.0).
// Build metadata (+abc) is ignored. A version that does not parse is never newer.
func Newer(a, b string) bool {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa.num[i] != pb.num[i] {
			return pa.num[i] > pb.num[i]
		}
	}
	switch {
	case pa.pre == "" && pb.pre == "":
		return false
	case pa.pre == "":
		return true // a release is newer than its prerelease
	case pb.pre == "":
		return false
	}
	return comparePre(pa.pre, pb.pre) > 0
}

type version struct {
	num [3]uint64
	pre string
}

func parseVersion(s string) (version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var v version
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s, v.pre = s[:i], s[i+1:]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return v, false
		}
		v.num[i] = n
	}
	return v, true
}

// comparePre orders two prerelease strings by the semver rules: identifiers one by one,
// numbers as numbers and below words, a longer list above a shorter equal start.
func comparePre(a, b string) int {
	ia, ib := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		na, ea := strconv.ParseUint(ia[i], 10, 64)
		nb, eb := strconv.ParseUint(ib[i], 10, 64)
		switch {
		case ea == nil && eb == nil:
			if na != nb {
				if na > nb {
					return 1
				}
				return -1
			}
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		default:
			if c := strings.Compare(ia[i], ib[i]); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(ia) > len(ib):
		return 1
	case len(ia) < len(ib):
		return -1
	}
	return 0
}
