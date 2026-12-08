package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// liveSettings are the values Pi reports for the running session (get_state).
type liveSettings struct {
	steering, followUp string
	autoCompact        *bool
	rows               []string // the Session tab's row kinds, in order
}

// liveSetMsg is the result of changing a value for the session only.
type liveSetMsg struct {
	key   string // the settings key the value belongs to
	value any
	err   error
}

func (m *Model) liveRow(kind string) (string, bool) {
	switch kind {
	case "model":
		if m.model == "" {
			return "", false
		}
		return m.model + " · this session", true
	case "thinking":
		if m.thinking == "" {
			return "", false
		}
		return m.sessionValue("defaultThinkingLevel", m.thinking), true
	case "steering":
		return m.sessionValue("steeringMode", m.live.steering), m.live.steering != ""
	case "followup":
		return m.sessionValue("followUpMode", m.live.followUp), m.live.followUp != ""
	case "compact":
		if m.live.autoCompact == nil {
			return "", false
		}
		v := "off"
		if *m.live.autoCompact {
			v = "on"
		}
		return m.sessionValue("compaction.enabled", v), true
	}
	return "", false
}

// sessionValue shows the live value with where it comes from: "session" when it
// was changed here (or differs from the saved one), else the settings layer.
func (m *Model) sessionValue(key, live string) string {
	if m.set.set == nil {
		return live
	}
	v := m.set.set.Get(key)
	saved := ""
	if v.Found {
		saved = v.String()
		if v.Raw.Type == gjson.True {
			saved = "on"
		} else if v.Raw.Type == gjson.False {
			saved = "off"
		}
	}
	switch {
	case v.Found && v.Source.Layer == settings.Session:
		return live + " · session"
	case v.Found && saved == live:
		return live + " · " + sourceTag(v.Source)
	case v.Found:
		// Pi's value differs from the saved one without a change made here (for example a
		// model without reasoning runs at "off"): say so without calling it a session choice
		return live + " · saved: " + saved
	}
	return live + " · default"
}

func (m *Model) sessionBody() tabBody {
	m.set.rows = nil
	m.live.rows = nil
	var items []dialog.Item
	add := func(kind, label string) {
		hint, ok := m.liveRow(kind)
		if !ok {
			hint = "…"
		}
		items = append(items, dialog.Item{Label: label, Hint: hint})
		m.live.rows = append(m.live.rows, kind)
		m.set.rows = append(m.set.rows, setRow{kind: "live-" + kind})
	}
	add("model", "Model")
	add("thinking", "Thinking level")
	add("steering", "Steering mode")
	add("followup", "Follow-up mode")
	add("compact", "Auto-compaction")
	return tabBody{
		Items:   items,
		Preview: []string{"enter changes it for this session only · d also saves it as the default (" + string(m.scopeLayer()) + ")"},
		Help:    "enter change · d save as default",
	}
}

func (m *Model) currentLiveRow() string {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.live.rows) {
		return ""
	}
	return m.live.rows[top.Cursor]
}

func (m *Model) sessionKey(k string) (tea.Cmd, bool) {
	kind := m.currentLiveRow()
	if kind == "" {
		return nil, k == "enter"
	}
	switch k {
	case "enter", "space":
		return m.liveChange(kind), true
	case "d":
		return m.liveSaveDefault(kind), true
	}
	return nil, false
}

func (m *Model) liveChange(kind string) tea.Cmd {
	switch kind {
	case "model":
		m.modelPickFor = "session"
		if len(m.models) == 0 {
			return func() tea.Msg { return modelsMsg{err: "no models"} }
		}
		m.openModelPicker(m.models, "")
	case "thinking":
		m.chooseEnum("Thinking level for this session", m.thinking, settings.ThinkingLevels(), func(v string) tea.Cmd {
			m.thinking = v
			m.liveFloor = m.factsSeq
			return m.liveCall("defaultThinkingLevel", v, map[string]any{"type": "set_thinking_level", "level": v}, "")
		})
	case "steering":
		m.chooseEnum("Steering mode for this session", m.live.steering, []string{"all", "one-at-a-time"}, func(v string) tea.Cmd {
			return m.liveCall("steeringMode", v, map[string]any{"type": "set_steering_mode", "mode": v}, "steeringMode")
		})
	case "followup":
		m.chooseEnum("Follow-up mode for this session", m.live.followUp, []string{"all", "one-at-a-time"}, func(v string) tea.Cmd {
			return m.liveCall("followUpMode", v, map[string]any{"type": "set_follow_up_mode", "mode": v}, "followUpMode")
		})
	case "compact":
		on := m.live.autoCompact == nil || !*m.live.autoCompact
		return m.liveCall("compaction.enabled", on, map[string]any{"type": "set_auto_compaction", "enabled": on}, "compaction.enabled")
	}
	return nil
}

