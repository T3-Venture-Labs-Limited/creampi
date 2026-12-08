package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/title"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// Session titles. A new session gets a short name from its first prompt, and a compaction gives it a
// fresh one from the summary, so the session browser lists what each session is about instead of
// "(empty)". The name appears at once (the prompt, cleaned and cut) and is replaced by a model's
// better one a few seconds later. A name you typed yourself is never touched: creampi only renames
// a session whose name is empty or is the last name creampi gave it, which it remembers per session
// file in the state folder.

type titleState struct {
	mu   sync.Mutex
	auto map[string]string // session file → the last name creampi gave it
	read bool
	// gen makes a title; tests replace it.
	gen func(ctx context.Context, o title.Options, k title.Kind, text string) (string, error)
}

// titleMsg is a generated title on its way back to the UI loop.
type titleMsg struct {
	file string // the session it was made for
	kind title.Kind
	name string
}

// titleSetMsg is the result of renaming a session.
type titleSetMsg struct {
	file, name string
	err        error
	then       tea.Cmd // what to do once the name is set
}

func (m *Model) titlesOn() bool { return !m.titleCfg.Off && m.be != nil }

func (m *Model) titleStorePath() string {
	if m.stateDir == "" {
		return ""
	}
	return filepath.Join(m.stateDir, "session-titles.json")
}

// autoTitle is the name creampi last gave the session file, "" when it never did.
func (m *Model) autoTitle(file string) string {
	t := &m.titles
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.read {
		t.read = true
		t.auto = map[string]string{}
		if p := m.titleStorePath(); p != "" {
			if b, err := os.ReadFile(p); err == nil {
				_ = json.Unmarshal(b, &t.auto)
			}
		}
	}
	return t.auto[file]
}

func (m *Model) rememberTitle(file, name string) {
	_ = m.autoTitle(file) // loads the store
	t := &m.titles
	t.mu.Lock()
	t.auto[file] = name
	if len(t.auto) > 2000 { // old sessions go first; the map has no order, so any extra goes
		for k := range t.auto {
			delete(t.auto, k)
			if len(t.auto) <= 1500 {
				break
			}
		}
	}
	snapshot, _ := json.Marshal(t.auto)
	t.mu.Unlock()
	if p := m.titleStorePath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		tmp := p + ".tmp"
		if os.WriteFile(tmp, snapshot, 0o600) == nil {
			_ = os.Rename(tmp, p)
		}
	}
}

// mayRename says whether creampi may set this session's name: it is empty, or it is the one creampi gave.
func (m *Model) mayRename(file string) bool {
	cur := strings.TrimSpace(m.sessionName)
	return cur == "" || cur == m.autoTitle(file)
}

func (m *Model) titleOptions() title.Options {
	model := strings.TrimSpace(m.titleCfg.Model)
	if model == "" {
		model = m.modelRef
	}
	env := pi.ChildEnv(os.Environ())
	if m.agentDir != "" {
		env = append(env, "PI_CODING_AGENT_DIR="+m.agentDir) // this profile's sign-ins, whatever launched creampi
	}
	o := title.Options{PiPath: m.piPath, Cwd: m.cwd, Env: env, Model: model, Timeout: 40 * time.Second}
	if be := m.be; be != nil { // the running Pi first: its providers and sign-ins, extensions' included
		o.Ask = func(ctx context.Context, model, prompt string) (string, error) {
			text, err := be.Complete(ctx, bridge.ModelCall{Model: model,
				Messages: []bridge.ModelMessage{{Role: "user", Text: prompt}}}, nil)
			if errors.Is(err, bridge.ErrNoModelCalls) || errors.Is(err, bridge.ErrNoBridge) {
				return "", title.ErrAskUnavailable
			}
			return text, err
		}
	}
	return o
}

// hasUserMessage says whether the session already holds something the user wrote.
func (m *Model) hasUserMessage() bool {
	for _, it := range m.list.Items() {
		if t, ok := it.(*chat.TextItem); ok && t.User {
			return true
		}
	}
	return false
}

// titleFirstPrompt names a new session from its opening request. It is called as the prompt is sent.
func (m *Model) titleFirstPrompt(text string) tea.Cmd {
	if !m.titlesOn() || m.hasUserMessage() || strings.TrimSpace(text) == "" {
		return nil
	}
	file := m.be.SessionFile()
	if !m.mayRename(file) {
		return nil
	}
	gen := m.generateTitle(file, title.FirstPrompt, text)
	if first := title.Fallback(text); first != "" {
		// the quick name is set first, and the model is asked only after it landed: the better
		// title can then never be overwritten by the quick one
		return m.setTitle(file, first, gen)
	}
	return gen
}

// titleCompaction renames the session from the summary a compaction wrote.
func (m *Model) titleCompaction(summary string) tea.Cmd {
	if !m.titlesOn() || strings.TrimSpace(summary) == "" {
		return nil
	}
	file := m.be.SessionFile()
	if !m.mayRename(file) {
		return nil
	}
	return m.generateTitle(file, title.Compaction, summary)
}

// generateTitle asks the model off the UI loop.
func (m *Model) generateTitle(file string, kind title.Kind, text string) tea.Cmd {
	o, gen := m.titleOptions(), m.titles.gen
	if gen == nil {
		gen = title.Generate
	}
	return func() tea.Msg {
		name, err := gen(context.Background(), o, kind, text)
		if err != nil {
			return nil // the fallback name stays; nothing to say
		}
		return titleMsg{file: file, kind: kind, name: name}
	}
}

// titleArrived applies a generated title, if the session is still the one it was made for and its
// name is still one creampi may change.
func (m *Model) titleArrived(msg titleMsg) tea.Cmd {
	if !m.titlesOn() || m.be.SessionFile() != msg.file || !m.mayRename(msg.file) || msg.name == "" || msg.name == strings.TrimSpace(m.sessionName) {
		return nil
	}
	return m.setTitle(msg.file, msg.name, nil)
}

// setTitle renames the session through Pi, quietly: no history reload, no toast.
func (m *Model) setTitle(file, name string, then tea.Cmd) tea.Cmd {
	be := m.be
	m.rememberTitle(file, name) // before Pi answers, so the next check already sees it as ours
	m.sessionName = name
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return titleSetMsg{file: file, name: name, err: be.Rename(ctx, name), then: then}
	}
}

func (m *Model) titleSet(msg titleSetMsg) tea.Cmd {
	if msg.err != nil && m.sessionName == msg.name {
		m.sessionName = "" // Pi did not take it
	}
	return msg.then
}

// compile-time check that the config type used by the model is the one the config package defines.
var _ config.TitleConfig = config.TitleConfig{}
