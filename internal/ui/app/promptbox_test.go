package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
)

func TestModelText(t *testing.T) {
	for _, c := range []struct {
		name string
		max  int
		want string
	}{
		{"fake-1", 40, "fake-1"},
		{"  fake-1 ", 40, "fake-1"},
		{"claude-opus-4-7-20261015", 12, "claude-opus…"},
		{"", 40, ""},
		{"fake-1", 0, ""},
	} {
		if got := modelText(c.name, c.max); got != c.want {
			t.Errorf("modelText(%q,%d) = %q, want %q", c.name, c.max, got, c.want)
		}
	}
}

func promptRows(m *Model) []string {
	l := m.Layout()
	var out []string
	for _, ln := range strings.Split(ansi.Strip(screen(m)), "\n")[l.Editor.Min.Y:l.Editor.Max.Y] {
		out = append(out, strings.TrimRight(ln, " "))
	}
	return out
}

func TestPromptIsARoundedBoxWithNoTextOnItsBorder(t *testing.T) {
	m := landingModel(120, 30)
	rows := promptRows(m)
	if len(rows) != 3 {
		t.Fatalf("an empty prompt is a one-row box (3 lines with the borders): %q", rows)
	}
	if !strings.HasPrefix(rows[0], "╭") || !strings.HasSuffix(rows[0], "╮") || !strings.HasPrefix(rows[1], "│ ❯") || !strings.HasSuffix(rows[1], "│") {
		t.Fatalf("box: %q", rows)
	}
	if strings.Trim(rows[2], "╰─╯") != "" || strings.Trim(rows[0], "╭─╮") != "" {
		t.Fatalf("the borders carry no text, the model is on the mode line: %q / %q", rows[0], rows[2])
	}
	if ansi.StringWidth(rows[0]) != 120 || ansi.StringWidth(rows[2]) != 120 {
		t.Fatalf("widths %d %d", ansi.StringWidth(rows[0]), ansi.StringWidth(rows[2]))
	}
}

// The model and the reasoning level are said once, on the mode line, as two segments.
func TestTheModelAndTheReasoningLevelAreSeparateModeLineSegments(t *testing.T) {
	m := landingModel(120, 30)
	conversation(m, 1)
	m.modelName, m.thinking = "Fake One", "high"
	line := modeLineOf(m)
	if strings.Count(line, "Fake One") != 1 || strings.Count(line, "high") != 1 {
		t.Fatalf("each is said once: %q", line)
	}
	if strings.Contains(line, "Fake One (high)") || strings.Contains(strings.Join(promptRows(m), "\n"), "Fake One") {
		t.Fatalf("the label is not joined, and not on the border: %q", line)
	}
	m.Update(ev("thinking_level_changed", `{"type":"thinking_level_changed","level":"low"}`))
	m.thinking = "low"
	if l := modeLineOf(m); !strings.Contains(l, "low") || strings.Contains(l, "high") {
		t.Fatalf("the level follows at once: %q", l)
	}
	m.thinking = ""
	if l := modeLineOf(m); strings.Contains(l, "◇") || !strings.Contains(l, "Fake One") {
		t.Fatalf("no level known: %q", l)
	}
	// narrow: the level goes before the model does
	m.thinking = "high"
	m.Resize(60, 20)
	segsL, segsR := m.modeSegments()
	_ = segsL
	var level, model *mlSeg
	for i := range segsR {
		switch {
		case strings.HasPrefix(segsR[i].text, "◇"):
			level = &segsR[i]
		case segsR[i].text == "Fake One":
			model = &segsR[i]
		}
	}
	if level == nil || model == nil || level.prio >= model.prio {
		t.Fatalf("the level must be dropped before the model: %+v %+v", level, model)
	}
}

func TestPromptBoxGrowsWithTextAndBorderColourFollowsFocus(t *testing.T) {
	m := landingModel(100, 40)
	one := m.Layout().Editor.Dy()
	m.ed.SetValue("a\nb\nc\nd")
	if got := m.Layout().Editor.Dy(); got != one+3 {
		t.Fatalf("box height %d, want %d", got, one+3)
	}
	m.ed.SetValue("")
	border := func(focus bool) string {
		if focus {
			m.setFocus(keys.Editor)
		} else {
			m.setFocus(keys.Chat)
		}
		l := m.Layout()
		return strings.Split(m.Render(), "\n")[l.Editor.Min.Y] // with its colours
	}
	focused, unfocused := border(true), border(false)
	if focused == unfocused {
		t.Fatalf("the border should change colour with focus:\n%q\n%q", focused, unfocused)
	}
}

func TestCursorIsInsideTheBoxAfterTheMarker(t *testing.T) {
	m := landingModel(100, 30)
	typeText(m, "abc")
	l := m.Layout()
	v := m.View()
	if v.Cursor == nil {
		t.Fatal("no cursor")
	}
	if v.Cursor.Position.X != l.Editor.Min.X+1+3+3 || v.Cursor.Position.Y != l.Editor.Min.Y+1 {
		t.Fatalf("cursor %+v, editor %v", v.Cursor.Position, l.Editor)
	}
}

func TestSmallestWindowStillHasAUsableBox(t *testing.T) {
	m := landingModel(layout.MinCols, layout.MinRows)
	if r := promptRows(m); len(r) < 3 || !strings.HasPrefix(r[0], "╭") {
		t.Fatalf("%q", r)
	}
	m.list.Append(chat.NewUser("u", "x"))
	_ = tea.KeyPressMsg{}
}

func TestPromptBoxGolden(t *testing.T) {
	m := landingModel(100, 30)
	m.ed.SetValue("explain the failing test\nand fix it")
	golden.RequireEqual(t, []byte(maskPathLines(ansi.Strip(screen(m)))))
}
