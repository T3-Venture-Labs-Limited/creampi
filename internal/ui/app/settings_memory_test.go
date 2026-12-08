package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
)

func memRig(t *testing.T) (*setRig, string) {
	t.Helper()
	r := newSetRig(t, true, `{"keep":1}`, ``)
	mem := t.TempDir()
	putFile(t, filepath.Join(mem, "MEMORY.md"), "# Memory\n\nThe user likes Lemon tea.\nPrefers short answers.\n")
	putFile(t, filepath.Join(mem, "SCRATCHPAD.md"), "- [ ] buy lemon\n")
	putFile(t, filepath.Join(mem, "daily", "2026-10-17.md"), "today: lemon tea again\nsecond line\n")
	old := time.Now().Add(-72 * time.Hour)
	for _, f := range []string{"MEMORY.md", "SCRATCHPAD.md", "daily/2026-10-17.md"} {
		_ = os.Chtimes(filepath.Join(mem, f), old, old)
	}
	r.m.mem.dir = mem
	r.be.canOverride = true
	r.be.file = "/s/one.jsonl"
	r.m.SetStateDir(t.TempDir())
	run(r.m, r.m.openSettings(setMemory))
	return r, mem
}

func dirSnapshot(d string) string {
	var b strings.Builder
	_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			info, _ := e.Info()
			c, _ := os.ReadFile(p)
			b.WriteString(p + info.ModTime().String() + string(c))
		}
		return nil
	})
	return b.String()
}

