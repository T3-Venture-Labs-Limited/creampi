package chat

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

const threeForFive = `{"diff":"  1 package x\n  2 \n  3 func f() int {\n- 4 \ta := 1\n- 5 \tb := 2\n- 6 \tc := 3\n+ 4 \ta := 10\n+ 5 \tb := 20\n+ 6 \tc := 30\n+ 7 \td := 40\n+ 8 \te := 50\n  9 \treturn a\n 10 }"}`

func editRow(e *env, id string) *ToolRow {
	r := e.row(id, "edit", `{"path":"a.go","edits":[{"oldText":"a := 1\n\tb := 2\n\tc := 3","newText":"a := 10\n\tb := 20\n\tc := 30\n\td := 40\n\te := 50"}]}`)
	r.Start()
	r.End("ok", false, 7, json.RawMessage(threeForFive))
	return r
}

func TestEditDiffGoldenUnifiedAt100AndSideBySideAt180(t *testing.T) {
	e := newEnv()
	for _, w := range []int{100, 180} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			out := plain(editRow(e, "e").Render(w, &e.st, true))
			for i, ln := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
				if ansi.StringWidth(ln) > w {
					t.Fatalf("row %d is %d wide at %d: %q", i, ansi.StringWidth(ln), w, ln)
				}
			}
			golden.RequireEqual(t, out)
		})
	}
}

func TestWideEditHeaderCountsAndSideBySideHasNumbersOnBothSides(t *testing.T) {
	e := newEnv()
	got := string(plain(editRow(e, "e").Render(180, &e.st, true)))
	if !strings.Contains(got, "+5 −3") {
		t.Errorf("header should say +5 −3:\n%s", got)
	}
	var paired string
	for _, ln := range strings.Split(got, "\n") {
		if strings.Contains(ln, "a := 1") && strings.Contains(ln, "a := 10") {
			paired = ln
		}
	}
	if paired == "" || !strings.Contains(paired, " 4 ") || strings.Index(paired, "a := 1 ") > strings.Index(paired, "a := 10") {
		t.Errorf("the old line sits left of the new one, both numbered:\n%s", got)
	}
	// 3 lines replaced by 5: two rows have an empty left side
	var emptyLeft int
	for _, ln := range strings.Split(got, "\n") {
		if strings.Contains(ln, "d := 40") || strings.Contains(ln, "e := 50") {
			if left, _, _ := strings.Cut(ln, "│ ·"); left != "" && strings.Contains(ln, " │ ") {
				emptyLeft++
			}
		}
	}
	if emptyLeft != 2 {
		t.Errorf("two added rows should have a blank old side:\n%s", got)
	}
}

func TestMultiEditCallCountsEveryEditAndSeparatesThemWithAGap(t *testing.T) {
	e := newEnv()
	r := e.row("m", "edit", `{"path":"a.go","edits":[{"oldText":"one","newText":"1"},{"oldText":"two\nthree","newText":"2"}]}`)
	r.Start()
	r.End("ok", false, 1, nil) // no diff from Pi: the call's own edits are shown
	got := string(plain(r.Render(80, &e.st, true)))
	if !strings.Contains(got, "+2 −3") || !strings.Contains(got, "…") {
		t.Errorf("two edits:\n%s", got)
	}
}

func TestWriteToANewFileIsLabelledAndEveryLineIsAdded(t *testing.T) {
	e := newEnv()
	r := e.row("w", "write", `{"path":"new.py","content":"def f():\n    return 1\n"}`)
	r.Start()
	r.SetBefore(false, "") // the app saw that the file did not exist
	r.End("Wrote 2 lines", false, 3, nil)
	got := string(plain(r.Render(80, &e.st, false)))
	if !strings.Contains(got, "new file · +2 −0") || !strings.Contains(got, "+def f():") || !strings.Contains(got, "+    return 1") {
		t.Errorf("new file:\n%s", got)
	}
	if strings.Contains(got, "-") && strings.Contains(strings.ReplaceAll(got, "−", ""), "\n│   -") {
		t.Errorf("a new file has no removed lines:\n%s", got)
	}
}

func TestWriteOverAnExistingFileShowsWhatChanged(t *testing.T) {
	e := newEnv()
	r := e.row("w", "write", `{"path":"a.py","content":"def f():\n    return 2\n\nprint(f())\n"}`)
	r.Start()
	r.SetBefore(true, "def f():\n    return 1\n")
	r.End("Wrote 4 lines", false, 3, nil)
	got := string(plain(r.Render(80, &e.st, false)))
	if strings.Contains(got, "new file") || !strings.Contains(got, "+3 −1") || !strings.Contains(got, "-    return 1") || !strings.Contains(got, "+    return 2") {
		t.Errorf("overwrite:\n%s", got)
	}
	// numbers on both sides follow the hunks
	if !strings.Contains(got, "2   -") || !strings.Contains(got, "  2 +") {
		t.Errorf("old and new numbers:\n%s", got)
	}
}

