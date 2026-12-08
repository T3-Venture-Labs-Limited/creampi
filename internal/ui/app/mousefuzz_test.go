package app

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// TestRandomMouseAndKeyStreamNeverPanics hammers the model with a seeded stream
// of presses, drags, releases, wheel turns, keys, resizes and transcript
// changes, drawing after every step. It exists because the mouse selection code
// crashed twice on sequences nobody had typed into a test.
func TestRandomMouseAndKeyStreamNeverPanics(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		rng := rand.New(rand.NewSource(seed))
		m := newModel(&fakeBackend{subCtl: true})
		m.Resize(60+rng.Intn(80), 12+rng.Intn(30))
		fill := func(n int) {
			var items []chat.Item
			for i := 0; i < n; i++ {
				items = append(items, chat.NewAssistant(fmt.Sprintf("s%d-%d", seed, i), fmt.Sprintf("line %d with some words in it\nand a second line %d", i, i)))
			}
			m.list.Reset(items)
		}
		fill(rng.Intn(30))
		_ = m.Render()

		step := 0
		check := func(what string) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("seed %d step %d (%s): panic: %v", seed, step, what, r)
				}
			}()
			_ = m.Render()
		}
		for step = 0; step < 400; step++ {
			x, y := rng.Intn(m.w+4)-2, rng.Intn(m.h+4)-2
			btn := []tea.MouseButton{tea.MouseLeft, tea.MouseLeft, tea.MouseRight, tea.MouseMiddle}[rng.Intn(4)]
			ms := tea.Mouse{X: x, Y: y, Button: btn}
			var msg tea.Msg
			what := ""
			switch rng.Intn(14) {
			case 0, 1:
				msg, what = tea.MouseClickMsg(ms), "press"
			case 2, 3, 4:
				ms.Button = tea.MouseLeft
				msg, what = tea.MouseMotionMsg(ms), "motion"
			case 5, 6:
				msg, what = tea.MouseReleaseMsg(ms), "release"
			case 7:
				ms.Button = []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown}[rng.Intn(2)]
				msg, what = tea.MouseWheelMsg(ms), "wheel"
			case 8:
				msg, what = tea.KeyPressMsg{Code: []rune("jkJKyg G\t")[rng.Intn(9)]}, "key"
			case 9:
				msg, what = tea.KeyPressMsg{Code: tea.KeyEscape}, "esc"
			case 10:
				msg, what = tea.WindowSizeMsg{Width: 40 + rng.Intn(100), Height: 8 + rng.Intn(40)}, "resize"
			case 11:
				msg, what = frameMsg{gen: m.clockGen}, "frame"
			case 12:
				fill(rng.Intn(30))
				what = "replace transcript"
			default:
				m.list.Append(chat.NewAssistant(fmt.Sprintf("a%d-%d", seed, step), "appended while dragging"))
				what = "append"
			}
			if msg != nil {
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("seed %d step %d (%s %v): panic: %v", seed, step, what, ms, r)
						}
					}()
					_, cmd := m.Update(msg)
					if cmd != nil && time.Now().Unix() >= 0 { // run copy commands, never wait on timers
						if out := cmd(); out != nil {
							if _, isBatch := out.(tea.BatchMsg); !isBatch {
								switch out.(type) {
								case toastExpire, quitArmExpire:
								default:
									m.Update(out)
								}
							}
						}
					}
				}()
			}
			check(what)
		}
	}
}
