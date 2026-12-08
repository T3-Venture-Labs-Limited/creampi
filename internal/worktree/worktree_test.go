package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// scratch makes origin (bare), a clone "main" and a linked worktree
// .worktrees/dev-152 on morgan/dev-152 tracking origin/main, 2 commits ahead
// with 3 changed files.
func scratch(t *testing.T) (main, linked string) {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	run(t, root, "init", "-q", "--bare", "-b", "main", origin)
	main = filepath.Join(root, "main")
	run(t, root, "clone", "-q", origin, main)
	write(t, filepath.Join(main, "a.txt"), "a\n")
	run(t, main, "add", ".")
	run(t, main, "commit", "-q", "-m", "init")
	run(t, main, "push", "-q", "origin", "HEAD:main")
	run(t, main, "branch", "--set-upstream-to=origin/main")
	linked = filepath.Join(main, ".worktrees", "dev-152")
	run(t, main, "worktree", "add", "-q", linked, "-b", "morgan/dev-152", "origin/main")
	for _, n := range []string{"c1", "c2"} {
		write(t, filepath.Join(linked, n+".txt"), n)
		run(t, linked, "add", ".")
		run(t, linked, "commit", "-q", "-m", n)
	}
	write(t, filepath.Join(linked, "a.txt"), "changed\n")
	write(t, filepath.Join(linked, "u1.txt"), "x")
	write(t, filepath.Join(linked, "u2.txt"), "y")
	return main, linked
}

func TestParsePorcelain(t *testing.T) {
	in := "worktree /r/main\nHEAD abc\nbranch refs/heads/main\n\nworktree /r/main/.worktrees/x\nHEAD def\nbranch refs/heads/morgan/x\nlocked reason\n\nworktree /r/old\nHEAD 111\ndetached\nprunable gitdir file points to non-existent location\n\nworktree /r/bare\nbare\n"
	got := ParsePorcelain(strings.NewReader(in))
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	if !got[0].Main || got[0].Branch != "main" || got[0].Head != "abc" {
		t.Fatalf("%+v", got[0])
	}
	if got[1].Main || got[1].Branch != "morgan/x" || !got[1].Locked {
		t.Fatalf("%+v", got[1])
	}
	if !got[2].Detached || got[2].Branch != "" || !got[2].Prunable {
		t.Fatalf("%+v", got[2])
	}
	if !got[3].Bare {
		t.Fatalf("%+v", got[3])
	}
}

func TestParseStatus(t *testing.T) {
	in := "# branch.oid abc\n# branch.head x\n# branch.upstream origin/main\n# branch.ab +2 -1\n1 .M N... 100644 100644 100644 a b a.txt\n2 R. N... 100644 100644 100644 a b R100 new\told\nu UU N... 1 2 3 4 a b c f\n? u1.txt\n! ignored.log\n"
	st := ParseStatus(strings.NewReader(in))
	if st.Changed != 4 || st.Ahead != 2 || st.Behind != 1 || st.Upstream != "origin/main" || st.OnlySettings {
		t.Fatalf("%+v", st)
	}
	st = ParseStatus(strings.NewReader("# branch.head x\n? .pi/settings.json\n"))
	if st.Changed != 1 || !st.OnlySettings {
		t.Fatalf("settings only: %+v", st)
	}
	st = ParseStatus(strings.NewReader("# branch.head x\n? .worktrees/\n"))
	if st.Changed != 0 {
		t.Fatalf("the .worktrees folder itself is not a change: %+v", st)
	}
	st = ParseStatus(strings.NewReader("? .pi/settings.json\n? other\n"))
	if st.OnlySettings {
		t.Fatal("settings plus another file is real dirt")
	}
}

func TestGatherTwoWorktrees(t *testing.T) {
	main, linked := scratch(t)
	infos, err := Gather(context.Background(), main)
	if err != nil || len(infos) != 2 {
		t.Fatalf("%v %+v", err, infos)
	}
	m, l := infos[0], infos[1]
	if !m.Main || !m.Current || m.Branch != "main" || m.Changed != 0 || m.Ahead != 0 {
		t.Fatalf("main: %+v", m)
	}
	if l.Current || l.Branch != "morgan/dev-152" || l.Changed != 3 || l.Ahead != 2 || l.Behind != 0 {
		t.Fatalf("linked: %+v", l)
	}
	if l.LastCommit.IsZero() || time.Since(l.LastCommit) > time.Minute {
		t.Fatalf("last commit %v", l.LastCommit)
	}
	// run from the linked worktree: the mark moves
	sub := filepath.Join(linked, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	infos, err = Gather(context.Background(), sub)
	if err != nil || len(infos) != 2 {
		t.Fatalf("%v %+v", err, infos)
	}
	if infos[0].Current || !infos[1].Current {
		t.Fatalf("current mark: %+v", infos)
	}
}

func TestGatherOutsideARepo(t *testing.T) {
	_, err := Gather(context.Background(), t.TempDir())
	if err != ErrNotRepo {
		t.Fatalf("%v", err)
	}
}

func TestOneBrokenWorktreeDoesNotFailTheRest(t *testing.T) {
	main, linked := scratch(t)
	if err := os.RemoveAll(linked); err != nil { // directory gone, git still lists it (prunable)
		t.Fatal(err)
	}
	infos, err := Gather(context.Background(), main)
	if err != nil || len(infos) != 2 {
		t.Fatalf("%v %+v", err, infos)
	}
	if !infos[1].Prunable || infos[0].Branch != "main" {
		t.Fatalf("%+v", infos)
	}
}

func TestTimeoutKeepsTheUIHonest(t *testing.T) {
	if Timeout != 3*time.Second || Parallel != 4 {
		t.Fatal(Timeout, Parallel)
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		"Fix Login": "fix-login", "  dev_152  ": "dev_152", "a/b\\c": "a-b-c", "..hidden": "hidden", "UPPER.case-1": "upper.case-1", "": "", "!!!": "",
	} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q want %q", in, got, want)
		}
	}
}

