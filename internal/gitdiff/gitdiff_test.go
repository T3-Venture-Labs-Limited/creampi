package gitdiff

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// repo is a throwaway repository on the branch "main" with one commit.
type repo struct {
	t   *testing.T
	dir string
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	r := &repo{t, dir}
	r.write("README.md", "one\ntwo\nthree\n")
	r.commit("first")
	return r
}

func (r *repo) write(name, content string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) commit(msg string) {
	r.t.Helper()
	git(r.t, r.dir, "add", "-A")
	git(r.t, r.dir, "commit", "-q", "-m", msg)
}

func names(fs []File) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Path)
	}
	return out
}

func (r *repo) files(scope Scope) []File {
	r.t.Helper()
	fs, err := Files(context.Background(), r.dir, scope)
	if err != nil {
		r.t.Fatal(err)
	}
	return fs
}

// featureBranch is the spec's scenario: two commits changing a.go and an unstaged change to b.go.
func featureBranch(t *testing.T) *repo {
	r := newRepo(t)
	r.write("b.go", "package b\n")
	r.commit("add b on main")
	git(t, r.dir, "checkout", "-q", "-b", "feature")
	r.write("a.go", "package a\n\nfunc A() {}\n")
	r.commit("add a")
	r.write("a.go", "package a\n\nfunc A() {}\nfunc A2() {}\n")
	r.commit("extend a")
	r.write("b.go", "package b\n\nvar B = 1\n")
	return r
}

func TestFeatureBranchScopes(t *testing.T) {
	r := featureBranch(t)
	if got := names(r.files(All)); strings.Join(got, ",") != "a.go,b.go" {
		t.Errorf("All = %v, want a.go,b.go", got)
	}
	if got := names(r.files(Committed)); strings.Join(got, ",") != "a.go" {
		t.Errorf("Committed = %v, want a.go", got)
	}
	if got := names(r.files(Uncommitted)); strings.Join(got, ",") != "b.go" {
		t.Errorf("Uncommitted = %v, want b.go", got)
	}
	all := r.files(All)
	if all[0].Added != 4 || all[1].Added != 2 || all[1].Removed != 0 {
		t.Errorf("counts = %+v", all)
	}
	st, err := Stats(context.Background(), r.dir)
	if err != nil || st != (Stat{Added: 6, Removed: 0}) {
		t.Errorf("Stats = %+v, %v", st, err)
	}
}

func TestDefaultBranchUsesHEADOnItself(t *testing.T) {
	r := newRepo(t)
	if def := DefaultBranch(context.Background(), r.dir); def != "refs/heads/main" {
		t.Fatalf("DefaultBranch = %q", def)
	}
	r.write("README.md", "one\ntwo\nthree\nfour\n")
	r.commit("second")
	r.write("README.md", "one\ntwo\nthree\nfour\nfive\n")
	// the commit on main itself is not counted; only the uncommitted line is
	st, _ := Stats(context.Background(), r.dir)
	if st != (Stat{Added: 1}) {
		t.Errorf("Stats on main = %+v, want +1", st)
	}
	if got := r.files(Committed); len(got) != 0 {
		t.Errorf("Committed on main = %v, want none", names(got))
	}
}

func TestMasterIsTheDefaultWhenThereIsNoMain(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "master")
	os.WriteFile(filepath.Join(dir, "f"), []byte("x\n"), 0o644)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "x")
	if def := DefaultBranch(context.Background(), dir); def != "refs/heads/master" {
		t.Errorf("DefaultBranch = %q", def)
	}
}

func TestNoDefaultBranchComparesWithHEAD(t *testing.T) {
	r := newRepo(t)
	git(t, r.dir, "branch", "-m", "trunk")
	r.write("x.txt", "a\nb\n")
	if def := DefaultBranch(context.Background(), r.dir); def != "" {
		t.Fatalf("DefaultBranch = %q, want none", def)
	}
	if got := Base(context.Background(), r.dir); got != "HEAD" {
		t.Errorf("Base = %q, want HEAD", got)
	}
	st, _ := Stats(context.Background(), r.dir)
	if st.Added != 2 {
		t.Errorf("Stats = %+v", st)
	}
}

