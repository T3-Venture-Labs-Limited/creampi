package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// longMemory is one memory of 300 characters on a single line, each word numbered so none can hide.
func longMemory() (text string, words []string) {
	for i := 0; len(strings.Join(words, " ")) < 300; i++ {
		words = append(words, fmt.Sprintf("remember%03d", i))
	}
	return strings.Join(words, " "), words
}

func TestALongMemoryLineIsWrappedWithEveryWordAndNoEllipsis(t *testing.T) {
	r, mem := memRig(t)
	text, words := longMemory()
	putFile(t, filepath.Join(mem, "daily", "2026-10-18.md"), text+"\n")
	r.m.Resize(150, 44)
	run(r.m, r.m.openSettings(setMemory))
	r.selectRowLabel(t, "daily/2026-10-18.md")
	r.press("enter")
	if r.m.pp == nil || r.m.pp.doc == nil {
		t.Fatal("the reader did not open")
	}
	_, plain := r.m.popupLines(max(r.m.w-2-4, 10)) // the lines the reader draws, at its width
	flat := strings.Join(strings.Fields(strings.Join(plain, " ")), " ")
	for _, w := range words {
		if !strings.Contains(flat, w) {
			t.Fatalf("%q is missing from the reader:\n%s", w, strings.Join(plain, "\n"))
		}
	}
	rows := 0
	for _, ln := range plain {
		if strings.Contains(ln, "remember") {
			rows++
		}
		if strings.Contains(ln, "…") {
			t.Errorf("a row ends in an ellipsis: %q", ln)
		}
	}
	if rows < 2 {
		t.Errorf("a 300-character line over a 150-column window is wrapped over several rows, got %d:\n%s", rows, strings.Join(plain, "\n"))
	}
	if !strings.Contains(screen(r.m), "remember000") {
		t.Error("and the first words are on screen")
	}
}

func TestASearchHitOpensTheReaderAtItsLine(t *testing.T) {
	r, mem := memRig(t)
	var lines []string
	for i := 1; i <= 80; i++ {
		lines = append(lines, fmt.Sprintf("filler line number %d about nothing in particular", i))
	}
	lines[59] = "the timeout is 30 seconds, said the hit"
	putFile(t, filepath.Join(mem, "daily", "2026-10-19.md"), strings.Join(lines, "\n")+"\n")
	r.m.Resize(120, 30)
	run(r.m, r.m.openSettings(setMemory))
	run(r.m, r.mcpKeyCmdSlash(t))
	typeText(r.m, "timeout")
	_, cmd := r.m.Update(keyPress("enter"))
	r.drain(t, cmd)
	if r.m.picker != "memsearch" || len(r.m.mem.hits) != 1 {
		t.Fatalf("picker %q hits %+v", r.m.picker, r.m.mem.hits)
	}
	r.press("enter")
	out := screen(r.m)
	if !strings.Contains(out, "the timeout is 30 seconds, said the hit") {
		t.Fatalf("the reader should open at the hit's line, which is not on screen:\n%s", out)
	}
	if strings.Contains(out, "filler line number 2 ") {
		t.Errorf("the top of the file is shown, not the hit:\n%s", out)
	}
}

func TestSearchInsideAFileCountsMatchesAndMovesToTheNext(t *testing.T) {
	r, mem := memRig(t)
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("plain line %d", i))
	}
	lines[4], lines[29], lines[54] = "first banana here", "second banana here", "third banana here"
	putFile(t, filepath.Join(mem, "daily", "2026-10-20.md"), strings.Join(lines, "\n")+"\n")
	r.m.Resize(120, 24)
	run(r.m, r.m.openSettings(setMemory))
	r.selectRowLabel(t, "daily/2026-10-20.md")
	r.press("enter")
	r.press("/")
	typeText(r.m, "banana")
	r.press("enter")
	if out := screen(r.m); !strings.Contains(out, "/banana (3)") || !strings.Contains(out, "first banana here") {
		t.Fatalf("three matches, at the first:\n%s", out)
	}
	for _, want := range []string{"second banana here", "third banana here", "first banana here"} {
		r.press("n")
		if out := screen(r.m); !strings.Contains(out, want) {
			t.Fatalf("n should move to %q:\n%s", want, out)
		}
	}
}