func writeTrust(t *testing.T, agent, body string) {
	t.Helper()
	write(t, filepath.Join(agent, "trust.json"), body)
}

func TestTrustInheritsForWorktreesFolderAndClosestDecisionWins(t *testing.T) {
	main, linked := scratch(t)
	agent := t.TempDir()

	ok, why := CanMoveTo(agent, main, linked)
	if ok || !strings.Contains(why, "no trust decision") {
		t.Fatalf("no decisions at all must refuse: %v %q", ok, why)
	}

	writeTrust(t, agent, `{"`+main+`": true}`)
	if ok, why := CanMoveTo(agent, main, linked); !ok {
		t.Fatalf("a worktree under .worktrees/ inherits the repo's trust: %q", why)
	}
	// outside .worktrees/ it needs its own decision (the parent folder's counts as a parent)
	elsewhere := filepath.Join(t.TempDir(), "other")
	if ok, _ := CanMoveTo(agent, main, elsewhere); ok {
		t.Fatal("an unrelated folder was trusted")
	}

	// the closest saved decision wins: a distrusted subfolder inside a trusted folder
	root := t.TempDir()
	sub := filepath.Join(root, "wt")
	_ = os.MkdirAll(sub, 0o755)
	writeTrust(t, agent, `{"`+root+`": true, "`+sub+`": false}`)
	if ok, why := CanMoveTo(agent, main, sub); ok || !strings.Contains(why, "does not trust") {
		t.Fatalf("closest decision (false) must win: %v %q", ok, why)
	}
	if ok, _ := CanMoveTo(agent, main, filepath.Join(root, "other")); !ok {
		t.Fatal("a folder under a trusted parent should be trusted")
	}
}

func TestDefaultProjectTrustAlwaysTrustsUndecidedFolders(t *testing.T) {
	agent := t.TempDir()
	write(t, filepath.Join(agent, "settings.json"), `{"defaultProjectTrust":"always"}`)
	if ok, _ := CanMoveTo(agent, "/m", t.TempDir()); !ok {
		t.Fatal("always should trust")
	}
	write(t, filepath.Join(agent, "settings.json"), `{"defaultProjectTrust":"ask"}`)
	if ok, _ := CanMoveTo(agent, "/m", t.TempDir()); ok {
		t.Fatal("ask must not trust in RPC")
	}
}

// ---- create and remove (task 3.2) ----

func TestCreateMakesTheWorktreeBranchAndCopiesOnlyPiSettings(t *testing.T) {
	main, _ := scratch(t)
	write(t, filepath.Join(main, ".pi", "settings.json"), `{"a":1}`)
	write(t, filepath.Join(main, ".env"), "SECRET=1")
	write(t, filepath.Join(main, ".pi", "other.txt"), "x")
	c, err := Create(context.Background(), main, "Fix Login", "", main, "morgan")
	if err != nil {
		t.Fatal(err)
	}
	if c.Path != filepath.Join(main, ".worktrees", "fix-login") || c.Branch != "morgan/fix-login" {
		t.Fatalf("%+v", c)
	}
	if got := run(t, c.Path, "rev-parse", "--abbrev-ref", "HEAD"); got != "morgan/fix-login" {
		t.Fatalf("branch %s", got)
	}
	if run(t, c.Path, "rev-parse", "HEAD") != run(t, main, "rev-parse", "origin/main") {
		t.Fatal("not created from origin/main")
	}
	if b, err := os.ReadFile(filepath.Join(c.Path, ".pi", "settings.json")); err != nil || string(b) != `{"a":1}` {
		t.Fatalf("settings not copied: %v %q", err, b)
	}
	for _, f := range []string{".env", ".pi/other.txt"} {
		if _, err := os.Stat(filepath.Join(c.Path, f)); err == nil {
			t.Fatalf("%s was copied", f)
		}
	}
}

func TestCreateFetchesWhenOriginMainIsMissing(t *testing.T) {
	main, _ := scratch(t)
	run(t, main, "update-ref", "-d", "refs/remotes/origin/main")
	if _, err := Create(context.Background(), main, "later", "", "", ""); err != nil {
		t.Fatalf("should fetch origin/main and carry on: %v", err)
	}
}

