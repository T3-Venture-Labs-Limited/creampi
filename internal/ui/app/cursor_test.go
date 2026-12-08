package app

import (
	"bytes"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

func promptView(t *testing.T, m *Model) *tea.Cursor {
	t.Helper()
	m.Resize(120, 40)
	v := m.View()
	if v.Cursor == nil {
		t.Fatal("the prompt has no cursor")
	}
	return v.Cursor
}

func TestThePromptCursorIsABlinkingBarInTheThemesCursorColourByDefault(t *testing.T) {
	m := newModel(&fakeBackend{})
	c := promptView(t, m)
	if c.Shape != tea.CursorBar || !c.Blink {
		t.Errorf("shape %v blink %v", c.Shape, c.Blink)
	}
	if c.Color == nil || c.Color != m.styles.T.Secondary {
		t.Errorf("colour %v, want the theme's secondary (Dolly in charm)", c.Color)
	}
}

func TestTheCursorFollowsTheConfigAndReducedMotionStopsTheBlink(t *testing.T) {
	steady := false
	m := newModel(&fakeBackend{})
	m.cursor = config.CursorConfig{Shape: "underline", Blink: &steady, Color: "terminal"}
	c := promptView(t, m)
	if c.Shape != tea.CursorUnderline || c.Blink || c.Color != nil {
		t.Errorf("underline, steady, terminal colour: %+v", c)
	}
	m.cursor = config.CursorConfig{Shape: "block"}
	if c := promptView(t, m); c.Shape != tea.CursorBlock || !c.Blink {
		t.Errorf("block %+v", c)
	}
	m.SetReducedMotion(true)
	if c := promptView(t, m); c.Blink {
		t.Error("reduced motion must stop the blinking")
	}
}

func TestTheCursorSettingsAreChosenInSettingsAndKeptInCreampisConfig(t *testing.T) {
	r, cfg := cfgRig(t)
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Cursor shape")
	pressRun(r.m, "enter")
	pressRun(r.m, "down") // bar -> block
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.selectRowLabel(t, "Cursor blink")
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.selectRowLabel(t, "Cursor colour")
	pressRun(r.m, "enter")
	pressRun(r.m, "down") // theme -> terminal
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	saved := config.Load(cfg).Cursor
	if saved.Shape != "block" || saved.BlinkOn() || saved.Color != "terminal" {
		t.Fatalf("saved %+v", saved)
	}
	r.m.closeDialog()
	c := r.m.View().Cursor
	if c != nil && (c.Shape != tea.CursorBlock || c.Blink || c.Color != nil) {
		t.Fatalf("the live cursor did not change: %+v", c)
	}
}

// cursorModel is a one-view program: it shows a coloured bar cursor and quits.
type cursorModel struct{ quit bool }

func (m cursorModel) Init() tea.Cmd                       { return func() tea.Msg { return tea.QuitMsg{} } }
func (m cursorModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, tea.Quit }
func (m cursorModel) View() tea.View {
	v := tea.NewView("prompt")
	c := tea.NewCursor(1, 0)
	c.Shape, c.Blink, c.Color = tea.CursorBar, true, color.RGBA{R: 0xff, G: 0x60, B: 0xff, A: 0xff}
	v.Cursor = c
	return v
}

// creampi relies on Bubble Tea putting the terminal's cursor back: it sets a cursor
// colour and shape and never resets them itself. This pins that behaviour, so an
// update of Bubble Tea that dropped it fails here instead of leaving a coloured
// cursor in the user's shell.
func TestQuittingResetsTheCursorShapeAndColourTheTerminalWasGiven(t *testing.T) {
	var out bytes.Buffer
	p := tea.NewProgram(cursorModel{}, tea.WithInput(nil), tea.WithOutput(&out), tea.WithWindowSize(40, 10), tea.WithoutSignals())
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the program did not quit")
	}
	s := out.String()
	set := strings.Index(s, "\x1b]12;#ff60ff")
	reset := strings.LastIndex(s, "\x1b]112")
	if set < 0 || reset < set {
		t.Errorf("the cursor colour was set at %d and reset at %d: %q", set, reset, s)
	}
	bar := max(strings.LastIndex(s, "\x1b[5 q"), strings.LastIndex(s, "\x1b[6 q")) // blinking or steady bar
	if bar < 0 {
		t.Fatalf("the bar shape was never requested: %q", s)
	}
	if def := strings.LastIndex(s, "\x1b[0 q"); def < bar {
		t.Errorf("the default shape was not asked for after the bar (bar at %d, default at %d): %q", bar, def, s)
	}
}