func TestMemoryTabListsFilesWithSizeAndAge(t *testing.T) {
	r, _ := memRig(t)
	got := r.labels()
	for _, want := range []string{"Memory injection | on", "MEMORY.md | long-term ·", "SCRATCHPAD.md | scratchpad ·", "daily/2026-10-17.md | daily ·"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestReadTodaysLogShowsTheWholeFileReadOnly(t *testing.T) {
	r, mem := memRig(t)
	before := dirSnapshot(mem)
	r.selectRowLabel(t, "daily/2026-10-17.md")
	r.press("enter")
	if r.m.pp == nil || r.m.pp.doc == nil || r.m.mode().Name != "MEMORY" {
		t.Fatalf("the reader should open: pp %v mode %q", r.m.pp, r.m.mode().Name)
	}
	txt := screen(r.m)
	if !strings.Contains(txt, "today: lemon tea again") || !strings.Contains(txt, "second line") || !strings.Contains(txt, "read-only") {
		t.Fatalf("%s", txt)
	}
	r.press("esc")
	if r.m.pp != nil || r.m.picker != "settings" {
		t.Fatalf("esc should return to Settings: pp %v picker %q", r.m.pp, r.m.picker)
	}
	if dirSnapshot(mem) != before {
		t.Fatal("viewing changed the memory folder")
	}
}

func TestSearchFindsLinesAcrossFilesAndOpensTheFileAtTheLine(t *testing.T) {
	r, mem := memRig(t)
	before := dirSnapshot(mem)
	run(r.m, r.mcpKeyCmdSlash(t))
	if r.m.followUp != "setinput" {
		t.Fatal("no search prompt")
	}
	typeText(r.m, "lemon")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drain(t, cmd)
	if r.m.picker != "memsearch" || len(r.m.mem.hits) != 3 {
		t.Fatalf("picker %q hits %+v", r.m.picker, r.m.mem.hits)
	}
	txt := screen(r.m)
	for _, want := range []string{"MEMORY.md:3", "SCRATCHPAD.md:1", "daily/2026-10-17.md:1"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in\n%s", want, txt)
		}
	}
	r.press("enter") // first hit: MEMORY.md line 3
	if r.m.pp == nil || r.m.pp.doc == nil || !strings.Contains(screen(r.m), "Lemon tea") {
		t.Fatalf("picker %q\n%s", r.m.picker, screen(r.m))
	}
	r.press("esc")
	if r.m.pp != nil || r.m.picker != "memsearch" {
		t.Fatalf("esc from a hit's file should return to the hits, got %q", r.m.picker)
	}
	r.press("esc")
	if r.m.picker != "settings" {
		t.Fatalf("got %q", r.m.picker)
	}
	if dirSnapshot(mem) != before {
		t.Fatal("searching changed the memory folder")
	}
}

func (r *setRig) mcpKeyCmdSlash(t *testing.T) tea.Cmd {
	t.Helper()
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	return cmd
}

func TestToggleWritesOnlyTheCreampiStateFile(t *testing.T) {
	r, mem := memRig(t)
	settingsBefore := r.userFile(t)
	memBefore := dirSnapshot(mem)
	r.selectRowLabel(t, "Memory injection")
	r.press("enter")
	if !r.m.memoryOff() || len(r.be.overrideCalls) == 0 {
		t.Fatalf("off=%v calls=%v", r.m.memoryOff(), r.be.overrideCalls)
	}
	if !strings.Contains(r.labels(), "Memory injection | paused for this session") {
		t.Fatalf("%s", r.labels())
	}
	if r.userFile(t) != settingsBefore || len(r.m.applying.pending) != 0 || dirSnapshot(mem) != memBefore {
		t.Fatal("the toggle changed settings, needs Apply, or touched the memory files")
	}
	r.press("enter")
	if r.m.memoryOff() {
		t.Fatal("did not resume")
	}
}

func TestToggleIsShownAsUnavailableForAnUnadjustableProvider(t *testing.T) {
	r, _ := memRig(t)
	no := false
	r.m.over.memory = MemoryState{Supported: &no, Shape: "unknown-shape"}
	r.m.refreshSettings()
	if !strings.Contains(r.labels(), "unavailable") {
		t.Fatalf("%s", r.labels())
	}
	r.selectRowLabel(t, "Memory injection")
	before := len(r.be.overrideCalls)
	r.press("enter")
	if len(r.be.overrideCalls) != before || !strings.Contains(r.m.toast, "can't be paused") {
		t.Fatalf("toast %q calls %v", r.m.toast, r.be.overrideCalls)
	}
}

func TestInjectedBlockIsShownWithSizeAndACutMarker(t *testing.T) {
	r, _ := memRig(t)
	if !strings.Contains(r.labels(), "Injected in the last request | nothing has been sent yet") {
		t.Fatalf("%s", r.labels())
	}
	r.be.injected = InjectedMemory{Block: &struct {
		Text     string `json:"text"`
		Chars    int    `json:"chars"`
		Cut      bool   `json:"cut"`
		Stripped bool   `json:"stripped"`
	}{Text: "## Memory\n\nLEMON-MARKER fact one\nfact two\n", Chars: 41, Cut: true}, Shape: "chat-messages"}
	run(r.m, r.m.loadMemory())
	if !strings.Contains(r.labels(), "41 chars · CUT by the injection limit") {
		t.Fatalf("%s", r.labels())
	}
	r.selectRowLabel(t, "Injected in the last request")
	r.press("enter")
	txt := screen(r.m)
	if r.m.pp == nil || !strings.Contains(txt, "injected memory · 41 chars · CUT") || !strings.Contains(txt, "LEMON-MARKER fact one") {
		t.Fatalf("%s", txt)
	}
}

func TestMemoryTabGolden(t *testing.T) {
	r, mem := memRig(t)
	r.m.mem.injected = InjectedMemory{Block: &struct {
		Text     string `json:"text"`
		Chars    int    `json:"chars"`
		Cut      bool   `json:"cut"`
		Stripped bool   `json:"stripped"`
	}{Text: "x", Chars: 1234}}
	r.m.mem.haveInj = true
	r.m.refreshSettings()
	r.selectRowLabel(t, "MEMORY.md")
	txt := strings.ReplaceAll(r.dialogText(t), mem, "<memory>")
	txt = regexp.MustCompile(`B · \d{4}-\d{2}-\d{2}`).ReplaceAllString(txt, "B · <date>") // the age depends on today
	txt = regexp.MustCompile(`B · \d+[mh] ago`).ReplaceAllString(txt, "B · <date>")
	var lines []string
	for _, ln := range strings.Split(txt, "\n") {
		if strings.Contains(ln, "<memory>") {
			ln = "│ read-only · <memory> │"
		}
		lines = append(lines, strings.TrimRight(ln, " "))
	}
	golden.RequireEqual(t, []byte(maskPathLines(strings.Join(lines, "\n"))))
}

// ---- the Memory window's right-hand pane ---------------

func TestHighlightingAFileShowsItsTextInThePaneWithoutOpeningAnything(t *testing.T) {
	r, mem := memRig(t)
	r.m.Resize(160, 46)
	before := dirSnapshot(mem)
	r.selectRowLabel(t, "MEMORY.md")
	txt := r.dialogText(t)
	for _, want := range []string{"MEMORY.md · read-only", "The user likes Lemon tea.", "Prefers short answers."} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q\n%s", want, txt)
		}
	}
	if r.m.picker != "settings" || r.m.dialogs.Len() != 1 {
		t.Fatal("nothing should have been opened")
	}
	r.selectRowLabel(t, "daily/2026-10-17.md")
	if !strings.Contains(r.dialogText(t), "today: lemon tea again") {
		t.Fatalf("the pane did not follow the highlight:\n%s", r.dialogText(t))
	}
	if dirSnapshot(mem) != before {
		t.Fatal("looking changed the memory folder")
	}
}

