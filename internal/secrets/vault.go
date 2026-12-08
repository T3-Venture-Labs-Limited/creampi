package secrets

import (
	"os"
	"sort"
	"sync"
	"time"
)

// Vault is one profile's secrets file as creampi holds it: the current variables, the redactor for
// their values, and the file's modification time, so a change made in an editor is noticed. It is safe
// for concurrent use.
type Vault struct {
	Path string

	mu    sync.Mutex
	set   Set
	red   *Redactor
	mtime time.Time
	size  int64
	seen  map[string]bool // every name this vault has ever held, so a removed one can be restored
}

// NewVault reads the file at path; a missing file is an empty vault.
func NewVault(path string) *Vault {
	v := &Vault{Path: path, set: Set{}, seen: map[string]bool{}}
	_, _, _ = v.Reload()
	return v
}

// Reload re-reads the file. changed says whether the variables differ from before; warnings name the
// lines that were skipped. On an error the previous variables are kept.
func (v *Vault) Reload() (changed bool, warnings []Warning, err error) {
	set, warn, err := Load(v.Path)
	if err != nil {
		v.remember() // a file that cannot be read is not "changed" again every time it is looked at
		return false, nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	changed = !equal(v.set, set)
	v.set, v.red = set, NewRedactor(set)
	for name := range set {
		v.seen[name] = true
	}
	if st, serr := os.Stat(v.Path); serr == nil {
		v.mtime, v.size = st.ModTime(), st.Size()
	} else {
		v.mtime, v.size = time.Time{}, 0
	}
	return changed, warn, nil
}

// remember records the file's modification time and size without touching the variables.
func (v *Vault) remember() {
	st, err := os.Stat(v.Path)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		v.mtime, v.size = time.Time{}, 0
		return
	}
	v.mtime, v.size = st.ModTime(), st.Size()
}

// Scrub hides the current secret values in s. It is a method value that follows the vault, so a secret added
// later is hidden too (a redactor taken once would not know it).
func (v *Vault) Scrub(s string) string { return v.Redactor().Text(s) }

// ScrubReport hides every value of the current secrets of 4 characters or more, whatever the variable's name: the
// bug-report block uses it, because that text is pasted where anyone can read it.
func (v *Vault) ScrubReport(s string) string {
	return NewReportRedactor(v.Set()).Text(s)
}

// Touched reports whether the file's modification time or size differs from the last read, which is
// cheap enough to ask every couple of seconds.
func (v *Vault) Touched() bool {
	st, err := os.Stat(v.Path)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		return !v.mtime.IsZero() // it was there and is gone
	}
	return !st.ModTime().Equal(v.mtime) || st.Size() != v.size
}

// Set is a copy of the current variables.
func (v *Vault) Set() Set {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(Set, len(v.set))
	for k, x := range v.set {
		out[k] = x
	}
	return out
}

// Redactor hides the current secret values.
func (v *Vault) Redactor() *Redactor {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.red
}

// Has reports whether the vault holds a non-empty value for name.
func (v *Vault) Has(name string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.set[name] != ""
}

// Put saves one variable (see Put) and reloads.
func (v *Vault) Put(name, value string) error {
	if err := Put(v.Path, name, value); err != nil {
		return err
	}
	_, _, err := v.Reload()
	return err
}

// Environ lays the current variables over env.
func (v *Vault) Environ(env []string) []string { return Overlay(env, v.Set()) }

func equal(a, b Set) bool {
	if len(a) != len(b) {
		return false
	}
	for k, x := range a {
		if y, ok := b[k]; !ok || x != y {
			return false
		}
	}
	return true
}

// Seen lists every variable name the vault has held since creampi started, sorted.
func (v *Vault) Seen() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]string, 0, len(v.seen))
	for n := range v.seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