func TestTheReaderFitsA40By10Terminal(t *testing.T) {
	r, _ := memRig(t)
	r.selectRowLabel(t, "MEMORY.md")
	r.press("enter")
	r.m.Resize(40, 10)
	rows := strings.Split(r.m.Render(), "\n")
	if len(rows) != 10 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, ln := range rows {
		if w := ansi.StringWidth(ln); w > 40 {
			t.Errorf("row %d is %d wide", i, w)
		}
	}
	out := screen(r.m)
	if !strings.Contains(out, "esc close") {
		t.Errorf("the way out shows:\n%s", out)
	}
	golden.RequireEqual(t, []byte(out))
}

func TestTheReaderShowsTheInjectedBlockAndRawTextWithR(t *testing.T) {
	r, _ := memRig(t)
	r.be.injected = InjectedMemory{Block: &struct {
		Text     string `json:"text"`
		Chars    int    `json:"chars"`
		Cut      bool   `json:"cut"`
		Stripped bool   `json:"stripped"`
	}{Text: "## Memory\n\n**bold fact** about tea", Chars: 34}, Shape: "chat-messages"}
	run(r.m, r.m.loadMemory())
	r.selectRowLabel(t, "Injected in the last request")
	r.press("enter")
	_, plain := r.m.popupLines(max(r.m.w-2-4, 10))
	if got := strings.Join(plain, "\n"); strings.Contains(got, "**") || !strings.Contains(got, "bold fact about tea") {
		t.Fatalf("Markdown is rendered:\n%s", got)
	}
	r.press("r")
	_, plain = r.m.popupLines(max(r.m.w-2-4, 10))
	if got := strings.Join(plain, "\n"); !strings.Contains(got, "**bold fact** about tea") {
		t.Fatalf("r shows the text as it is:\n%s", got)
	}
}

func TestQuotingFromTheReaderPutsTheTextInThePromptAndClosesTheMemoryWindows(t *testing.T) {
	r, _ := memRig(t)
	r.selectRowLabel(t, "MEMORY.md")
	r.press("enter")
	r.press("enter")
	if r.m.pp != nil || r.m.dialogs.Len() != 0 || r.m.picker == "settings" {
		t.Fatalf("the reader and the Memory window should be gone: pp %v dialogs %d picker %q", r.m.pp, r.m.dialogs.Len(), r.m.picker)
	}
	if r.m.focus != keys.Editor || !strings.Contains(r.m.ed.Value(), "> The user likes Lemon tea.") {
		t.Fatalf("focus %v prompt %q", r.m.focus, r.m.ed.Value())
	}
}

func TestYInTheReaderCopiesTheFilesPath(t *testing.T) {
	r, mem := memRig(t)
	var got string
	r.m.copier = copierInto(&got)
	r.selectRowLabel(t, "MEMORY.md")
	r.press("enter")
	r.press("Y")
	if got != filepath.Join(mem, "MEMORY.md") {
		t.Errorf("copied %q", got)
	}
}

func TestNothingIsWrittenWhenEveryMemoryFileIsOpenedSearchedAndClosed(t *testing.T) {
	r, mem := memRig(t)
	before := dirSnapshot(mem)
	for _, name := range []string{"MEMORY.md", "SCRATCHPAD.md", "daily/2026-10-17.md"} {
		r.selectRowLabel(t, name)
		r.press("enter")
		r.press("/")
		typeText(r.m, "lemon")
		r.press("enter")
		r.press("n")
		r.press("y") // copy
		r.press("esc")
		r.press("esc")
		if r.m.pp != nil || r.m.picker != "settings" {
			t.Fatalf("%s: pp %v picker %q", name, r.m.pp, r.m.picker)
		}
	}
	run(r.m, r.mcpKeyCmdSlash(t))
	typeText(r.m, "lemon")
	_, cmd := r.m.Update(keyPress("enter"))
	r.drain(t, cmd)
	r.press("enter")
	r.press("esc")
	r.press("esc")
	if after := dirSnapshot(mem); after != before {
		t.Fatalf("opening, searching and closing changed the memory folder:\n%s\n---\n%s", before, after)
	}
}

// ---- what the Memory tab says about what is stored and what was sent ----