func TestMemoryPaneForTheSwitchAndTheInjectedBlock(t *testing.T) {
	r, _ := memRig(t)
	r.m.Resize(160, 46)
	r.selectRowLabel(t, "Memory injection")
	if !strings.Contains(r.dialogText(t), "Pause memory for this session") {
		t.Fatalf("\n%s", r.dialogText(t))
	}
	r.selectRowLabel(t, "Injected in the last request")
	if !strings.Contains(r.dialogText(t), "Nothing has been sent yet") {
		t.Fatalf("\n%s", r.dialogText(t))
	}
	r.be.injected = InjectedMemory{Block: &struct {
		Text     string `json:"text"`
		Chars    int    `json:"chars"`
		Cut      bool   `json:"cut"`
		Stripped bool   `json:"stripped"`
	}{Text: "## Memory\n\nINJECTED-MARKER fact", Chars: 30, Cut: true}}
	run(r.m, r.m.loadMemory())
	r.selectRowLabel(t, "Injected in the last request")
	txt := r.dialogText(t)
	if !strings.Contains(txt, "30 characters sent") || !strings.Contains(txt, "cut by pi-") || !strings.Contains(txt, "INJECTED-MARKER") {
		t.Fatalf("\n%s", txt)
	}
}

func TestMemoryPaneScrollsWithBrackets(t *testing.T) {
	r, mem := memRig(t)
	r.m.Resize(160, 46)
	var big []string
	for i := 0; i < 120; i++ {
		big = append(big, "note line "+strings.Repeat("x", 3))
	}
	big[119] = "THE LAST NOTE"
	putFile(t, filepath.Join(mem, "MEMORY.md"), strings.Join(big, "\n")+"\n")
	r.m.refreshSettings()
	r.selectRowLabel(t, "MEMORY.md")
	if strings.Contains(r.dialogText(t), "THE LAST NOTE") {
		t.Fatal("setup: the end should not fit")
	}
	for i := 0; i < 30; i++ {
		pressRun(r.m, "]")
	}
	if !strings.Contains(r.dialogText(t), "THE LAST NOTE") {
		t.Fatalf("] never reached the end:\n%s", r.dialogText(t))
	}
	pressRun(r.m, "[")
	if r.m.dialogs.Top().DetailScroll == 0 {
		t.Fatal("[ should scroll back up a little, not to the top")
	}
}

func TestMemoryWindowWithNoFilesExplainsHowMemoryIsKept(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.mem.dir = t.TempDir()
	r.m.Resize(160, 46)
	run(r.m, r.m.openSettings(setMemory))
	txt := r.dialogText(t)
	for _, want := range []string{"Nothing remembered yet", "MEMORY.md", "SCRATCHPAD.md", "daily/DATE.md", "Injected in the last request"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q\n%s", want, txt)
		}
	}
}