func TestRemoteDefaultBranchIsPreferred(t *testing.T) {
	r := newRepo(t)
	// a bare "remote" that has main as its HEAD
	remote := t.TempDir()
	git(t, remote, "init", "-q", "--bare", "-b", "main")
	git(t, r.dir, "remote", "add", "origin", remote)
	git(t, r.dir, "push", "-q", "origin", "main")
	git(t, r.dir, "remote", "set-head", "origin", "main")
	if def := DefaultBranch(context.Background(), r.dir); def != "refs/remotes/origin/main" {
		t.Fatalf("DefaultBranch = %q", def)
	}
	git(t, r.dir, "checkout", "-q", "-b", "work")
	r.write("w.txt", "w\n")
	r.commit("w")
	if got := names(r.files(Committed)); strings.Join(got, ",") != "w.txt" {
		t.Errorf("Committed = %v", got)
	}
	// on main itself it still compares with HEAD
	git(t, r.dir, "checkout", "-q", "main")
	if got := Base(context.Background(), r.dir); got != "HEAD" {
		t.Errorf("Base on main = %q", got)
	}
}

func TestDetachedHEADStillFindsTheBase(t *testing.T) {
	r := featureBranch(t)
	git(t, r.dir, "stash", "-q")
	git(t, r.dir, "checkout", "-q", "--detach")
	if got := names(r.files(Committed)); strings.Join(got, ",") != "a.go" {
		t.Errorf("Committed on a detached HEAD = %v", got)
	}
}

func TestNoCommitsYet(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "n.txt"), []byte("1\n2\n"), 0o644)
	st, err := Stats(context.Background(), dir)
	if err != nil || st.Added != 2 {
		t.Errorf("Stats = %+v, %v", st, err)
	}
}

func TestUntrackedTextAndBinary(t *testing.T) {
	r := newRepo(t)
	r.write("new.txt", "a\nb\nc") // no final newline: still 3 lines
	r.write("deep/er/x.go", "package x\n")
	r.write("img.bin", "ab\x00cd")
	r.write(".gitignore", "ignored.txt\n")
	r.write("ignored.txt", strings.Repeat("x\n", 50))
	got := map[string]File{}
	for _, f := range r.files(All) {
		got[f.Path] = f
	}
	if _, ok := got["ignored.txt"]; ok {
		t.Error("an ignored file is listed")
	}
	if f := got["new.txt"]; f.Added != 3 || !f.Untracked {
		t.Errorf("new.txt = %+v", f)
	}
	if f := got["deep/er/x.go"]; f.Added != 1 {
		t.Errorf("x.go = %+v", f)
	}
	if f := got["img.bin"]; !f.Binary || f.Added != 0 {
		t.Errorf("img.bin = %+v", f)
	}
	st, _ := Stats(context.Background(), r.dir)
	if st.Added != 3+1+1 { // new.txt, x.go, .gitignore
		t.Errorf("Stats = %+v, want 5 lines", st)
	}
	// the untracked file's patch is all-added
	p, err := Patch(context.Background(), r.dir, All, got["new.txt"])
	if err != nil || !strings.Contains(p, "+++ b/new.txt") || !strings.Contains(p, "+a\n+b\n+c") {
		t.Errorf("patch = %q, %v", p, err)
	}
	pb, _ := Patch(context.Background(), r.dir, All, got["img.bin"])
	if !strings.Contains(pb, "Binary files") {
		t.Errorf("binary patch = %q", pb)
	}
	// Committed never includes untracked files
	if n := len(r.files(Committed)); n != 0 {
		t.Errorf("Committed lists %d files", n)
	}
}

func TestTheSizeAndCountCaps(t *testing.T) {
	r := newRepo(t)
	oldMax, oldN := maxFileBytes, maxUntracked
	defer func() { maxFileBytes, maxUntracked = oldMax, oldN }()
	maxFileBytes, maxUntracked = 100, 5
	r.write("big.txt", strings.Repeat("line\n", 100)) // 500 bytes
	for i := 0; i < 10; i++ {
		r.write("f"+string(rune('a'+i))+".txt", "x\n")
	}
	fs := r.files(Uncommitted)
	if len(fs) != 5 {
		t.Fatalf("listed %d files, want the cap of 5: %v", len(fs), names(fs))
	}
	for _, f := range fs {
		if f.Path == "big.txt" && (f.Added != 0 || !f.Binary || f.Note == "") {
			t.Errorf("big.txt = %+v, want skipped with a note", f)
		}
	}
}