func TestTheMemoryTabSaysHowManyFilesAndHowLarge(t *testing.T) {
	r, mem := memRig(t)
	for _, f := range []string{"MEMORY.md", "SCRATCHPAD.md", "daily/2026-10-17.md"} {
		_ = os.Remove(filepath.Join(mem, f))
	}
	putFile(t, filepath.Join(mem, "MEMORY.md"), strings.Repeat("a", 1000)+"\n")
	putFile(t, filepath.Join(mem, "SCRATCHPAD.md"), strings.Repeat("b", 2047)+"\n")
	run(r.m, r.m.openSettings(setMemory))
	if got := r.labels(); !strings.Contains(got, "Memory files · 2 files · 3.0 KB") && !strings.Contains(r.dialogText(t), "Memory files · 2 files · 3.0 KB") {
		t.Fatalf("two files of 3 KB in all:\n%s\n%s", got, r.dialogText(t))
	}
	if byteSize(812) != "812 B" || byteSize(3072) != "3.0 KB" || byteSize(1<<20+1<<19) != "1.5 MB" {
		t.Errorf("sizes: %s %s %s", byteSize(812), byteSize(3072), byteSize(1<<20+1<<19))
	}
}

func TestTheMemoryTabSaysNothingHasBeenSentYetBeforeTheFirstTurn(t *testing.T) {
	r, _ := memRig(t)
	r.m.exts = []pi.Extension{{Name: "pi-memory"}}
	r.be.injected = InjectedMemory{} // the companion has seen no request: no shape
	run(r.m, r.m.loadMemory())
	if got := r.dialogText(t); !strings.Contains(got, "nothing has been sent yet") {
		t.Fatalf("\n%s", got)
	}
}

func TestTheMemoryTabNamesAMissingCompanionAndDoesNotSayNothingWasSent(t *testing.T) {
	r, _ := memRig(t)
	r.be.injectedErr = bridge.ErrNoBridge
	run(r.m, r.m.loadMemory())
	got := r.dialogText(t)
	if !strings.Contains(got, "needs the companion extension") {
		t.Fatalf("\n%s", got)
	}
	if strings.Contains(got, "nothing has been sent") || strings.Contains(got, "none in the last request") {
		t.Fatalf("without the companion nothing can be said about what was sent:\n%s", got)
	}
	r.m.Resize(160, 46)
	r.selectRowLabel(t, "Injected in the last request")
	if got := r.dialogText(t); !strings.Contains(got, "companion extension is needed") {
		t.Fatalf("the side pane says it too:\n%s", got)
	}
}

func TestTheMemoryTabNamesAMissingPiMemory(t *testing.T) {
	r, _ := memRig(t)
	r.m.exts = []pi.Extension{{Name: "some-other-extension"}}
	r.be.injected = InjectedMemory{Shape: "chat-messages"} // a request was made, and carried no memory
	run(r.m, r.m.loadMemory())
	if got := r.dialogText(t); !strings.Contains(got, "pi-memory is not loaded") || strings.Contains(got, "nothing has been sent") {
		t.Fatalf("\n%s", got)
	}
	r.m.exts = []pi.Extension{{Name: "pi-memory"}}
	r.m.refreshSettings()
	if got := r.dialogText(t); !strings.Contains(got, "none in the last request") {
		t.Fatalf("with pi-memory loaded and nothing in the request:\n%s", got)
	}
}

func TestMemoryTabGoldensAt150x44And100x30(t *testing.T) {
	for _, sz := range [][2]int{{150, 44}, {100, 30}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			r, mem := memRig(t)
			r.m.Resize(sz[0], sz[1])
			r.m.exts = []pi.Extension{{Name: "pi-memory"}}
			r.be.injected = InjectedMemory{}
			run(r.m, r.m.loadMemory())
			r.selectRowLabel(t, "MEMORY.md")
			out := strings.ReplaceAll(r.dialogText(t), mem, "<memory>")
			out = memAgeRE.ReplaceAllString(out, "B · <date>")
			golden.RequireEqual(t, []byte(maskPathLines(out)))
		})
	}
}

var memAgeRE = regexp.MustCompile(`B · (\d{4}-\d{2}-\d{2}|\d+[mh] ago|just now)`)

// copierInto is a clipboard that keeps the last text copied.
func copierInto(into *string) clip.Copier {
	return clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { *into = in; return nil },
	}
}
