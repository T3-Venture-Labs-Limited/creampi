package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// setRow is one selectable row of the current tab, in item order.
type setRow struct {
	kind  string // defmodel, defthinking, pattern, addpattern, viewmodels, editmodels; pisection, pikey, pientry, piadd
	index int    // pattern index
	text  string // pattern text, or a Pi setting's key
	sub   string // a model id, for the per-model rows
}

type modelsLoadedMsg struct {
	models []modelInfo
	err    string
}

type editorDoneMsg struct {
	path string
	err  error
}

// fetchModels reads Pi's available models without opening the picker.
func (m *Model) fetchModels() tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_available_models"})
		if err != nil {
			return modelsLoadedMsg{err: err.Error()}
		}
		var d struct {
			Models []modelInfo `json:"models"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return modelsLoadedMsg{err: "bad model list"}
		}
		return modelsLoadedMsg{models: d.Models}
	}
}

func (m *Model) modelsLoaded(msg modelsLoadedMsg) tea.Cmd {
	if msg.err == "" {
		m.models = msg.models
	}
	m.refreshSettings()
	return nil
}

func (m *Model) settingsModels() []settings.Model {
	out := make([]settings.Model, 0, len(m.models))
	for _, md := range m.models {
		out = append(out, settings.Model{Provider: md.Provider, ID: md.ID, Name: md.Name})
	}
	return out
}

func valueWithSource(v settings.Value, def string) string {
	if !v.Found {
		return def
	}
	return settings.DisplayValue("", v.Raw) + " · " + sourceTag(v.Source)
}

func (m *Model) enabledPatterns() ([]string, settings.Value) {
	v := m.set.set.Get("enabledModels")
	var out []string
	if v.Found && v.Raw.IsArray() {
		v.Raw.ForEach(func(_, e gjson.Result) bool {
			out = append(out, e.String())
			return true
		})
	}
	return out, v
}

// modelsBody builds the Models tab and records its selectable rows.
func (m *Model) modelsBody() tabBody {
	set := m.set.set
	var items []dialog.Item
	var rows []setRow
	hdr := func(s string) { items = append(items, dialog.Item{Label: s, Header: true}) }
	row := func(r setRow, label, hint string) {
		items = append(items, dialog.Item{Label: label, Hint: hint})
		rows = append(rows, r)
	}
	hdr("Defaults · used by new sessions")
	prov, mod := set.Get("defaultProvider"), set.Get("defaultModel")
	cur := "automatic"
	src := "default"
	if mod.Found {
		cur = strings.Trim(prov.String()+"/"+mod.String(), "/")
		src = sourceTag(mod.Source)
	}
	row(setRow{kind: "defmodel"}, "Default model", cur+" · "+src)
	th := set.Get("defaultThinkingLevel")
	row(setRow{kind: "defthinking"}, "Default thinking level", valueWithSource(th, "medium"))

	pats, ev := m.enabledPatterns()
	title := "Cycle list · enabledModels"
	if ev.Found {
		title += " · " + sourceTag(ev.Source)
	} else {
		title += " · all models"
	}
	hdr(title)
	avail := m.settingsModels()
	for i, p := range pats {
		hint := "no models match"
		if n := len(settings.MatchModels(p, avail)); n == 1 {
			hint = "1 model"
		} else if n > 1 {
			hint = fmt.Sprintf("%d models", n)
		}
		if len(avail) == 0 {
			hint = "…"
		}
		row(setRow{kind: "pattern", index: i, text: p}, p, hint)
	}
	row(setRow{kind: "addpattern"}, "+ add a pattern", "")
	hdr("models.json")
	row(setRow{kind: "viewmodels"}, "View models.json", "secrets hidden")
	row(setRow{kind: "editmodels"}, "Open models.json in your editor", "")
	m.set.rows = rows
	return tabBody{Items: items, Preview: m.modelsPreview(), Help: "enter edit · n add · d remove · r reset"}
}

func (m *Model) currentRow() (setRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.set.rows) {
		return setRow{}, false
	}
	return m.set.rows[top.Cursor], true
}

func (m *Model) modelsPreview() []string {
	r, ok := m.currentRow()
	if !ok {
		return nil
	}
	set := m.set.set
	switch r.kind {
	case "pattern":
		return m.patternPreview(r.text)
	case "defmodel":
		out := []string{"used when a new session starts; this session keeps its model"}
		if v := set.Get("defaultModel"); len(v.Shadowed) > 0 {
			out = append(out, "overrides "+sourceTag(v.Shadowed[0])+" value")
		}
		return out
	case "addpattern":
		return []string{"exact ids, case-insensitive globs (anthropic/*sonnet*), fuzzy text, and :high style suffixes"}
	case "viewmodels", "editmodels":
		return []string{filepath.Join(m.agentDir, "models.json"), "edits take effect after Apply"}
	}
	return nil
}

// patternPreview lists which available models a pattern selects.
func (m *Model) patternPreview(p string) []string {
	if strings.TrimSpace(p) == "" {
		return []string{"type a pattern: exact id, glob (anthropic/*sonnet*), or fuzzy text"}
	}
	if len(m.models) == 0 {
		return []string{"reading Pi's available models…"}
	}
	ms := settings.MatchModels(p, m.settingsModels())
	if len(ms) == 0 {
		return []string{"matches no available model"}
	}
	out := []string{fmt.Sprintf("matches %d of %d available:", len(ms), len(m.models))}
	for i, x := range ms {
		if i == 6 {
			out = append(out, fmt.Sprintf("… and %d more", len(ms)-i))
			break
		}
		how := ""
		if x.How == "fuzzy" {
			how = "  ~fuzzy"
		}
		out = append(out, "  "+x.Model.Ref()+how)
	}
	if _, lvl := settings.SplitThinking(p); lvl != "" {
		out = append(out, "thinking level "+lvl+" when chosen")
	}
	return out
}

// modelsKey handles the Models tab's keys.
func (m *Model) modelsKey(k string) (tea.Cmd, bool) {
	r, ok := m.currentRow()
	switch k {
	case "enter":
		if !ok {
			return nil, true
		}
		return m.modelsActivate(r), true
	case "n":
		return m.editPattern(-1, ""), true
	case "d", "x":
		if ok && r.kind == "pattern" {
			return m.removePattern(r.index), true
		}
		return nil, true
	case "r":
		if !ok {
			return nil, true
		}
		return m.modelsReset(r), true
	}
	return nil, false
}

func (m *Model) modelsActivate(r setRow) tea.Cmd {
	switch r.kind {
	case "defmodel":
		m.modelPickFor = "default"
		if len(m.models) == 0 {
			return func() tea.Msg { return modelsMsg{err: "no models"} }
		}
		m.openModelPicker(m.models, "")
		return nil
	case "defthinking":
		cur := m.set.set.Get("defaultThinkingLevel").String()
		m.chooseEnum("Default thinking level", cur, settings.ThinkingLevels(), func(v string) tea.Cmd {
			return m.confirmEdits(saveJob{
				edits: []settings.Edit{{Layer: m.scopeLayer(), Key: "defaultThinkingLevel", Value: v}},
				label: "default thinking " + v, how: settings.ApplyNext,
			})
		})
		return nil
	case "pattern":
		return m.editPattern(r.index, r.text)
	case "addpattern":
		return m.editPattern(-1, "")
	case "viewmodels":
		return m.viewModelsJSON()
	case "editmodels":
		return m.editModelsJSON()
	}
	return nil
}

func (m *Model) editPattern(index int, text string) tea.Cmd {
	m.set.patIndex = index
	m.followUp = "setpattern"
	title := "Add a model pattern"
	if index >= 0 {
		title = "Edit pattern"
	}
	m.OpenDialog(dialog.Frame{Title: title, Input: true, Text: text, Placeholder: "e.g. anthropic/*sonnet*", Help: "enter save · esc cancel", Preview: m.patternPreview(text)})
	return nil
}

func (m *Model) patternTyped() {
	if top := m.dialogs.Top(); top != nil {
		top.Preview = m.patternPreview(top.Text)
	}
}

func (m *Model) savePattern(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	idx := m.set.patIndex
	m.followUp = ""
	m.closeDialog()
	m.picker = m.settingsPicker()
	if text == "" {
		return m.showToast("a pattern is needed")
	}
	pats, _ := m.enabledPatterns()
	next := append([]string(nil), pats...)
	if idx >= 0 && idx < len(next) {
		next[idx] = text
	} else {
		next = append(next, text)
	}
	return m.confirmEdits(saveJob{
		edits: []settings.Edit{{Layer: m.scopeLayer(), Key: "enabledModels", Value: next}},
		label: "model patterns", how: settings.ApplyRestart,
	})
}

func (m *Model) removePattern(idx int) tea.Cmd {
	pats, _ := m.enabledPatterns()
	if idx < 0 || idx >= len(pats) {
		return nil
	}
	next := append(append([]string(nil), pats[:idx]...), pats[idx+1:]...)
	edit := settings.Edit{Layer: m.scopeLayer(), Key: "enabledModels", Value: next}
	if len(next) == 0 {
		edit = settings.Edit{Layer: m.scopeLayer(), Key: "enabledModels", Delete: true}
	}
	return m.confirmEdits(saveJob{edits: []settings.Edit{edit}, label: "model patterns", how: settings.ApplyRestart})
}

// modelsReset removes a key from the chosen scope (never writes the default).
func (m *Model) modelsReset(r setRow) tea.Cmd {
	var key, label string
	var how settings.Apply
	switch r.kind {
	case "defthinking":
		key, label, how = "defaultThinkingLevel", "default thinking reset", settings.ApplyNext
	case "pattern", "addpattern":
		key, label, how = "enabledModels", "model patterns reset", settings.ApplyRestart
	case "defmodel":
		return m.confirmEdits(saveJob{
			edits: []settings.Edit{
				{Layer: m.scopeLayer(), Key: "defaultProvider", Delete: true},
				{Layer: m.scopeLayer(), Key: "defaultModel", Delete: true},
			},
			label: "default model reset", how: settings.ApplyNext,
		})
	default:
		return nil
	}
	return m.confirmEdits(saveJob{edits: []settings.Edit{{Layer: m.scopeLayer(), Key: key, Delete: true}}, label: label, how: how})
}

// defaultModelChosen saves the model picked in the Models tab as the default.
func (m *Model) defaultModelChosen(provider, id string) tea.Cmd {
	return m.confirmEdits(saveJob{
		edits: []settings.Edit{
			{Layer: m.scopeLayer(), Key: "defaultProvider", Value: provider},
			{Layer: m.scopeLayer(), Key: "defaultModel", Value: id},
		},
		label: "default model " + provider + "/" + id, how: settings.ApplyNext,
	})
}

func (m *Model) modelsJSONPath() string { return filepath.Join(m.agentDir, "models.json") }

// viewModelsJSON shows models.json with secret values hidden.
func (m *Model) viewModelsJSON() tea.Cmd {
	b, err := os.ReadFile(m.modelsJSONPath())
	if err != nil {
		return m.showToast("no models.json in " + m.agentDir)
	}
	red, err := settings.RedactJSON(b)
	if err != nil {
		return m.showToast("models.json does not parse: " + err.Error())
	}
	m.picker = "setview"
	f := dialog.Frame{Title: "models.json · secrets hidden", Help: "↑↓ scroll · esc back"}
	for _, ln := range strings.Split(strings.TrimRight(string(red), "\n"), "\n") {
		f.Items = append(f.Items, dialog.Item{Label: ln})
	}
	m.OpenDialog(f)
	return nil
}

// editModelsJSON hands the terminal to $VISUAL/$EDITOR while Pi is idle.
func (m *Model) editModelsJSON() tea.Cmd {
	if m.working {
		return m.showToast("wait until Pi is idle to edit models.json")
	}
	if m.execEditor != nil {
		return m.execEditor(m.modelsJSONPath())
	}
	return realEditor(m.modelsJSONPath())
}

func realEditor(path string) tea.Cmd {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
	}
	return editorCmd(ed, path)
}

// editorCmd hands the terminal to the editor command line ed, opened on path.
func editorCmd(ed, path string) tea.Cmd {
	parts := strings.Fields(ed)
	// Only a program that exists on PATH (or by absolute path) is started.
	bin, err := exec.LookPath(parts[0])
	if err != nil {
		return func() tea.Msg { return editorDoneMsg{path: path, err: fmt.Errorf("editor %q not found", parts[0])} }
	}
	// The user's own configured editor, opened on one fixed file: running it is the feature.
	c := exec.Command(bin, append(parts[1:], path)...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: path, err: err} })
}

func (m *Model) editorDone(msg editorDoneMsg) tea.Cmd {
	if v := m.sec.vault; v != nil && msg.path == v.Path { // the secrets file: read what was saved and send it to Pi
		if msg.err != nil {
			return m.showToastKind("the editor exited with an error", "warning")
		}
		return m.reloadSecrets()
	}
	if m.promptEditFile != "" && msg.path == m.promptEditFile {
		return m.promptEdited(msg)
	}
	if msg.err != nil {
		return m.showToast("editor: " + msg.err.Error())
	}
	if strings.HasSuffix(msg.path, ".md") { // an agent file: its prompt may have changed
		m.reloadAgentsNow()
		return m.showToast("agent file saved · applies to the next subagent run")
	}
	b, err := os.ReadFile(msg.path)
	if err == nil && !json.Valid(b) {
		return m.showToast(filepath.Base(msg.path) + " no longer parses: Pi will ignore it until it is fixed")
	}
	m.addPending(filepath.Base(msg.path)+" edited", settings.ApplyReload)
	m.refreshSettings()
	return m.showToast(filepath.Base(msg.path) + " edited · Apply to use it")
}
