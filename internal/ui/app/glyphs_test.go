package app

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func privateUse(s string) []rune {
	var out []rune
	for _, r := range s {
		if unicode.Is(unicode.Co, r) {
			out = append(out, r)
		}
	}
	return out
}

// toolsModel has a finished read and a finished bash call in the transcript.
func toolsModel(glyphs string) *Model {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.setGlyphSet(glyphs)
	m.Update(ev("tool_execution_start", `{"toolCallId":"r","toolName":"read","args":{"path":"main.go"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"r","toolName":"read","result":{"content":[{"type":"text","text":"package main"}]},"isError":false,"durationMs":2}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"b","toolName":"bash","args":{"command":"echo hi"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"b","toolName":"bash","result":{"content":[{"type":"text","text":"hi"}]},"isError":false,"durationMs":3}`))
	return m
}

func TestTheDefaultIconSetDrawsNoIconAnywhere(t *testing.T) {
	m := panelModel(160, 50, 3)
	m.sidebarShown, m.detailsOpen = true, false
	for _, c := range []struct{ name, text string }{{"the sidebar", withoutModeLine(screen(m))}, {"the tool rows", withoutModeLine(screen(toolsModel("")))}, {"the panel", withoutModeLine(screen(panelModel(100, 30, 3)))}} {
		if got := privateUse(c.text); len(got) != 0 {
			t.Errorf("%s: private-use characters %q with no set chosen", c.name, got)
		}
	}
	if theme.GlyphSet("").Name() != "unicode" || theme.GlyphSet("something else").Name() != "unicode" {
		t.Error("anything but nerd is unicode")
	}
	if theme.GlyphSet("unicode").Tool("read") != "" || theme.GlyphSet("unicode").Section("Changes") != "" {
		t.Error("the unicode set has no kind icons")
	}
}

// withoutModeLine is a screen without its bottom row, which has its own glyph setting (powerline arrows).
func withoutModeLine(screen string) string {
	rows := strings.Split(screen, "\n")
	return strings.Join(rows[:len(rows)-1], "\n")
}

func TestNerdShowsEachToolsOwnIconAndTheSameStatusMark(t *testing.T) {
	plain, nerd := toolsModel("unicode"), toolsModel("nerd")
	pl := strings.Split(screen(plain), "\n")
	nl := strings.Split(screen(nerd), "\n")
	find := func(rows []string, sub string) string {
		for _, r := range rows {
			if strings.Contains(r, sub) {
				return r
			}
		}
		t.Fatalf("no row with %q in\n%s", sub, strings.Join(rows, "\n"))
		return ""
	}
	g := theme.GlyphSet("nerd")
	for _, c := range []struct{ tool, row string }{{"read", "read"}, {"bash", "echo hi"}} {
		p, n := find(pl, c.row), find(nl, c.row)
		if !strings.Contains(n, g.Tool(c.tool)) || strings.Contains(p, g.Tool(c.tool)) {
			t.Errorf("%s: the icon is in the nerd row only:\nunicode %q\nnerd    %q", c.tool, p, n)
		}
		if !strings.Contains(p, "✓") || !strings.Contains(n, "✓") {
			t.Errorf("%s: the same status mark in both sets:\n%q\n%q", c.tool, p, n)
		}
	}
	if g.Tool("read") == g.Tool("bash") || g.Tool("read") == "" {
		t.Error("each kind has its own icon")
	}
	if g.Tool("a-tool-nobody-heard-of") == "" {
		t.Error("an unknown tool gets the default icon")
	}
	golden.RequireEqual(t, []byte(screen(nerd)))
}

func TestCopyingAToolRowGivesTheSameTextInBothSets(t *testing.T) {
	for _, keys := range [][]string{{"Y"}, {"y", "y"}, {"V", "y"}} {
		var got []string
		for _, set := range []string{"unicode", "nerd"} {
			m := toolsModel(set)
			var copied string
			m.copier = clip.Copier{
				LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
				Run:      func(_ string, _ []string, in string) error { copied = in; return nil },
			}
			m.Render()
			pressRun(m, "tab")
			pressRun(m, "K") // the entry above the last: the read call
			for _, k := range keys {
				pressRun(m, k)
			}
			if len(privateUse(copied)) != 0 {
				t.Errorf("%v in %s: an icon was copied: %q", keys, set, copied)
			}
			got = append(got, copied)
		}
		// the elapsed time is right-aligned, so under nerd (whose icon takes two columns) it sits two
		// columns nearer: the words are the same, with two fewer spaces before the time
		if a, b := strings.Fields(got[0]), strings.Fields(got[1]); strings.Join(a, " ") != strings.Join(b, " ") || len(a) == 0 {
			t.Errorf("%v: unicode copied %q, nerd copied %q", keys, got[0], got[1])
		}
		if keys[0] == "Y" && got[0] != got[1] {
			t.Errorf("Y copies the entry as it is, byte for byte: %q vs %q", got[0], got[1])
		}
	}
}

