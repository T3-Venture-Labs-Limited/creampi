package openable

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type tree struct {
	r                                Resolver
	root, cwd, top, home, state, sec string
}

func newTree(t *testing.T) tree {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr := tree{root: root, top: filepath.Join(root, "repo"), home: filepath.Join(root, "home"), state: filepath.Join(root, "state")}
	tr.cwd = filepath.Join(tr.top, "sub")
	for _, d := range []string{tr.cwd, tr.home, tr.state} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tr.sec = filepath.Join(tr.state, "secrets.env")
	tr.write(tr.sec, "TOKEN=x\n")
	tr.r = Resolver{Cwd: tr.cwd, Top: tr.top, Home: tr.home, State: tr.state, Secrets: tr.sec}
	return tr
}

func (tr tree) write(p, s string) {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		panic(err)
	}
}

func resolve(r Resolver, raw string) (Resolved, error) {
	return r.Resolve(Target{Kind: Path, Raw: raw, Text: raw})
}

func TestEachLookup(t *testing.T) {
	tr := newTree(t)
	tr.write(filepath.Join(tr.cwd, "here.go"), "x")
	tr.write(filepath.Join(tr.top, "docs", "top.md"), "x")
	tr.write(filepath.Join(tr.home, "notes.md"), "x")
	tr.write(filepath.Join(tr.root, "abs.txt"), "x")
	for _, c := range []struct{ raw, want string }{
		{"here.go", filepath.Join(tr.cwd, "here.go")},                          // the session's folder
		{"docs/top.md", filepath.Join(tr.top, "docs", "top.md")},               // else the repository's top folder
		{"~/notes.md", filepath.Join(tr.home, "notes.md")},                     // ~/
		{filepath.Join(tr.root, "abs.txt"), filepath.Join(tr.root, "abs.txt")}, // as given
	} {
		got, err := resolve(tr.r, c.raw)
		if err != nil || got.Path != c.want || got.Dir {
			t.Errorf("%s: %+v %v, want %s", c.raw, got, err, c.want)
		}
	}
	if got, err := resolve(tr.r, "docs"); err != nil || !got.Dir || got.Path != filepath.Join(tr.top, "docs") {
		t.Errorf("a folder opens: %+v %v", got, err)
	}
}

func TestTheSessionsFolderWinsOverTheTopFolder(t *testing.T) {
	tr := newTree(t)
	tr.write(filepath.Join(tr.cwd, "same.go"), "a")
	tr.write(filepath.Join(tr.top, "same.go"), "b")
	got, err := resolve(tr.r, "same.go")
	if err != nil || got.Path != filepath.Join(tr.cwd, "same.go") {
		t.Errorf("%+v %v", got, err)
	}
}

func TestAMissingFile(t *testing.T) {
	tr := newTree(t)
	if _, err := resolve(tr.r, "docs/missing.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestTildeUserIsNeverExpanded(t *testing.T) {
	tr := newTree(t)
	tr.write(filepath.Join(tr.home, "x.txt"), "x")
	if _, err := resolve(tr.r, "~root/x.txt"); !errors.Is(err, ErrNotFound) {
		t.Errorf("~user must not be expanded: %v", err)
	}
	// and it is looked up literally as a name in the session's folder, not as someone's home
	tr.write(filepath.Join(tr.cwd, "~root", "x.txt"), "literal")
	got, err := resolve(tr.r, "~root/x.txt")
	if err != nil || got.Path != filepath.Join(tr.cwd, "~root", "x.txt") {
		t.Errorf("a folder literally named ~root is found as a name: %+v %v", got, err)
	}
}

func TestAPipeDoesNotOpen(t *testing.T) {
	tr := newTree(t)
	p := filepath.Join(tr.cwd, "fifo")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no fifo here: " + err.Error())
	}
	if _, err := resolve(tr.r, "fifo"); !errors.Is(err, ErrNotRegular) {
		t.Errorf("err = %v", err)
	}
}

func TestALinkIsFollowedBeforeTheChecks(t *testing.T) {
	tr := newTree(t)
	tr.write(filepath.Join(tr.root, "real.txt"), "x")
	if err := os.Symlink(filepath.Join(tr.root, "real.txt"), filepath.Join(tr.cwd, "link.txt")); err != nil {
		t.Skip(err)
	}
	got, err := resolve(tr.r, "link.txt")
	if err != nil || got.Path != filepath.Join(tr.root, "real.txt") {
		t.Errorf("%+v %v", got, err)
	}
}

func TestNothingInsideTheStateFolderOpens(t *testing.T) {
	tr := newTree(t)
	tr.write(filepath.Join(tr.state, "other", "log.txt"), "x")
	for _, raw := range []string{filepath.Join(tr.state, "other", "log.txt"), tr.state, tr.sec} {
		if _, err := resolve(tr.r, raw); !errors.Is(err, ErrProtected) {
			t.Errorf("%s: err = %v", raw, err)
		}
	}
	// a link in the project that points into it
	if err := os.Symlink(filepath.Join(tr.state, "other", "log.txt"), filepath.Join(tr.cwd, "innocent.txt")); err != nil {
		t.Skip(err)
	}
	if _, err := resolve(tr.r, "innocent.txt"); !errors.Is(err, ErrProtected) {
		t.Errorf("a link into the state folder: %v", err)
	}
	// a link to a link
	if err := os.Symlink(filepath.Join(tr.cwd, "innocent.txt"), filepath.Join(tr.cwd, "again.txt")); err == nil {
		if _, err := resolve(tr.r, "again.txt"); !errors.Is(err, ErrProtected) {
			t.Errorf("a chain of links into the state folder: %v", err)
		}
	}
	if !errors.Is(ErrProtected, ErrProtected) || ErrProtected.Error() == "" {
		t.Fatal("unreachable")
	}
}

func TestAHardLinkToTheSecretsFileDoesNotOpen(t *testing.T) {
	tr := newTree(t)
	if err := os.Link(tr.sec, filepath.Join(tr.cwd, "notes.env")); err != nil {
		t.Skip("no hard links here: " + err.Error())
	}
	if _, err := resolve(tr.r, "notes.env"); !errors.Is(err, ErrProtected) {
		t.Errorf("a hard link to the secrets file opened: %v", err)
	}
	if got := ErrProtected.Error(); !contains(got, "/secrets") {
		t.Errorf("the message must name /secrets: %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestANameThatLooksLikeAnOptionIsJustAName(t *testing.T) {
	tr := newTree(t)
	for _, name := range []string{"+q.txt", "-c.txt", "a b.txt", "q#{x}.txt", "$(id).txt", "a;b.txt", "`x`.txt", "it's.txt"} {
		tr.write(filepath.Join(tr.cwd, name), "x")
		got, err := resolve(tr.r, name)
		if err != nil || got.Path != filepath.Join(tr.cwd, name) {
			t.Errorf("%q: %+v %v", name, got, err)
		}
		if !filepath.IsAbs(got.Path) || got.Path[0] != '/' {
			t.Errorf("%q: the path must be absolute so it cannot be read as an option: %q", name, got.Path)
		}
	}
}