func TestWriteWithAnUnknownEarlierStateStillShowsTheContent(t *testing.T) {
	e := newEnv()
	r := e.row("w", "write", `{"path":"a.py","content":"x = 1\n"}`)
	r.Start()
	r.End("ok", false, 1, nil) // a loaded history: nothing was seen before the write
	got := string(plain(r.Render(80, &e.st, false)))
	if strings.Contains(got, "new file") || !strings.Contains(got, "x = 1") {
		t.Errorf("unknown state:\n%s", got)
	}
}

func TestHunkHeadersWithAndWithoutCountsAreNumberedFromTheirFirstLine(t *testing.T) {
	// each case is the text before and after, and "sign old new" for every line expected
	for _, tc := range []struct {
		before, after string
		want          []string
	}{
		{"a\n", "a\nb\n", []string{"  1 1", "+ - 2"}},                            // @@ -1 +1,2 @@
		{"a\nb\nc\n", "a\nB\nc\n", []string{"  1 1", "- 2 -", "+ - 2", "  3 3"}}, // @@ -1,3 +1,3 @@
		{"x\n", "y\n", []string{"- 1 -", "+ - 1"}},                               // @@ -1 +1 @@
	} {
		var got []string
		for _, l := range diffContents(tc.before, tc.after) {
			dash := func(s string) string {
				if s == "" {
					return "-"
				}
				return s
			}
			got = append(got, fmt.Sprintf("%c %s %s", l.Sign, dash(l.Old), dash(l.New)))
		}
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%q → %q:\n got %q\nwant %q", tc.before, tc.after, got, tc.want)
		}
	}
}

func TestLastTurnEditsListsAWriteWhoseBeforeAlreadyHoldsTheNewText(t *testing.T) {
	e := newEnv()
	w := NewToolRow("w", "write", e.clock, nil)
	w.SetArgs([]byte(`{"path":"fresh.txt","content":"one\ntwo\n"}`))
	w.SetBefore(true, "one\ntwo\n") // the app looked after Pi had written it
	w.Start()
	w.End("ok", false, 1, nil)
	got := LastTurnEdits([]Item{NewUser("u", "go"), w})
	if len(got) != 1 || got[0].Path != "fresh.txt" || got[0].Added != 0 || got[0].Removed != 0 || len(got[0].Lines) != 2 {
		t.Fatalf("got %+v, want fresh.txt listed with its two lines and no change", got)
	}
}

// One word changed on a line: only that word has a stronger background in the removed and in the
// added line, as in the diff viewer.
func TestEditRowHighlightsTheChangedWordsOnly(t *testing.T) {
	e := newEnv()
	r := e.row("w", "edit", `{"path":"a.go","edits":[{"oldText":"timeout: 30","newText":"timeout: 60"}]}`)
	r.Start()
	det := `{"diff":" 1 cfg := Config{\n- 2     timeout: 30\n+ 2     timeout: 60\n 3 }","firstChangedLine":2}`
	r.End("ok", false, 2, json.RawMessage(det))
	rows := r.Render(80, &e.st, true)
	bg := func(c color.Color) string {
		r, g, b, _ := diffview.Mix(c, e.st.T.Bg, 0.6).RGBA()
		return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
	}
	wordAdd, wordDel := bg(e.st.T.DiffAdd), bg(e.st.T.DiffDel)
	painted := func(row string) string { // the text that sits on a changed word's background
		var out strings.Builder
		on := false
		rs := []rune(row)
		for i := 0; i < len(rs); {
			if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
				j := i + 2
				for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
					j++
				}
				code := string(rs[i+2 : j])
				switch {
				case code == wordAdd || code == wordDel:
					on = true
				case strings.HasPrefix(code, "48;2;"): // the tint behind the whole line
					on = false
				case code == "49" || code == "" || code == "0":
					on = false
				}
				i = j + 1
				continue
			}
			if on {
				out.WriteRune(rs[i])
			}
			i++
		}
		return out.String()
	}
	var got []string
	for _, row := range rows {
		if p := painted(row); p != "" {
			got = append(got, p)
		}
	}
	if strings.Join(got, "|") != "30|60" {
		t.Fatalf("highlighted %q, want only 30 and 60:\n%s", got, strings.Join(rows, "\n"))
	}
}
