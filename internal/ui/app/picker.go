package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// modelInfo is one configured model.
type modelInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Window   int    `json:"contextWindow"`
	Cost     struct {
		Input  float64 `json:"input"`
		Output float64 `json:"output"`
	} `json:"cost"`
}

type modelsMsg struct {
	models []modelInfo
	err    string
}

type levelsMsg struct {
	levels []string
	err    string
}

func (m *Model) loadModels() tea.Cmd {
	if m.be == nil {
		return func() tea.Msg { return modelsMsg{err: "no session"} }
	}
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_available_models"})
		if err != nil {
			return modelsMsg{err: err.Error()}
		}
		var d struct {
			Models []modelInfo `json:"models"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return modelsMsg{err: "bad model list"}
		}
		return modelsMsg{models: d.Models}
	}
}

func (m *Model) loadLevels() tea.Cmd {
	if m.be == nil {
		return func() tea.Msg { return levelsMsg{err: "no session"} }
	}
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_available_thinking_levels"})
		if err != nil {
			return levelsMsg{err: err.Error()}
		}
		var d struct {
			Levels []string `json:"levels"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return levelsMsg{err: "bad thinking levels"}
		}
		if len(d.Levels) == 0 {
			d.Levels = []string{"off"}
		}
		return levelsMsg{levels: d.Levels}
	}
}

func (m *Model) openModelPicker(models []modelInfo, filter string) {
	m.modelShowAll = false
	m.picker = "model"
	m.models = models
	m.palette = false
	m.OpenDialog(m.modelFrame(filter))
}

func (m *Model) modelPolicy() modelPolicy { return policyFrom(m.modelCfg, pi.SignInKinds(m.agentDir)) }

func (m *Model) modelFrame(filter string) dialog.Frame {
	pol := m.modelPolicy()
	f := dialog.Frame{
		Title: "Models", ShowFilter: true, Filter: filter,
		Help: "enter switch · / search · a show hidden · esc close",
	}
	groups, hidden := pol.groups(m.models, strings.ToLower(strings.TrimSpace(filter)), m.modelShowAll)
	if m.modelShowAll {
		f.Help = "enter switch · / search · a hide fallbacks again · esc close"
	}
	m.pickRows = m.pickRows[:0] // one model per selectable row, in order: the row picked is the model sent
	for _, g := range groups {
		f.Items = append(f.Items, dialog.Item{Label: g.provider + "  ·  " + pol.kindLabel(g.provider), Header: true})
		for _, md := range g.models {
			name := md.Name
			if name == "" {
				name = md.ID
			}
			hint := fmt.Sprintf("%s  %s", tokens(md.Window), price(md))
			if m.isCurrentModel(md) {
				hint = "current  " + hint
			}
			f.Items = append(f.Items, dialog.Item{Label: name, Hint: hint})
			m.pickRows = append(m.pickRows, md)
		}
	}
	if hidden > 0 {
		f.Foot = fmt.Sprintf("%d model%s hidden: a subscription already offers them, or the provider is for other models · a shows them", hidden, plural(hidden))
	}
	return f
}

// isCurrentModel says whether md is the model running now. The provider counts: the same id from
// two providers is two different models.
func (m *Model) isCurrentModel(md modelInfo) bool {
	name := md.Name
	if name == "" {
		name = md.ID
	}
	if m.provider != "" && md.Provider != m.provider {
		return false
	}
	p := md.Provider
	return m.model == p+"/"+name || m.model == p+"/"+md.ID || m.modelName == name || m.modelName == md.ID
}

func tokens(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	if n == 0 {
		return "?"
	}
	return fmt.Sprint(n)
}

func price(md modelInfo) string {
	return fmt.Sprintf("$%.0f/$%.0f", md.Cost.Input, md.Cost.Output)
}

func (m *Model) openThinking(levels []string) {
	m.picker = "think"
	m.levels = levels
	m.palette = false
	f := dialog.Frame{Title: "Thinking", Help: "enter set · esc close"}
	if len(levels) == 0 || (len(levels) == 1 && levels[0] == "off") {
		f.Help = "this model has no thinking levels · esc close"
		levels = []string{"off"}
	}
	for _, lv := range levels {
		hint := ""
		if lv == m.thinking {
			hint = "current"
		}
		f.Items = append(f.Items, dialog.Item{Label: lv, Hint: hint})
	}
	m.OpenDialog(f)
}

func (m *Model) refreshPicker() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "model" {
		return
	}
	next := m.modelFrame(top.Filter)
	cur := top.Cursor
	top.Items, top.Foot, top.Help = next.Items, next.Foot, next.Help
	if cur >= len(top.Selectable()) {
		cur = 0
	}
	top.Cursor = cur
}

func (m *Model) chooseModel() tea.Cmd {
	top := m.dialogs.Top()
	if _, ok := top.Selected(); !ok {
		return nil
	}
	// the row picked is the model sent, by position: the same label under two providers is two
	// models, and a lookup by name would hand back whichever comes first in Pi's list
	if top.Cursor < 0 || top.Cursor >= len(m.pickRows) {
		return nil
	}
	chosen := &m.pickRows[top.Cursor]
	provider, id := chosen.Provider, chosen.ID
	if m.modelPickFor == "default" { // from the Settings screen: save, do not switch
		m.modelPickFor = ""
		m.closeDialog()
		m.picker = m.settingsPicker()
		return m.defaultModelChosen(provider, id)
	}
	m.modelPickFor = ""
	m.picker = m.settingsPicker() // "" in chat, "settings" when it was opened from the Session tab
	m.closeDialog()
	be := m.be
	return func() tea.Msg {
		if be == nil {
			return errMsg{"model", fmt.Errorf("no session")}
		}
		if _, err := be.Call(context.Background(), map[string]any{"type": "set_model", "provider": provider, "modelId": id}); err != nil {
			return errMsg{"model", err}
		}
		return modelSetMsg{provider: provider, id: id}
	}
}

func (m *Model) chooseLevel() tea.Cmd {
	top := m.dialogs.Top()
	it, ok := top.Selected()
	if !ok {
		return nil
	}
	level := it.Label
	m.picker = ""
	m.closeDialog()
	m.thinking = level
	return m.call("thinking", map[string]any{"type": "set_thinking_level", "level": level})
}

type modelSetMsg struct{ provider, id string }
