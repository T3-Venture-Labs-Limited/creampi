package app

import (
	"context"
	"encoding/json"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/overrides"
)

// overrideState is what the UI knows about the session-only switches.
type overrideState struct {
	store *overrides.Store
	// sendMu makes sends take turns, and each send reads the store when it runs,
	// so the bridge always ends with the newest state even if two toggles were
	// started together.
	sendMu *sync.Mutex
	// helloPending is true between a bridge greeting and the end of re-sending the
	// session switches; onHelloSettled runs then (see SetOnHelloSettled).
	helloPending   bool
	helloSettledN  int // how many greetings have been settled (for tests that must wait for it)
	onHelloSettled func()
	// memory is the bridge's last answer about memory injection: Supported is nil
	// until a request has been seen, false for a request format creampi cannot adjust.
	memory MemoryState
}

type overridesSentMsg struct {
	mem MemoryState
	err error
}

// SetStateDir tells the model where creampi keeps its own state files.
func (m *Model) SetStateDir(dir string) {
	m.stateDir = dir
	m.over.store = overrides.Open(overrides.Path(dir))
	m.over.sendMu = &sync.Mutex{}
}

func (m *Model) overridesFor(file string) overrides.Session {
	if m.over.store == nil {
		return overrides.Session{}
	}
	return m.over.store.Get(file)
}

// skillOff reports whether a skill is switched off for the open session.
func (m *Model) skillOff(path string) bool {
	for _, p := range m.overridesFor(m.openFile()).SkillsOff {
		if p == path {
			return true
		}
	}
	return false
}

func (m *Model) memoryOff() bool { return m.overridesFor(m.openFile()).MemoryOff }

// toggleSkillOff switches a skill off or back on for this session only. It
// changes no settings file; the switch takes effect on the next request.
func (m *Model) toggleSkillOff(path string, off bool) tea.Cmd {
	if m.over.store == nil || m.be == nil || !m.be.CanOverride() {
		return m.showToast("session switches need the creampi extension")
	}
	if err := m.over.store.SetSkill(m.openFile(), path, off); err != nil {
		return m.showToast(err.Error())
	}
	return m.sendOverrides(m.openFile())
}

// toggleMemoryOff pauses or resumes memory injection for this session only.
func (m *Model) toggleMemoryOff(off bool) tea.Cmd {
	if m.over.store == nil || m.be == nil || !m.be.CanOverride() {
		return m.showToast("session switches need the creampi extension")
	}
	if err := m.over.store.SetMemoryOff(m.openFile(), off); err != nil {
		return m.showToast(err.Error())
	}
	return m.sendOverrides(m.openFile())
}

// sendOverrides replaces the bridge's switches with the stored ones for a
// session. It runs after every hello, so Apply and restarts keep them.
func (m *Model) sendOverrides(file string) tea.Cmd {
	if m.over.store == nil || m.be == nil || !m.be.CanOverride() {
		return nil
	}
	store, be, mu := m.over.store, m.be, m.over.sendMu
	return func() tea.Msg {
		mu.Lock()
		defer mu.Unlock()
		s := store.Get(file) // the newest state, not the one when this was started
		st, err := be.SetSessionOverrides(context.Background(), s.SkillsOff, s.MemoryOff)
		return overridesSentMsg{mem: st, err: err}
	}
}

func (m *Model) overridesSent(msg overridesSentMsg) tea.Cmd {
	m.helloSettled()
	if msg.err != nil {
		return m.showToast("session switches: " + msg.err.Error())
	}
	m.over.memory = msg.mem
	m.refreshSettings()
	return nil
}

// SetOnHelloSettled sets what runs once the bridge has said hello and the
// session's switches have been sent to it again. The shell service flushes its
// waiting notices then: a notice starts an agent turn, and that turn must not
// reach the model before the user's "memory off" does.
func (m *Model) SetOnHelloSettled(f func()) { m.over.onHelloSettled = f }

func (m *Model) helloSettled() {
	if m.over.helloPending {
		m.over.helloPending = false
		m.over.helloSettledN++
		if f := m.over.onHelloSettled; f != nil {
			f()
		}
	}
}

// helloEvent runs when the bridge says hello: re-send this session's switches.
func (m *Model) helloEvent(ev BridgeEvent) tea.Cmd {
	var h struct {
		SessionFile string `json:"sessionFile"`
	}
	if json.Unmarshal(ev.Data, &h) != nil {
		return nil
	}
	file := h.SessionFile
	if file == "" {
		file = m.openFile()
	}
	m.over.helloPending = true
	cmd := m.sendOverrides(file)
	if cmd == nil { // nothing to re-send: the greeting is settled now
		m.helloSettled()
	}
	return cmd
}