func TestCreateRejectsBadNamesExistingFoldersAndUnknownBases(t *testing.T) {
	main, _ := scratch(t)
	ctx := context.Background()
	if _, err := Create(ctx, main, "!!!", "", "", ""); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := Create(ctx, main, "dev-152", "", "", ""); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("%v", err)
	}
	if _, err := Create(ctx, main, "x", "no-such-ref", "", ""); err == nil || !strings.Contains(err.Error(), "unknown base") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(main, ".worktrees", "x")); err == nil {
		t.Fatal("a half-made folder was left")
	}
}

func TestCreateUsesAnEditableBase(t *testing.T) {
	main, _ := scratch(t)
	c, err := Create(context.Background(), main, "from-linked", "morgan/dev-152", "", "morgan")
	if err != nil {
		t.Fatal(err)
	}
	if run(t, c.Path, "rev-parse", "HEAD") != run(t, main, "rev-parse", "morgan/dev-152") {
		t.Fatal("not from the chosen base")
	}
}

func TestCanRemoveRules(t *testing.T) {
	for _, c := range []struct {
		in   Info
		want string
	}{
		{Info{Current: true}, "current"},
		{Info{Worktree: Worktree{Main: true}}, "main"},
		{Info{Worktree: Worktree{Locked: true}}, "locked"},
		{Info{Status: Status{Err: "boom"}}, "could not be read"},
		{Info{Status: Status{Changed: 3}}, "3 changed files"},
		{Info{Status: Status{Changed: 1}}, "1 changed file"},
		{Info{Status: Status{Changed: 1, OnlySettings: true}}, ""},
		{Info{}, ""},
	} {
		got := CanRemove(c.in)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v: got %q want %q", c.in, got, c.want)
		}
	}
}

func TestRemoveRefusesDirtyAndRemovesCleanOnesIncludingSettingsOnly(t *testing.T) {
	main, linked := scratch(t)
	infos, _ := Gather(context.Background(), main)
	err := Remove(context.Background(), main, infos[1])
	if err == nil || !strings.Contains(err.Error(), "3 changed files") {
		t.Fatalf("dirty worktree: %v", err)
	}
	if _, serr := os.Stat(linked); serr != nil {
		t.Fatal("a dirty worktree was removed")
	}
	// clean it, leaving only the copied settings file
	run(t, linked, "checkout", "--", "a.txt")
	_ = os.Remove(filepath.Join(linked, "u1.txt"))
	_ = os.Remove(filepath.Join(linked, "u2.txt"))
	write(t, filepath.Join(linked, ".pi", "settings.json"), "{}")
	infos, _ = Gather(context.Background(), main)
	if !infos[1].OnlySettings {
		t.Fatalf("%+v", infos[1].Status)
	}
	if err := Remove(context.Background(), main, infos[1]); err != nil {
		t.Fatalf("settings-only worktree should go: %v", err)
	}
	if _, serr := os.Stat(linked); serr == nil {
		t.Fatal("still there")
	}
	infos, _ = Gather(context.Background(), main)
	if len(infos) != 1 {
		t.Fatalf("%+v", infos)
	}
}

func TestRemoveRefusesTheCurrentAndMainWorktree(t *testing.T) {
	main, linked := scratch(t)
	infos, _ := Gather(context.Background(), linked)
	if err := Remove(context.Background(), main, infos[1]); err == nil || !strings.Contains(err.Error(), "current") {
		t.Fatalf("%v", err)
	}
	if err := Remove(context.Background(), main, infos[0]); err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("%v", err)
	}
}

func TestBranchNameUsesThePrefixOnlyWhenThereIsOne(t *testing.T) {
	for _, c := range []struct{ prefix, name, want string }{
		{"", "fix-login", "fix-login"},
		{"  ", "fix-login", "fix-login"},
		{"morgan", "fix-login", "morgan/fix-login"},
		{"/morgan/", "fix-login", "morgan/fix-login"},
		{"team/morgan", "fix-login", "team/morgan/fix-login"},
	} {
		if got := BranchName(c.prefix, c.name); got != c.want {
			t.Errorf("BranchName(%q, %q) = %q, want %q", c.prefix, c.name, got, c.want)
		}
	}
}

func TestCreateWithoutAPrefixNamesTheBranchAfterTheWorktree(t *testing.T) {
	main, _ := scratch(t)
	c, err := Create(context.Background(), main, "plain", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Branch != "plain" {
		t.Fatalf("branch %q, want plain", c.Branch)
	}
}

func TestDefaultBaseFollowsTheRemotesDefaultBranch(t *testing.T) {
	main, _ := scratch(t)
	ctx := context.Background()
	if got := DefaultBaseFor(ctx, main); got != DefaultBase {
		t.Fatalf("without origin/HEAD: %q, want %q", got, DefaultBase)
	}
	run(t, main, "update-ref", "refs/remotes/origin/develop", "HEAD")
	run(t, main, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	if got := DefaultBaseFor(ctx, main); got != "origin/develop" {
		t.Fatalf("with origin/HEAD: %q, want origin/develop", got)
	}
}
