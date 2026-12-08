package app

import (
	"image"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// ---- extension status entries go with the session facts ----

func setStatusEntry(m *Model, key, text string) {
	m.Update(ev("extension_ui_request", `{"id":"s","method":"setStatus","statusKey":"`+key+`","statusText":"`+text+`"}`))
}

func clearStatusEntry(m *Model, key string) {
	m.Update(ev("extension_ui_request", `{"id":"s","method":"setStatus","statusKey":"`+key+`"}`))
}

// statusModel is a chat with ponytail, pi-lens and Langfuse entries.
func statusModel(w, h int) *Model {
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	m.SetCwd("/home/u/creampi")
	m.home = "/home/u"
	m.list.Append(chat.NewUser("u0", "hello"))
	setStatusEntry(m, "ponytail", "🐴 ponytail: full")
	setStatusEntry(m, "pi-lens-lsp", "LSP Active: gopls")
	setStatusEntry(m, "langfuse", "langfuse ✓")
	return m
}

func TestStatusEntriesAreInTheSidebarAndNotOnTheStatusLine(t *testing.T) {
	m := statusModel(140, 40)
	side := sideText(m)
	i := strings.Index(side, "Status")
	if i < 0 {
		t.Fatalf("no Status section:\n%s", side)
	}
	rest := side[i:]
	p, l, f := strings.Index(rest, "ponytail: full"), strings.Index(rest, "LSP Active: gopls"), strings.Index(rest, "langfuse ✓")
	if p < 0 || l < p || f < l {
		t.Fatalf("the three entries should follow in arrival order:\n%s", side)
	}
	if strings.Contains(side[:i], "model") || strings.Contains(side[:i], "ponytail") {
		t.Fatalf("Status has no model card above it:\n%s", side)
	}
	if lay := m.Layout(); !lay.Status.Empty() {
		t.Fatalf("a status line (%v) is reserved for entries that are not drawn there", lay.Status)
	}
	if got := ansi.Strip(m.statusRegion(image.Rect(0, 0, 140, 1))); got != "" {
		t.Fatalf("status line %q", got)
	}
}

func TestStatusLineKeepsCreampisOwnStateWhileEntriesMove(t *testing.T) {
	m := statusModel(140, 40)
	m.working = true
	if !m.Layout().Status.Empty() {
		t.Fatal("a busy turn alone must not reserve a row above the prompt")
	}
	m.showToast("copied")
	got := ansi.Strip(m.statusRegion(image.Rect(0, 0, 140, 1)))
	if strings.Contains(got, "working") || !strings.Contains(got, "copied") || strings.Contains(got, "ponytail") || strings.Contains(got, "langfuse") || strings.Contains(got, "LSP") {
		t.Fatalf("status line %q", got)
	}
	if m.Layout().Status.Empty() {
		t.Fatal("a toast still gets its row")
	}
}

func TestSubagentSlashProgressMovesWithTheOtherEntries(t *testing.T) {
	m := statusModel(140, 40)
	setStatusEntry(m, "subagent-slash", "2 tools | ctrl+o live detail")
	if !strings.Contains(sideText(m), "2 tools | ctrl+o live detail") {
		t.Fatalf("\n%s", sideText(m))
	}
	if strings.Contains(ansi.Strip(m.statusRegion(image.Rect(0, 0, 140, 1))), "live detail") {
		t.Fatal("still on the status line")
	}
}

func TestLspStatusInTheSidebarHasNoColourCodesAndWarnsWhenAServerFailed(t *testing.T) {
	m := statusModel(140, 40)
	setStatusEntry(m, "pi-lens-lsp", "\x1b[38;2;80;200;120mLSP Active: gopls\x1b[39m")
	lines := sidebarLines(m)
	if strings.Contains(lines, "38;2;80;200;120") || !strings.Contains(ansi.Strip(lines), "LSP Active: gopls") {
		t.Fatalf("colour codes reached the sidebar: %q", lines)
	}
	if strings.Contains(lines, m.styles.Warn.Render("  LSP Active: gopls")) {
		t.Fatal("a healthy server is not a warning")
	}
	setStatusEntry(m, "pi-lens-lsp", "LSP Failed: gopls")
	if !strings.Contains(sidebarLines(m), m.styles.Warn.Render("  LSP Failed: gopls")) {
		t.Fatalf("a failed server is drawn in the warning colour: %q", sidebarLines(m))
	}
}

func sidebarLines(m *Model) string { return m.sidebarRegion(image.Rect(0, 0, 34, 50)) }

func TestAClearedStatusEntryDisappears(t *testing.T) {
	m := statusModel(140, 40)
	clearStatusEntry(m, "langfuse")
	if side := sideText(m); strings.Contains(side, "langfuse") || !strings.Contains(side, "ponytail") {
		t.Fatalf("\n%s", side)
	}
	clearStatusEntry(m, "ponytail")
	clearStatusEntry(m, "pi-lens-lsp")
	if side := sideText(m); strings.Contains(side, "Status") {
		t.Fatalf("an empty section is not drawn:\n%s", side)
	}
}

// ---- the details panel and the start screen (task 2.2) ----

func headerAt(m *Model, w int) string {
	m.Resize(w, 40)
	m.sidebarShown = false
	return ansi.Strip(m.headerRegion(image.Rect(0, 0, w, 1)))
}

func TestHeaderNeverShowsTheStatusEntries(t *testing.T) {
	for _, w := range []int{70, 100, 160} {
		m := statusModel(w, 40)
		got := headerAt(m, w)
		for _, bad := range []string{"ponytail", "LSP", "langfuse"} {
			if strings.Contains(got, bad) {
				t.Fatalf("width %d: the header shows %q: %q", w, bad, got)
			}
		}
		if !strings.Contains(got, "ctrl+d open") {
			t.Fatalf("width %d: %q", w, got)
		}
	}
}

func TestEveryStatusEntryLooksAlike(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	// ponytail's own text: an accent dot, the horse, a muted label, a text-coloured value
	setStatusEntry(m, "ponytail", `\u001b[38;2;1;2;3m●\u001b[39m 🐴 \u001b[2mponytail: \u001b[22m⚡ FULL`)
	setStatusEntry(m, "pi-lens-lsp", "LSP Active: gopls")
	setStatusEntry(m, "langfuse", "langfuse ✓")
	var got []string
	for _, e := range m.statusEntries() {
		got = append(got, e.text)
	}
	if want := []string{"ponytail: ⚡ FULL", "LSP Active: gopls", "langfuse ✓"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("entries %q", got)
	}
	// ponytail switched off by an inactive marker alone is still a plain line, not a dot
	setStatusEntry(m, "ponytail", "○ 🐴 ponytail: 🌿 LITE")
	if e := m.statusEntries()[0]; e.text != "ponytail: 🌿 LITE" {
		t.Fatalf("%q", e.text)
	}
	side := sidebarLines(m)
	for _, line := range strings.Split(side, "\n") {
		if strings.Contains(ansi.Strip(line), "ponytail") && (strings.Contains(ansi.Strip(line), "●") || strings.Contains(ansi.Strip(line), "○") || strings.Contains(line, "🐴")) {
			t.Fatalf("a marker is left: %q", line)
		}
	}
	// the three lines start in the same column and in the same colour
	var starts []int
	for _, line := range strings.Split(side, "\n") {
		pl := ansi.Strip(line)
		for _, k := range []string{"ponytail", "LSP Active", "langfuse"} {
			if i := strings.Index(pl, k); i >= 0 {
				starts = append(starts, ansi.StringWidth(pl[:i]))
				if !strings.Contains(line, m.styles.Subtle.Render("  "+strings.TrimSpace(pl))) {
					t.Fatalf("%q is not in the subtle colour: %q", k, line)
				}
			}
		}
	}
	if len(starts) != 3 || starts[0] != starts[1] || starts[1] != starts[2] {
		t.Fatalf("start columns %v", starts)
	}
}

func TestDetailsPanelShowsTheStatusEntriesOnOneLineWithTheVersion(t *testing.T) {
	m := statusModel(100, 40)
	m.sidebarShown = false
	m.detailsOpen = true
	out := ansi.Strip(m.detailsRegion(image.Rect(0, 0, 100, 10)))
	var line string
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "ponytail: full") {
			line = ln
		}
	}
	if !strings.Contains(line, "creampi v") || !strings.Contains(line, "ponytail: full") || !strings.Contains(line, "LSP Active: gopls") || !strings.Contains(line, "langfuse ✓") {
		t.Fatalf("the entries are on one line, with the version and profile:\n%s", out)
	}
	if strings.Contains(out, "Status") {
		t.Fatalf("the panel has no Status column:\n%s", out)
	}
	golden.RequireEqual(t, []byte(out))
	if strings.Contains(strings.Split(out, "\n")[0], "ponytail") {
		t.Fatal("the upper band does not carry the entries")
	}
}

func TestStartScreenShowsTheEntriesUnderTheFolder(t *testing.T) {
	m := landingModel(150, 44)
	setStatusEntry(m, "ponytail", "🐴 ponytail: full")
	setStatusEntry(m, "langfuse", "langfuse ✓")
	lines := strings.Split(ansi.Strip(screen(m)), "\n")
	folder, status := -1, -1
	for i, ln := range lines {
		if strings.Contains(ln, "/home/u/creampi") {
			folder = i
		}
		if strings.Contains(ln, "ponytail: full · langfuse ✓") {
			status = i
		}
	}
	if folder < 0 || status != folder+1 {
		t.Fatalf("folder line %d status line %d\n%s", folder, status, strings.Join(lines, "\n"))
	}
}