func TestStatsCountsStagedUnstagedAndRemoved(t *testing.T) {
	r := newRepo(t)
	r.write("README.md", "one\nTWO\nthree\n")
	git(t, r.dir, "add", "README.md") // staged
	r.write("README.md", "one\nTWO\nthree\nfour\n")
	st, _ := Stats(context.Background(), r.dir)
	if st != (Stat{Added: 2, Removed: 1}) {
		t.Errorf("Stats = %+v, want +2 -1", st)
	}
}

func TestRenameKeepsBothNames(t *testing.T) {
	r := newRepo(t)
	r.write("old.txt", strings.Repeat("same line\n", 20))
	r.commit("old")
	git(t, r.dir, "mv", "old.txt", "new.txt")
	fs := r.files(Uncommitted)
	if len(fs) != 1 || fs[0].OldPath != "old.txt" || fs[0].Path != "new.txt" {
		t.Fatalf("files = %+v", fs)
	}
	if fs[0].Name() != "old.txt → new.txt" {
		t.Errorf("Name = %q", fs[0].Name())
	}
	p, err := Patch(context.Background(), r.dir, Uncommitted, fs[0])
	if err != nil || !strings.Contains(p, "rename from old.txt") {
		t.Errorf("patch = %q, %v", p, err)
	}
}

func TestPatchOfATrackedFile(t *testing.T) {
	r := featureBranch(t)
	for _, f := range r.files(All) {
		p, err := Patch(context.Background(), r.dir, All, f)
		if err != nil || !strings.Contains(p, "@@") {
			t.Errorf("%s patch = %q, %v", f.Path, p, err)
		}
	}
	// the Committed patch of a.go does not hold the uncommitted b.go
	p, _ := Patch(context.Background(), r.dir, Committed, File{Path: "a.go"})
	if !strings.Contains(p, "func A2()") {
		t.Errorf("committed patch = %q", p)
	}
}

func TestAFolderThatIsNotARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	dir := t.TempDir()
	if _, err := Stats(context.Background(), dir); !errors.Is(err, ErrNotRepo) {
		t.Errorf("Stats err = %v, want ErrNotRepo", err)
	}
	if _, err := Files(context.Background(), dir, All); !errors.Is(err, ErrNotRepo) {
		t.Errorf("Files err = %v", err)
	}
}

func TestASubfolderSeesTheWholeRepository(t *testing.T) {
	r := featureBranch(t)
	r.write("sub/c.go", "package c\n")
	fs, err := Files(context.Background(), filepath.Join(r.dir, "sub"), All)
	if err != nil || len(fs) != 3 {
		t.Errorf("files = %v, %v", names(fs), err)
	}
}

func TestAHangingGitTimesOut(t *testing.T) {
	script := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old, oldT := gitBin, statsTimeout
	gitBin, statsTimeout = script, 150*time.Millisecond
	defer func() { gitBin, statsTimeout = old, oldT }()
	start := time.Now()
	_, err := Stats(context.Background(), t.TempDir())
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err = %v after %v, want a quick timeout", err, time.Since(start))
	}
	if errors.Is(err, ErrNotRepo) {
		t.Error("a timeout must not look like 'not a repository'")
	}
}

func TestEachFileCarriesItsGitStatus(t *testing.T) {
	r := newRepo(t)
	r.write("keep.txt", "k\n")
	r.write("gone.txt", "g\n")
	r.write("old-name.txt", strings.Repeat("same line\n", 20))
	r.commit("more")
	r.write("README.md", "one\ntwo\nthree\nfour\n")     // modified
	git(t, r.dir, "rm", "-q", "gone.txt")               // deleted
	git(t, r.dir, "mv", "old-name.txt", "new-name.txt") // renamed
	r.write("fresh.txt", "new\n")
	git(t, r.dir, "add", "fresh.txt")   // added (staged)
	r.write("loose.txt", "untracked\n") // untracked
	got := map[string]string{}
	for _, f := range r.files(Uncommitted) {
		got[f.Path] = f.Status
	}
	want := map[string]string{"README.md": "M", "gone.txt": "D", "new-name.txt": "R", "fresh.txt": "A", "loose.txt": "?"}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: status %q, want %q (all: %v)", p, got[p], w, got)
		}
	}
}
