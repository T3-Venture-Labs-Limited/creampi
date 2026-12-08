package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func TestReducedMotionNeverArmsTheClockAndKeepsStatesVisible(t *testing.T) {
	m, s := clockModel()
	m.SetReducedMotion(true)
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("thinking_start", `,"contentIndex":0`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"a","toolName":"bash","args":{"command":"sleep 5"}}`))
	if len(s.pending) != 0 || m.clockArmed || m.frames != 0 {
		t.Fatalf("animation scheduled with reduced motion: pending=%v armed=%v", s.pending, m.clockArmed)
	}
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "● $ sleep 5") {
		t.Fatalf("a running tool needs a static running icon:\n%s", out)
	}
	if !strings.Contains(out, "Thinking…") {
		t.Fatalf("the reasoning label must stay:\n%s", out)
	}
	// a frame that still arrives (stale) changes nothing visible
	before := m.Render()
	m.Update(frameMsg{m.clockGen})
	if m.Render() != before {
		t.Error("the screen changed on a tick with reduced motion on")
	}
	m.Update(ev("tool_execution_end", `{"toolCallId":"a","toolName":"bash","result":{"content":[{"type":"text","text":"done"}]},"isError":false,"durationMs":5}`))
	if !strings.Contains(ansi.Strip(screen(m)), "✓ $ sleep 5") {
		t.Fatal("finished state not shown")
	}
}

func TestNormalMotionStillAnimates(t *testing.T) {
	m, s := clockModel()
	m.Update(ev("tool_execution_start", `{"toolCallId":"a","toolName":"bash","args":{"command":"x"}}`))
	if len(s.pending) == 0 {
		t.Fatal("clock should run for a running tool when motion is on")
	}
}

func TestGradientsAreCachedPerThemeNotRebuiltPerFrame(t *testing.T) {
	st := theme.Build(theme.Charm())
	a := theme.Gradient("creampi", st.T.Primary, st.T.Secondary, true)
	b := theme.Gradient("creampi", st.T.Primary, st.T.Secondary, true)
	if a != b || a == "" {
		t.Fatal("same input must give the same cached string")
	}
	other := theme.Gradient("creampi", st.T.Secondary, st.T.Primary, true)
	if other == a {
		t.Fatal("different colours must not share a cache entry")
	}
	if strings.Count(ansi.Strip(a), "") == 0 || ansi.Strip(a) != "creampi" {
		t.Fatalf("gradient changed the text: %q", ansi.Strip(a))
	}
}

func TestLogoAndTitleUseGradientColours(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(160, 50)
	raw := m.Render()
	if n := strings.Count(raw, "38;2;"); n < 8 {
		t.Fatalf("expected a multi-colour logo, found %d truecolor escapes", n)
	}
}