// liveCall changes one value for the running session. Pi itself saves three of
// these (steering, follow-up, auto-compaction) into the user settings.json as it
// applies them; the spec says a session change must leave settings files alone,
// so persistedKey names the key to put back to what it was before the call.
func (m *Model) liveCall(key string, value any, cmd map[string]any, persistedKey string) tea.Cmd {
	be, agent := m.be, m.agentDir
	return func() tea.Msg {
		var restore func() error
		if persistedKey != "" {
			restore = snapshotKey(agent, persistedKey)
		}
		if _, err := be.Call(context.Background(), cmd); err != nil {
			return liveSetMsg{key: key, err: err}
		}
		if restore != nil {
			if err := restore(); err != nil {
				return liveSetMsg{key: key, value: value, err: fmt.Errorf("applied, but couldn't put %s back in settings.json: %w", persistedKey, err)}
			}
		}
		return liveSetMsg{key: key, value: value}
	}
}

// snapshotKey remembers one key of the user settings.json and returns a function
// that puts it back exactly (removing it when it was absent). Only that key is
// touched, through the same minimal-edit writer the Settings screen uses.
func snapshotKey(agentDir, key string) func() error {
	path := filepath.Join(agentDir, "settings.json")
	b, _ := os.ReadFile(path)
	prior := gjson.GetBytes(b, key)
	parent := ""
	if i := strings.LastIndex(key, "."); i > 0 {
		parent = key[:i]
	}
	parentExisted := parent != "" && gjson.GetBytes(b, parent).Exists()
	return func() error {
		set := settings.Load(agentDir, "")
		cur, _ := os.ReadFile(path)
		now := gjson.GetBytes(cur, key)
		if now.Exists() == prior.Exists() && now.Raw == prior.Raw {
			return nil
		}
		edits := []settings.Edit{{Layer: settings.User, Key: key, Delete: true}}
		if prior.Exists() {
			edits = []settings.Edit{{Layer: settings.User, Key: key, Value: prior.Value()}}
		} else if parent != "" && !parentExisted && len(gjson.GetBytes(cur, parent).Map()) <= 1 {
			// Pi created the parent object just for this key: take it away with the key
			edits = []settings.Edit{{Layer: settings.User, Key: parent, Delete: true}}
		}
		return set.Save(edits, settings.SaveOptions{Accept: true})
	}
}

func (m *Model) liveSet(msg liveSetMsg) tea.Cmd {
	m.liveFloor = m.factsSeq // refreshes issued so far predate this change
	if msg.err != nil && msg.value == nil {
		return m.showToast("couldn't change it: " + msg.err.Error())
	}
	switch msg.key {
	case "steeringMode":
		m.live.steering, _ = msg.value.(string)
	case "followUpMode":
		m.live.followUp, _ = msg.value.(string)
	case "compaction.enabled":
		if b, ok := msg.value.(bool); ok {
			m.live.autoCompact = &b
		}
	}
	if m.set.set != nil {
		if b, ok := msg.value.(bool); ok && msg.key == "compaction.enabled" {
			m.set.set.SetSession(msg.key, b)
		} else {
			m.set.set.SetSession(msg.key, msg.value)
		}
	}
	m.refreshSettings()
	if msg.err != nil {
		return m.showToast(msg.err.Error())
	}
	return nil
}

// liveSaveDefault writes the session's current value as the default at the
// chosen scope, after the usual preview.
func (m *Model) liveSaveDefault(kind string) tea.Cmd {
	layer := m.scopeLayer()
	var edits []settings.Edit
	label := ""
	switch kind {
	case "model":
		if m.provider == "" || m.modelName == "" {
			return m.showToast("no model is active yet")
		}
		id := m.modelID()
		edits = []settings.Edit{{Layer: layer, Key: "defaultProvider", Value: m.provider}, {Layer: layer, Key: "defaultModel", Value: id}}
		label = "default model " + m.provider + "/" + id
	case "thinking":
		edits = []settings.Edit{{Layer: layer, Key: "defaultThinkingLevel", Value: m.thinking}}
		label = "default thinking " + m.thinking
	case "steering":
		edits = []settings.Edit{{Layer: layer, Key: "steeringMode", Value: m.live.steering}}
		label = "steering mode " + m.live.steering
	case "followup":
		edits = []settings.Edit{{Layer: layer, Key: "followUpMode", Value: m.live.followUp}}
		label = "follow-up mode " + m.live.followUp
	case "compact":
		if m.live.autoCompact == nil {
			return nil
		}
		edits = []settings.Edit{{Layer: layer, Key: "compaction.enabled", Value: *m.live.autoCompact}}
		label = fmt.Sprintf("auto-compaction %v", *m.live.autoCompact)
	}
	return m.confirmEdits(saveJob{edits: edits, label: label, how: settings.ApplyNext,
		after: func() tea.Cmd {
			// the saved value now equals the live one: it is no longer a session-only value
			key := map[string]string{"thinking": "defaultThinkingLevel", "steering": "steeringMode", "followup": "followUpMode", "compact": "compaction.enabled"}[kind]
			if key != "" && m.set.set != nil {
				m.set.set.SetSession(key, nil)
			}
			return nil
		}})
}

// modelID is the id of the session's model: the display name is not always the id,
// so look it up in the model list and fall back to the name.
func (m *Model) modelID() string {
	for _, mi := range m.models {
		if mi.Provider == m.provider && (mi.Name == m.modelName || mi.ID == m.modelName) {
			return mi.ID
		}
	}
	return m.modelName
}
