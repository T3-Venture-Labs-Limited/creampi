package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// The window is drawn before Pi is ready, because Pi takes a second or more to load its extensions. Until StartedMsg
// arrives you can type, paste and leave; everything else waits: messages about Pi are kept in order, and a prompt you
// send goes out as soon as Pi has read the session.

type bootState struct {
	on       bool
	resuming bool // a session is being opened, not a new one: the start screen would be wrong
	waiting  []tea.Msg
	text     string // what is being done, when it is more than starting Pi

	send           bool // enter was pressed: the prompt goes out when Pi is ready
	history, facts bool // what sending waits for: the session's messages, and Pi's commands to tell "/name" by
}

// StartedMsg says Pi is up. The backend is used from here on.
type StartedMsg struct {
	Backend Backend
	Cwd     string
	PiPath  string
	// Extensions are creampi's own set as it was loaded; nil when Pi loads the extensions of its own settings.
	Extensions []pi.Extension
}

// StartingMsg says what the start is doing (a download, the first time).
type StartingMsg struct{ Text string }

// StartFailedMsg says Pi could not be started: the window closes and main says why.
type StartFailedMsg struct{}

// SetStarting opens the window while Pi starts. send is Program.Send; StartedMsg brings the backend.
func (m *Model) SetStarting(resuming bool, send func(tea.Msg)) {
	m.boot = bootState{on: true, resuming: resuming}
	m.exts = nil // not known before Pi runs: its own, or creampi's set
	m.send = send
}

func (m *Model) bootPlaceholder() string {
	switch {
	case !m.boot.on:
		return ""
	case m.boot.text != "":
		return m.boot.text + "… you can type already"
	case m.boot.resuming:
		return "Opening the session… you can type already"
	}
	return "Starting Pi… you can type already"
}

func (m *Model) bootUpdate(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case StartedMsg:
		return m.bootDone(msg)
	case StartingMsg:
		m.boot.text = msg.Text
		return nil
	case StartFailedMsg:
		m.quitting = true
		return tea.Quit
	case tea.KeyPressMsg:
		return m.bootKey(msg)
	case tea.PasteMsg:
		_, cmd := m.ed.Update(msg)
		return cmd
	case tea.MouseMsg:
		return nil
	case tea.WindowSizeMsg, tea.KeyboardEnhancementsMsg, tea.BackgroundColorMsg, tea.ColorProfileMsg,
		themeStatMsg, themeTick, landingMsg, toastExpire, quitArmExpire:
		_, cmd := m.update(msg)
		return cmd
	}
	m.boot.waiting = append(m.boot.waiting, msg)
	return nil
}

func (m *Model) bootKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c":
		if m.ed.Value() != "" {
			m.ed.Clear()
			m.boot.send = false
			return nil
		}
		m.quitting = true
		return tea.Quit
	case "esc":
		if m.boot.send {
			m.boot.send = false
			return m.showToast("not sent: press enter again to send")
		}
		return nil
	}
	res, cmd := m.ed.Update(msg)
	if res.Submit && strings.TrimSpace(res.Text) != "" {
		if m.ed.Value() == "" {
			m.ed.SetValue(res.Text)
		}
		m.boot.send = true
		return tea.Batch(cmd, m.showToast("sends as soon as Pi is ready · esc keeps it here"))
	}
	return cmd
}

// bootDone starts using Pi, and handles what waited, in order.
func (m *Model) bootDone(msg StartedMsg) tea.Cmd {
	waiting := m.boot.waiting
	m.boot.on, m.boot.waiting = false, nil
	m.be = msg.Backend
	m.piPath, m.ownExts = msg.PiPath, msg.Extensions
	m.exts = m.listExtensions(m.agentDir)
	if msg.Cwd != "" {
		m.SetCwd(msg.Cwd)
	}
	cmds := []tea.Cmd{m.initPi()}
	for _, w := range waiting {
		_, cmd := m.update(w)
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// bootSubmit sends the prompt that was entered while Pi started, once the session and the commands have been read.
func (m *Model) bootSubmit(msg tea.Msg) tea.Cmd {
	if !m.boot.send {
		return nil
	}
	switch k := msg.(type) {
	case historyMsg:
		m.boot.history = true
	case factsMsg:
		m.boot.facts = true
	case errMsg:
		m.boot.send = false // the session could not be read: the text stays in the prompt
		return nil
	case tea.KeyPressMsg:
		if s := k.String(); s == "esc" || s == "enter" { // taken back, or sent by hand
			m.boot.send = false
		}
		return nil
	}
	if !m.boot.history || !m.boot.facts {
		return nil
	}
	m.boot.send = false
	text := m.ed.Text()
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return m.submit(text, false)
}
