package diffview

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func shape(ls []Line) string {
	var out []string
	for _, l := range ls {
		out = append(out, fmt.Sprintf("%c %s %s %s", l.Sign, orDash(l.Old), orDash(l.New), l.Text))
	}
	return strings.Join(out, "|")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const twoHunks = `diff --git a/main.go b/main.go
index 1111111..2222222 100644
--- a/main.go
+++ b/main.go
@@ -1,3 +1,4 @@
 package main
+import "os"
 
 func main() {
@@ -20,2 +21,2 @@ func tail() {
-	old()
+	new()
 }
\ No newline at end of file
`

func TestParseGitNumbersLinesAndMarksHunks(t *testing.T) {
	fs := ParseGit(twoHunks)
	if len(fs) != 1 {
		t.Fatalf("files = %d", len(fs))
	}
	f := fs[0]
	if f.Path() != "main.go" || f.Added != 2 || f.Removed != 1 {
		t.Errorf("file = %+v", f)
	}
	want := "  1 1 package main|+ - 2 import \"os\"|  2 3 |  3 4 func main() {|… - - func tail() {|- 20 -     old()|+ - 21     new()|  21 22 }|\\ - - No newline at end of file"
	if got := shape(f.Lines); got != want {
		t.Errorf("lines:\n got %s\nwant %s", got, want)
	}
	if len(f.Hunks) != 2 || f.Hunks[0] != 0 || f.Lines[f.Hunks[1]].Sign != Gap {
		t.Errorf("hunks = %v", f.Hunks)
	}
	if f.Lines[f.Hunks[1]].Text != "func tail() {" {
		t.Errorf("section heading = %q", f.Lines[f.Hunks[1]].Text)
	}
}

func TestParseGitRenamesNewDeletedAndBinary(t *testing.T) {
	patch := `diff --git a/old name.txt b/new name.txt
similarity index 90%
rename from old name.txt
rename to new name.txt
index 1..2 100644
--- a/old name.txt
+++ b/new name.txt
@@ -1 +1 @@
-a
+b
diff --git a/fresh.go b/fresh.go
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/fresh.go
@@ -0,0 +1,2 @@
+package x
+var A = 1
diff --git a/gone.go b/gone.go
deleted file mode 100644
index 3333333..0000000
--- a/gone.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package y
-var B = 1
diff --git a/pic.png b/pic.png
index 1..2 100644
Binary files a/pic.png and b/pic.png differ
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
`
	fs := ParseGit(patch)
	if len(fs) != 5 {
		t.Fatalf("files = %d: %+v", len(fs), fs)
	}
	if f := fs[0]; !f.Renamed || f.Old != "old name.txt" || f.Path() != "new name.txt" || f.Added != 1 || f.Removed != 1 {
		t.Errorf("rename = %+v", f)
	}
	if f := fs[1]; !f.NewFile || f.Added != 2 || f.Removed != 0 || shape(f.Lines) != "+ - 1 package x|+ - 2 var A = 1" {
		t.Errorf("new = %+v", f)
	}
	if f := fs[2]; !f.Deleted || f.Path() != "gone.go" || f.Removed != 2 || shape(f.Lines) != "- 1 - package y|- 2 - var B = 1" {
		t.Errorf("deleted = %+v", f)
	}
	if f := fs[3]; !f.Binary || len(f.Lines) != 0 || f.Path() != "pic.png" {
		t.Errorf("binary = %+v", f)
	}
	if f := fs[4]; f.Path() != "run.sh" || len(f.Lines) != 0 || f.Binary {
		t.Errorf("mode change = %+v", f)
	}
}

func TestParseGitNoIndexUntrackedAndTheBinaryNote(t *testing.T) {
	fs := ParseGit("diff --git a/n.txt b/n.txt\nnew file mode 100644\n--- /dev/null\n+++ b/n.txt\n@@ -0,0 +1 @@\n+hi\n")
	if len(fs) != 1 || fs[0].Path() != "n.txt" || !fs[0].NewFile || fs[0].Added != 1 {
		t.Errorf("%+v", fs)
	}
	fs = ParseGit("diff --git a/big b/big\nnew file mode 100644\n# file too large to show\nBinary files /dev/null and b/big differ\n")
	if len(fs) != 1 || !fs[0].Binary || fs[0].Note != "file too large to show" {
		t.Errorf("%+v", fs)
	}
}

func TestAnEmptyContextLineWhoseSpaceWasStripped(t *testing.T) {
	fs := ParseGit("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1,3 +1,3 @@\n a\n\n-b\n+c\n")
	if got := shape(fs[0].Lines); got != "  1 1 a|  2 2 |- 3 - b|+ - 3 c" {
		t.Errorf("got %s", got)
	}
}

func TestParseGitOfNothing(t *testing.T) {
	if fs := ParseGit(""); len(fs) != 0 {
		t.Errorf("%+v", fs)
	}
}

func pal() Palette {
	s := lipgloss.NewStyle()
	return Palette{Faint: s, Muted: s, Add: s, Del: s}
}

func TestEveryRowFitsItsWidthInBothLayouts(t *testing.T) {
	f := ParseGit(twoHunks)[0]
	long := append([]Line{{Sign: Added, New: "1", Text: strings.Repeat("wide ", 80)}, {Sign: Removed, Old: "2", Text: "世界世界世界世界世界世界世界世界"}}, f.Lines...)
	for _, w := range []int{20, 40, 80, 100} {
		for name, rows := range map[string][]string{"unified": Unified(long, w, pal()), "split": Split(long, w, pal())} {
			for i, r := range rows {
				if ansi.StringWidth(r) > w {
					t.Errorf("%s at %d, row %d is %d wide: %q", name, w, i, ansi.StringWidth(r), r)
				}
			}
		}
	}
}

func TestSplitPutsARemovedRunBesideTheAddedRunAndSurvivesUnknownSigns(t *testing.T) {
	ls := []Line{{Sign: Removed, Old: "1", Text: "a"}, {Sign: Removed, Old: "2", Text: "b"}, {Sign: Added, New: "1", Text: "c"}, {Sign: '?', Text: "odd"}, {Sign: Context, Old: "3", New: "2", Text: "z"}}
	rows := Split(ls, 60, pal())
	if len(rows) != 3 || !strings.Contains(rows[0], "a") || !strings.Contains(rows[0], "c") || !strings.Contains(rows[1], "b") {
		t.Errorf("rows = %q", rows)
	}
}

func TestTheHighlightHookColoursTextButKeepsTheSigns(t *testing.T) {
	p := pal()
	p.Hl = func(s string) string { return "<" + s + ">" }
	rows := Unified([]Line{{Sign: Added, New: "1", Text: "x"}, {Sign: Context, Old: "1", New: "2", Text: "y"}}, 40, p)
	if !strings.Contains(ansi.Strip(rows[0]), "+<x>") || !strings.Contains(ansi.Strip(rows[1]), " <y>") {
		t.Errorf("rows = %q", rows)
	}
}

type fakeHl struct{ calls int }

func (f *fakeHl) Lines(code, name string) []string {
	f.calls++
	return []string{"[" + name + ":" + code + "]"}
}

func TestColourForCachesAndNeverBreaksALine(t *testing.T) {
	h := &fakeHl{}
	c := ColourFor(h, "a.go")
	if c("x") != "[a.go:x]" || c("x") != "[a.go:x]" || h.calls != 1 {
		t.Errorf("calls = %d", h.calls)
	}
	if c("") != "" || h.calls != 1 {
		t.Error("an empty line needs no colour")
	}
}

func TestLayoutReportsWhereEachHunkStartsInBothModes(t *testing.T) {
	lines := []Line{
		{Sign: Removed, Old: "1", Text: "a"}, {Sign: Removed, Old: "2", Text: "b"}, {Sign: Added, New: "1", Text: "c"},
		{Sign: Context, Old: "3", New: "2", Text: "z"},
		{Sign: Gap, Text: "func two"},
		{Sign: Added, New: "9", Text: "d"},
	}
	marks := []int{0, 4}
	_, uAt := Layout(lines, 60, false, pal(), marks)
	sRows, sAt := Layout(lines, 60, true, pal(), marks)
	if uAt[0] != 0 || uAt[1] != 4 {
		t.Errorf("unified starts = %v, want one row per line", uAt)
	}
	// split: a removed run of two beside one added is 2 rows, then 1 context row: the second hunk is row 3
	if sAt[0] != 0 || sAt[1] != 3 || len(sRows) != 5 {
		t.Errorf("split starts = %v over %d rows, want [0 3] over 5", sAt, len(sRows))
	}
	if !strings.Contains(ansi.Strip(sRows[sAt[1]]), "func two") {
		t.Errorf("row %d is %q, want the hunk heading", sAt[1], ansi.Strip(sRows[sAt[1]]))
	}
}
