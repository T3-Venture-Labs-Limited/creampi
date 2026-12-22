package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func change(path, before, after string) EditedFile {
	return EditedFile{Path: path, Lines: diffview.FromContents(before, after)}
}

// editTurn is a prompt, an edit, a command that changed a file, and an answer.
func editTurn(e *env, l *List, failed bool) {
	e.clock.Cwd, e.clock.Home = "/w", "/home/me"
	l.Append(NewUser("u1", "do it"))
	ed := e.row("t1", "edit", `{"path":"cart.go","edits":[]}`)
	ed.Start()
	ed.End("ok", false, 5, json.RawMessage(`{"diff":" 1 a\n-2 price\n+2 price * qty"}`))
	l.Append(ed)
	sh := e.row("t2", "bash", `{"command":"sed -i s/1/2/ tax.go"}`)
	sh.Start()
	sh.End("", failed, 5, nil)
	l.Append(sh)
	a := NewAssistantText("a1", render.NewMarkdown(theme.Charm()))
	a.Finish("All done.")
	l.Append(a)
}

func newList(e *env) *List {
	l := NewList(&e.st)
	l.SetSize(100, 60)
	return l
}

func TestAFinishedTurnShowsTheFilesItChanged(t *testing.T) {
	e := newEnv()
	l := newList(e)
	editTurn(e, l, false)
	l.NoteChanges("t2", []EditedFile{change("/w/tax.go", "rate 1\n", "rate 2\n")})
	l.FoldTurns()
	out := screenOf(l)
	for _, want := range []string{"▸ 2 tools", "Files changed 2 files +2 −2", "M cart.go +1 −1", "+price * qty", "M tax.go +1 −1", "+rate 2", "All done."} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "Files changed") > strings.Index(out, "All done.") || strings.Index(out, "▸ 2 tools") > strings.Index(out, "Files changed") {
		t.Fatalf("the order is work, files, answer:\n%s", out)
	}
	// opening the work shows the rows with their diffs, so the block steps aside
	l.SetExpanded("fold:t:t1", true)
	if out := screenOf(l); strings.Contains(out, "Files changed") || !strings.Contains(out, "+price * qty") {
		t.Fatalf("opened:\n%s", out)
	}
	if l.FoldTurns() != 0 || len(l.Items()) != 6 {
		t.Fatalf("folding again adds nothing: %d items", len(l.Items()))
	}
	l.UnfoldAll()
	if len(l.Items()) != 4 {
		t.Fatalf("unfolded: %d items", len(l.Items()))
	}
}

func TestATurnWithAFailedCallKeepsItsRowsAndGetsTheFiles(t *testing.T) {
	e := newEnv()
	l := newList(e)
	editTurn(e, l, true)
	l.FoldTurns()
	out := screenOf(l)
	if strings.Contains(out, "▸ 2 tools") || !strings.Contains(out, "Files changed 1 file +1 −1") {
		t.Fatalf("%s", out)
	}
}

func TestAChangeThatArrivesAfterTheTurnEndedIsShown(t *testing.T) {
	e := newEnv()
	l := newList(e)
	editTurn(e, l, false)
	l.FoldTurns()
	l.NoteChanges("t2", []EditedFile{change("/w/tax.go", "rate 1\n", "rate 2\n")})
	if out := screenOf(l); !strings.Contains(out, "Files changed 2 files") {
		t.Fatalf("%s", out)
	}
}

func TestACommandRowShowsWhatItChanged(t *testing.T) {
	e := newEnv()
	e.clock.Cwd, e.clock.Home = "/w", "/home/me"
	r := e.row("t", "bash", `{"command":"python fix.py"}`)
	r.Start()
	r.End("done", false, 5, nil)
	var long, longer []string
	for i := range 40 {
		long, longer = append(long, fmt.Sprint("line ", i)), append(longer, fmt.Sprint("row ", i))
	}
	r.SetChanges([]EditedFile{
		{Path: "/w/new.go", New: true, Lines: diffview.FromContents("", "package x\n")},
		{Path: "/home/me/other/gone.txt", Deleted: true, Lines: diffview.FromContents("bye\n", "")},
		change("/w/long.txt", strings.Join(long, "\n")+"\n", strings.Join(longer, "\n")+"\n"),
		{Path: "/w/pic.png", Note: "binary or large"},
	})
	out := ansi.Strip(strings.Join(r.Render(90, &e.st, false), "\n"))
	for _, want := range []string{"$ python fix.py +41 −41 in 4 files", "A new.go +1 −0", "+package x", "D ~/other/gone.txt +0 −1", "M long.txt +40 −40", "more lines", "M pic.png binary or large"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "\n"); n > 24 {
		t.Fatalf("a closed row stays short, got %d lines:\n%s", n, out)
	}
	if all := ansi.Strip(strings.Join(r.Render(90, &e.st, true), "\n")); !strings.Contains(all, "+row 39") {
		t.Fatalf("opened, the whole diff shows:\n%s", all)
	}
	for _, w := range []int{20, 40, 200} {
		for _, ln := range r.Render(w, &e.st, true) {
			if ansi.StringWidth(ln) > w {
				t.Fatalf("width %d: %q", w, ansi.Strip(ln))
			}
		}
	}
}

func TestOneFileNamedTwoWaysIsOneFile(t *testing.T) {
	e := newEnv()
	e.clock.Cwd = "/w"
	ed := e.row("t1", "edit", `{"path":"a.go"}`)
	ed.Start()
	ed.End("ok", false, 5, json.RawMessage(`{"diff":"-1 a\n+1 b"}`))
	sh := e.row("t2", "bash", `{"command":"x"}`)
	sh.SetChanges([]EditedFile{change("/w/a.go", "b\n", "c\n")})
	if got := LastTurnEdits([]Item{NewUser("u", "go"), ed, sh}); len(got) != 1 || got[0].Added != 2 {
		t.Fatalf("%+v", got)
	}
}
