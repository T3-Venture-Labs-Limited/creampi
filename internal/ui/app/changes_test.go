package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

func TestTheChangesSectionIsGitStatusWithRelativePathsAndCounts(t *testing.T) {
	dir := gitRepo(t) // a feature branch: a.go committed twice, b.go changed and unstaged
	if err := os.WriteFile(filepath.Join(dir, "loose.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rm := exec.Command("git", "rm", "-q", "a.go")
	rm.Dir = dir
	if out, err := rm.CombinedOutput(); err != nil {
		t.Fatalf("git rm: %v\n%s", err, out)
	}
	files, err := gitdiff.Files(context.Background(), dir, gitdiff.Uncommitted)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(&fakeBackend{})
	m.Resize(160, 40)
	m.cwd = dir
	conversation(m, 2)
	m.ds.cwd, m.ds.known, m.ds.files = dir, true, files

	sec, ok := m.changesSection()
	if !ok || sec.Title != "Changes" || sec.Cmd != "/diff" || len(sec.Entries) == 0 || totalsText(sec.Entries[0]) != "1 changed · 1 new · 1 deleted" {
		t.Fatalf("section %+v", sec)
	}
	if sec.Entries[0].Ref != "view:diff" {
		t.Errorf("Enter on the totals opens the diff viewer: %q", sec.Entries[0].Ref)
	}
	got := map[string]sidebar.Entry{}
	for _, e := range sec.Entries[1:] {
		got[e.Label] = e
		if filepath.IsAbs(e.Label) || strings.Contains(e.Label, dir) {
			t.Errorf("%q is a system path: only the path under the repository is shown", e.Label)
		}
	}
	if e := got["b.go"]; e.Lead != "M" || e.Kind != sidebar.KindModified || e.Add == "" {
		t.Errorf("b.go: %+v", e)
	}
	if e := got["a.go"]; e.Lead != "D" || e.Kind != sidebar.KindDeleted || e.Del == "" {
		t.Errorf("a.go: %+v", e)
	}
	if e := got["loose.txt"]; e.Lead != "?" || e.Kind != sidebar.KindUntracked || e.Add != "+2" {
		t.Errorf("loose.txt: %+v", e)
	}
	plain := ansi.Strip(m.Render())
	for _, want := range []string{"Changes", "M b.go", "D a.go", "? loose.txt"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q is not on the sidebar:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, dir) {
		t.Errorf("the sidebar shows a system path:\n%s", plain)
	}
}

func TestWithoutGitTheAgentsFilesAreListedByTheirRelativePath(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(160, 40)
	m.cwd = "/work/proj"
	m.files = []string{"/work/proj/src/a.go", "/work/proj/b.go", "/elsewhere/c.go"}
	sec, ok := m.changesSection()
	if !ok || sec.Title != "Changes" || len(sec.Entries) != 4 || totalsText(sec.Entries[0]) != "3 changed" {
		t.Fatalf("%+v", sec)
	}
	var labels []string
	for _, e := range sec.Entries[1:] {
		labels = append(labels, e.Label)
		if e.Lead != "M" || e.Kind != sidebar.KindModified {
			t.Errorf("%+v", e)
		}
	}
	if strings.Join(labels, ",") != "src/a.go,b.go,/elsewhere/c.go" {
		t.Errorf("labels %v: paths under the folder are relative; one outside it stays whole", labels)
	}
}

func TestACleanTreeShowsNoChangesSectionAndALongListIsCounted(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.cwd = "/r"
	m.ds.cwd, m.ds.known, m.ds.files = "/r", true, []gitdiff.File{}
	if _, ok := m.changesSection(); ok {
		t.Error("nothing changed: no section")
	}
	var many []gitdiff.File
	for i := 0; i < 20; i++ {
		many = append(many, gitdiff.File{Path: "f" + string(rune('a'+i)) + ".go", Status: "M", Added: 1})
	}
	m.ds.files = many
	sec, _ := m.changesSection()
	// the totals, the first five files and what is left over
	if len(sec.Entries) != 1+maxSideEntries+1 || sec.Entries[1+maxSideEntries].Label != "+15 more" || !sec.Entries[1+maxSideEntries].Info {
		t.Errorf("%d entries, last %q", len(sec.Entries), sec.Entries[len(sec.Entries)-1].Label)
	}
	if totalsText(sec.Entries[0]) != "20 changed" {
		t.Errorf("totals %q", totalsText(sec.Entries[0]))
	}
}

// totalsText is a totals line as it reads: its parts joined by a dot.
func totalsText(e sidebar.Entry) string {
	var parts []string
	for _, b := range e.Totals {
		parts = append(parts, b.Text)
	}
	return strings.Join(parts, " · ")
}

func TestTheChangesTotalsCountNewAsAddedOrUntrackedAndARenameAsChanged(t *testing.T) {
	files := []gitdiff.File{{Path: "a.go", Status: "M"}, {Path: "b.go", Status: "M"}, {Path: "c.go", Status: "R", OldPath: "old.go"}, {Path: "n.go", Status: "A"}, {Path: "u.txt", Status: "?"}, {Path: "d.go", Status: "D"}}
	ch, add, del := changeTotals(files)
	if ch != 3 || add != 2 || del != 1 {
		t.Errorf("changed %d, new %d, deleted %d", ch, add, del)
	}
	m := newModel(&fakeBackend{})
	m.cwd = "/r"
	m.ds.cwd, m.ds.known, m.ds.files = "/r", true, files
	sec, _ := m.changesSection()
	if got := totalsText(sec.Entries[0]); got != "3 changed · 2 new · 1 deleted" {
		t.Errorf("totals %q", got)
	}
	m.ds.files = []gitdiff.File{{Path: "a.go", Status: "M"}, {Path: "n.go", Status: "?"}}
	sec, _ = m.changesSection()
	if got := totalsText(sec.Entries[0]); got != "1 changed · 1 new" {
		t.Errorf("a part that is zero is left out: %q", got)
	}
}

func TestThirtyFourChangedFilesAreFiveFilesAndTwentyNineMore(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(160, 50)
	m.cwd = "/r"
	var many []gitdiff.File
	for i := 0; i < 34; i++ {
		many = append(many, gitdiff.File{Path: fmt.Sprintf("f%02d.go", i), Status: "M", Added: 1})
	}
	m.ds.cwd, m.ds.known, m.ds.files = "/r", true, many
	conversation(m, 2)
	out := ansi.Strip(m.Render())
	for _, want := range []string{"34 changed", "M f00.go", "M f04.go", "+29 more", "/diff"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "f05.go") {
		t.Errorf("only five files are listed:\n%s", out)
	}
}

// The file list comes from git status through the model's own reader, which the first read of a new folder
// must keep: a model that dropped it never listed git's files.
func TestTheFirstReadOfAFolderKeepsTheFileReaderAndListsGitsFiles(t *testing.T) {
	dir := gitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "loose.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New() // the real readers
	m.SetCwd(dir)
	run(m, m.diffKick())
	if !m.ds.known || len(m.ds.files) == 0 {
		t.Fatalf("known %v, %d files listed", m.ds.known, len(m.ds.files))
	}
	sec, ok := m.changesSection()
	if !ok || len(sec.Entries) < 2 || sec.Entries[0].Ref != "view:diff" {
		t.Fatalf("section %+v", sec)
	}
	found := false
	for _, e := range sec.Entries {
		found = found || e.Label == "loose.txt"
	}
	if !found {
		t.Errorf("the untracked file is listed: %+v", sec.Entries)
	}
}
