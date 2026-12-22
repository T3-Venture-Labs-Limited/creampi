package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/usage"
)

// smallSizes are the sizes creampi must fit exactly, from its minimum up to where the full layout
// begins, in both directions and tall-and-thin (a split pane) or short-and-wide.
var smallSizes = [][2]int{
	{40, 10}, {40, 12}, {40, 24}, {41, 10}, {45, 11}, {49, 60}, {50, 10}, {55, 14}, {60, 10}, {60, 15}, {80, 10}, {100, 10},
	{119, 29}, {40, 60},
}

// fits fails when a screen has the wrong number of rows or a row wider than the screen.
func fits(t *testing.T, label string, m *Model, w, h int) {
	t.Helper()
	rows := strings.Split(m.Render(), "\n")
	if len(rows) != h {
		t.Errorf("%s at %d×%d: %d rows, want %d", label, w, h, len(rows), h)
		return
	}
	for i, r := range rows {
		if ansi.StringWidth(r) > w {
			t.Errorf("%s at %d×%d: row %d is %d wide: %q", label, w, h, i, ansi.StringWidth(r), ansi.Strip(r))
			return
		}
	}
}

// usable fails when something the user needs is cropped away: the mode line on the last row, naming
// where the keys are, and, in an overlay window, its help line (the way out) just above it.
func usable(t *testing.T, label string, m *Model, w, h int) {
	t.Helper()
	rows := strings.Split(ansi.Strip(m.Render()), "\n")
	last := strings.TrimSpace(rows[len(rows)-1])
	name := m.mode().Name
	if name != "DIFF" && !strings.HasPrefix(last, name) { // the diff viewer is full screen and its last row is its help
		t.Errorf("%s at %d×%d: the mode line should start with %q: %q", label, w, h, name, last)
	}
	text := strings.Join(rows, "\n")
	switch name {
	case "INSERT", "NORMAL", "VISUAL":
		if !m.helpFull && !strings.Contains(text, "❯") { // the key overlay covers the prompt on purpose
			t.Errorf("%s at %d×%d: the prompt is not on screen:\n%s", label, w, h, text)
		}
	case "DIFF", "USAGE", "MESSAGE", "LOGIN", "MODELS", "SETTINGS", "COMMANDS":
		if !strings.Contains(text, "esc") {
			t.Errorf("%s at %d×%d: no way out is shown (esc):\n%s", label, w, h, text)
		}
	}
	if len(rows) >= 2 && strings.Contains(rows[len(rows)-1], "╰") {
		t.Errorf("%s at %d×%d: a window runs over the mode line: %q", label, w, h, rows[len(rows)-1])
	}
}

