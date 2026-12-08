package openspec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake writes an `openspec` script that behaves as the file "mode" next to it
// says: ok, slow, error, noroot, or garbage.
func fake(t *testing.T, root string) (*Client, func(mode string)) {
	t.Helper()
	dir := t.TempDir()
	mode := filepath.Join(dir, "mode")
	script := `#!/bin/sh
m=$(cat "` + mode + `")
case "$m" in
slow) exec sleep 30 ;;
error) echo "boom" >&2; exit 2 ;;
garbage) echo "not json"; exit 0 ;;
noroot) echo '{"root":null,"changes":[],"status":[{"severity":"error","message":"No OpenSpec root found"}]}'; exit 1 ;;
esac
case "$1" in
context) echo '{"root":{"path":"` + root + `"}}' ;;
list) echo '{"changes":[{"name":"add-auth","completedTasks":2,"totalTasks":5,"status":"in-progress"},{"name":"fix-x","completedTasks":3,"totalTasks":3,"status":"complete"}],"root":{"path":"` + root + `"}}' ;;
status)
  if [ "$m" = "statuserr" ] && [ "$3" = "fix-x" ]; then echo '{"status":[{"severity":"error","message":"Change not found"}]}'; exit 1; fi
  echo '{"schemaName":"spec-driven","changeRoot":"` + root + `/openspec/changes/'$3'","isPlanningComplete":true,"artifacts":[{"id":"proposal","status":"done"},{"id":"specs","status":"ready"},{"id":"tasks","status":"blocked"}]}' ;;
esac
`
	bin := filepath.Join(dir, "openspec")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	set := func(m string) {
		if err := os.WriteFile(mode, []byte(m), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("ok")
	c := New()
	c.Bin = bin
	c.ContextTO, c.ListTO, c.StatusTO = 400*time.Millisecond, 400*time.Millisecond, 400*time.Millisecond
	return c, set
}

func project(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "openspec", "changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRefreshOK(t *testing.T) {
	root := project(t)
	c, _ := fake(t, root)
	s := c.Refresh(context.Background(), root, nil)
	if !s.Shown() || s.Stale || s.Err != "" || s.Root != root {
		t.Fatalf("%+v", s)
	}
	if len(s.Changes) != 2 {
		t.Fatalf("changes: %+v", s.Changes)
	}
	a := s.Changes[0]
	if a.Name != "add-auth" || a.Done != 2 || a.Total != 5 || a.Schema != "spec-driven" || !a.Complete || len(a.Artifacts) != 3 {
		t.Fatalf("%+v", a)
	}
	if a.Artifacts[1] != (Artifact{"specs", "ready"}) || a.Blocked() {
		t.Fatalf("artifacts/blocked wrong: %+v", a)
	}
	if len(a.Raw) == 0 {
		t.Fatal("raw status not kept for the debug view")
	}
}

func TestMissingCLIWithARootWarnsButNoRootShowsNothing(t *testing.T) {
	root := project(t)
	c := New()
	c.Bin = filepath.Join(t.TempDir(), "no-such-openspec")
	s := c.Refresh(context.Background(), root, nil)
	if !s.Missing || !s.Shown() || s.Err == "" {
		t.Fatalf("want a missing-CLI warning, got %+v", s)
	}
	s = c.Refresh(context.Background(), t.TempDir(), nil)
	if s.Shown() || !s.None {
		t.Fatalf("no root and no CLI must show nothing: %+v", s)
	}
}

func TestNoRootShowsNothingAndNoError(t *testing.T) {
	c, set := fake(t, t.TempDir())
	set("noroot")
	s := c.Refresh(context.Background(), t.TempDir(), nil)
	if s.Shown() || s.Err != "" {
		t.Fatalf("%+v", s)
	}
}

func TestFallsBackToTheWorkingFolderWhenContextFails(t *testing.T) {
	root := project(t)
	c, set := fake(t, root)
	set("ok")
	// context breaks (garbage) but the folder has openspec/changes: list still works
	set("garbage")
	s := c.Refresh(context.Background(), root, nil)
	if s.Root != root {
		t.Fatalf("fallback root not used: %+v", s)
	}
}

func TestFallsBackToTheGitTopLevel(t *testing.T) {
	root := project(t)
	run := func(args ...string) {
		t.Helper()
		if out, err := execGit(root, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	sub := filepath.Join(root, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	c, set := fake(t, root)
	set("garbage")
	got, _ := c.FindRoot(context.Background(), sub)
	if got != root {
		t.Fatalf("got %q want %q", got, root)
	}
}

func TestSlowCLIIsAbandonedAndKeepsTheLastData(t *testing.T) {
	root := project(t)
	c, set := fake(t, root)
	good := c.Refresh(context.Background(), root, nil)
	set("slow")
	start := time.Now()
	s := c.Refresh(context.Background(), root, good)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("a slow CLI held the refresh for %s", d)
	}
	if !s.Stale || len(s.Changes) != 2 || !strings.Contains(s.Err, "timed out") {
		t.Fatalf("%+v", s)
	}
}

func TestErrorAfterGoodKeepsDataStale(t *testing.T) {
	root := project(t)
	c, set := fake(t, root)
	good := c.Refresh(context.Background(), root, nil)
	set("error")
	s := c.Refresh(context.Background(), root, good)
	if !s.Stale || len(s.Changes) != 2 || s.Err == "" {
		t.Fatalf("%+v", s)
	}
	set("ok")
	s = c.Refresh(context.Background(), root, s)
	if s.Stale || s.Err != "" {
		t.Fatalf("a good refresh must clear the stale mark: %+v", s)
	}
}

func TestErrorWithNothingBeforeIsAnErrorNotStale(t *testing.T) {
	root := project(t)
	c, set := fake(t, root)
	set("error")
	s := c.Refresh(context.Background(), root, nil)
	if s.Stale || s.Err == "" || len(s.Changes) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestOneChangeStatusFailingKeepsItsOldArtifacts(t *testing.T) {
	root := project(t)
	c, set := fake(t, root)
	good := c.Refresh(context.Background(), root, nil)
	set("statuserr")
	s := c.Refresh(context.Background(), root, good)
	bad := s.Changes[1]
	if bad.Err == "" || len(bad.Artifacts) != 3 {
		t.Fatalf("%+v", bad)
	}
	if s.Changes[0].Err != "" {
		t.Fatalf("the healthy change was affected: %+v", s.Changes[0])
	}
}

func TestParseGroups(t *testing.T) {
	src := "# Tasks\n- [x] stray\n## 1. First (spec: a)\n- [x] 1.1 one\n- [ ] 1.2 two\n  - [X] nested three\n\n## 2. Second\n- [ ] 2.1\n### detail\n- [ ] 2.2\n"
	g := ParseGroups(strings.NewReader(src))
	want := []Group{{"", 1, 1}, {"1. First (spec: a)", 2, 3}, {"2. Second", 0, 2}}
	if len(g) != len(want) {
		t.Fatalf("%+v", g)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Fatalf("group %d: %+v want %+v", i, g[i], want[i])
		}
	}
}

func TestLoadGroupsMissingFile(t *testing.T) {
	if g := LoadGroups(t.TempDir()); g != nil {
		t.Fatal(g)
	}
}

func TestParallelismIsBounded(t *testing.T) {
	c := New()
	if c.Parallel != 4 {
		t.Fatal(c.Parallel)
	}
}

func countContext(t *testing.T, c *Client) func() int {
	t.Helper()
	log := filepath.Join(t.TempDir(), "ctx")
	orig := c.Bin
	wrap := filepath.Join(t.TempDir(), "openspec")
	script := "#!/bin/sh\n[ \"$1\" = context ] && echo x >> \"" + log + "\"\nexec \"" + orig + "\" \"$@\"\n"
	if err := os.WriteFile(wrap, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Bin = wrap
	return func() int { b, _ := os.ReadFile(log); return len(b) / 2 }
}

func TestRootIsReusedForTheSameFolderAndReResolvedAfterTheTTL(t *testing.T) {
	root := project(t)
	c, _ := fake(t, root)
	n := countContext(t, c)
	s := c.Refresh(context.Background(), root, nil)
	if n() != 1 || s.Dir != root || s.RootAt.IsZero() {
		t.Fatalf("first: context calls %d snap %+v", n(), s)
	}
	s = c.Refresh(context.Background(), root, s)
	if n() != 1 {
		t.Fatalf("the root was re-resolved on every refresh: %d", n())
	}
	c.RootTTL = time.Nanosecond
	time.Sleep(time.Millisecond)
	c.Refresh(context.Background(), root, s)
	if n() != 2 {
		t.Fatalf("not re-resolved after the TTL: %d", n())
	}
}

func TestRootIsResolvedAgainWhenTheFolderChanges(t *testing.T) {
	root := project(t)
	c, _ := fake(t, root)
	n := countContext(t, c)
	s := c.Refresh(context.Background(), root, nil)
	other := t.TempDir()
	c.Refresh(context.Background(), other, s)
	if n() != 2 {
		t.Fatalf("a new folder must re-resolve: %d", n())
	}
}