func TestTheCursorNeverLandsOnAnIconOrBeforeIt(t *testing.T) {
	m := toolsModel("nerd")
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "K")
	pressRun(m, "0")
	for i := 0; i < 30; i++ {
		c, ok := m.list.Cursor()
		if !ok {
			t.Fatal("no cursor")
		}
		tl, _ := m.list.TextLineAt(c.Idx, c.Line)
		if c.Col < tl.Start || c.Col > tl.End {
			t.Fatalf("step %d: the cursor is at column %d, outside the text %d..%d", i, c.Col, tl.Start, tl.End)
		}
		if line := m.list.TextOf(c.Idx, c.Line); len(privateUse(line)) != 0 {
			t.Fatalf("an icon is part of the text: %q", line)
		}
		pressRun(m, "l")
	}
	// and the text of the line begins at the status mark, with the icon outside it
	c, _ := m.list.Cursor()
	if text := m.list.TextOf(c.Idx, c.Line); !strings.HasPrefix(text, "✓ ") {
		t.Errorf("the text starts at the status mark: %q", text)
	}
}

func TestNerdSidebarGoldenAtBothWidths(t *testing.T) {
	for _, w := range []int{140, 160} { // sidebars 32 and 58 wide
		t.Run(fmt.Sprint(w), func(t *testing.T) { nerdSidebar(t, w) })
	}
}

func nerdSidebar(t *testing.T, w int) {
	{
		m := panelModel(w, 50, 34)
		m.sidebarShown, m.detailsOpen = true, false
		m.setGlyphSet("nerd")
		side := sidebar.Render(m.sideData(), m.Layout().Sidebar.Dx(), 50, &m.styles)
		out := screenOf(side)
		for _, title := range []string{"Changes", "Diagnostics", "Skills", "Status"} {
			ic := theme.GlyphSet("nerd").Section(title)
			if ic == "" || !strings.Contains(out, ic+" "+title) {
				t.Errorf("%d wide: %s has its icon before it:\n%s", w, title, out)
			}
		}
		for i, ln := range strings.Split(out, "\n") {
			if got := ansiWidth(ln); got > m.Layout().Sidebar.Dx() {
				t.Errorf("%d wide: row %d is %d wide: %q", w, i, got, ln)
			}
		}
		golden.RequireEqual(t, []byte(out))
	}
}

func TestTheIconsRowChangesTheSetAtOnceAndIsSavedToCreampisConfig(t *testing.T) {
	r, cfg := cfgRig(t)
	if r.m.glyphSet != "" && r.m.glyphSet != "unicode" {
		t.Fatalf("the default: %q", r.m.glyphSet)
	}
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Icons")
	if !strings.Contains(r.dialogText(t), "unicode") {
		t.Fatalf("the row shows the current set:\n%s", r.dialogText(t))
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.press("down", "enter") // unicode, nerd
	if r.m.glyphSet != "nerd" || r.m.styles.Glyphs.Name() != "nerd" {
		t.Fatalf("the set changes at once: %q", r.m.glyphSet)
	}
	for i := 0; i < 5 && config.Load(cfg).Glyphs == ""; i++ {
		r.drainCmd(r.m.saveConfig(func(*config.File) {}))
	}
	if got := config.Load(cfg); got.Glyphs != "nerd" {
		t.Fatalf("config %+v", got)
	}
	// a config with the key sets it at start
	m := newModel(&fakeBackend{})
	m.loadConfigFrom(cfg)
	if m.glyphSet != "nerd" || m.styles.Glyphs.Name() != "nerd" {
		t.Errorf("the saved choice applies at start: %q", m.glyphSet)
	}
	// and a theme change keeps the set
	m.applyTheme(theme.Charm())
	if m.styles.Glyphs.Name() != "nerd" {
		t.Error("switching theme dropped the icon set")
	}
}

func screenOf(s string) string { return ansi.Strip(s) }