// states is every screen creampi can show, each set up by a function that leaves the model drawn at
// the size it was given.
func smallStates(t *testing.T) map[string]func(w, h int) *Model {
	dir := gitRepo(t)
	chatty := func(w, h int) *Model {
		m := newModel(modelBackend(false))
		m.Resize(w, h)
		m.cwd, m.branch, m.model, m.modelName, m.thinking = dir, "dev-152", "p/m", "A Rather Long Model Name", "high"
		m.SetProfile("pi-dev")
		m.sessionName = "a session with quite a long name to cut"
		conversation(m, 6)
		m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq 1 30"}}`))
		m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"1\n2\n3"}]}}`))
		m.ds.cwd, m.ds.stat, m.ds.known = dir, gitdiff.Stat{Added: 20900, Removed: 518}, true
		p := 83.0
		m.percent = &p
		m.rate.has, m.rate.tps, m.compactions = true, 48.7, 2
		return m
	}
	return map[string]func(w, h int) *Model{
		"landing": func(w, h int) *Model { return landingModel(w, h) },
		"chat":    chatty,
		"chat focused, cursor, visual": func(w, h int) *Model {
			m := chatty(w, h)
			pressRun(m, "tab")
			pressRun(m, "v")
			return m
		},
		"details panel": func(w, h int) *Model {
			m := chatty(w, h)
			m.detailsOpen = true
			return m
		},
		"long prompt": func(w, h int) *Model {
			m := chatty(w, h)
			m.ed.SetValue(strings.Repeat("a long line of prompt text ", 8) + "\nsecond\nthird\nfourth\nfifth")
			return m
		},
		"commands palette": func(w, h int) *Model {
			m := chatty(w, h)
			pressRun(m, "ctrl+p")
			return m
		},
		"model picker": func(w, h int) *Model {
			m := chatty(w, h)
			run(m, m.loadModels())
			return m
		},
		"key overlay": func(w, h int) *Model {
			m := chatty(w, h)
			pressRun(m, "ctrl+/")
			return m
		},
		"settings": func(w, h int) *Model {
			m := chatty(w, h)
			run(m, m.openSettings(setSession))
			return m
		},
		"settings packages": func(w, h int) *Model {
			m := chatty(w, h)
			run(m, m.openSettings(setPackages))
			return m
		},
		"diff viewer": func(w, h int) *Model {
			m := chatty(w, h)
			run(m, m.openDiff())
			return m
		},
		"usage window": func(w, h int) *Model {
			m := chatty(w, h)
			m.now = func() time.Time { return usageNow }
			for _, p := range threeProviders() {
				m.usageProvs = append(m.usageProvs, p.prov())
			}
			m.usageProvs = append(m.usageProvs, fakeProv{id: "xai", name: "xAI", res: usage.Result{State: usage.CredExpired, Err: usage.ErrExpired}}.prov())
			run(m, m.openUsage())
			return m
		},
		"sign-in list": func(w, h int) *Model {
			m := chatty(w, h)
			m.be = &fakeBackend{canLogin: true, authProvs: provs()}
			run(m, m.openLogin(""))
			return m
		},
		"sign-in flow": func(w, h int) *Model {
			m := chatty(w, h)
			m.be = &fakeBackend{canLogin: true, authProvs: provs()}
			run(m, m.openLogin("openai-codex"))
			send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": "https://auth.example/authorize?client=creampi&state=abc123", "instructions": "Approve the sign-in in your browser"})
			send(m, "auth.event", map[string]any{"loginId": "L1", "type": "device_code", "userCode": "ABCD-1234", "verificationUri": "https://auth.example/device"})
			send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "manual_code", "message": "Paste the authorization code"})
			return m
		},
		"sign-in fallback": func(w, h int) *Model {
			m := chatty(w, h)
			m.be = &fakeBackend{}
			run(m, m.openLogin(""))
			return m
		},
		"message pop-up": func(w, h int) *Model {
			m := chatty(w, h)
			pressRun(m, "tab")
			pressRun(m, "G")
			pressRun(m, "p")
			return m
		},
		"toast": func(w, h int) *Model {
			m := chatty(w, h)
			run(m, m.showToast("a toast that is quite a bit longer than a small terminal is wide"))
			return m
		},
	}
}

// Every screen, at every small size, has exactly the terminal's rows and no row wider than it. This
// is the contract that lets creampi run in a split pane or a short window.
func TestEveryScreenFitsExactlyAtSmallSizes(t *testing.T) {
	states := smallStates(t)
	for name, build := range states {
		for _, sz := range smallSizes {
			w, h := sz[0], sz[1]
			t.Run(fmt.Sprintf("%s %dx%d", name, w, h), func(t *testing.T) {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s at %d×%d panicked: %v", name, w, h, r)
					}
				}()
				m := build(w, h)
				fits(t, name, m, w, h)
				usable(t, name, m, w, h)
				// a few keys and a resize must not break it either
				for _, k := range []string{"j", "k", "esc"} {
					m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
				}
				fits(t, name+" after keys", m, w, h)
				m.Resize(w+7, h+3)
				fits(t, name+" after resize", m, w+7, h+3)
			})
		}
	}
}
