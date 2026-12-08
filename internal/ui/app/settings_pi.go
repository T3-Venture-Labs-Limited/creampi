package app

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// The Pi settings that have no screen of their own are drawn from the typed table in
// internal/settings/schema.go: one collapsible section per group, a row per setting
// with its value and where it comes from, and an editor that suits its type.

// piOpenSection says whether a section is open. While a search is typed every
// section is, so a match is never hidden inside a closed one.
func (m *Model) piOpenSection(sec string) bool { return m.piOpen[sec] }

func (m *Model) piBody() tabBody {
	m.set.rows = nil
	q := strings.ToLower(strings.TrimSpace(m.settingsSearch()))
	var items []dialog.Item
	for _, sec := range settings.Sections() {
		specs := settings.In(sec)
		if q == "" {
			mark := "▸"
			if m.piOpenSection(sec) {
				mark = "▾"
			}
			items = append(items, dialog.Item{Label: mark + " " + sec, Hint: fmt.Sprint(len(specs))})
			m.set.rows = append(m.set.rows, setRow{kind: "pisection", text: sec})
			if !m.piOpenSection(sec) {
				continue
			}
		} else {
			items = append(items, dialog.Item{Label: sec, Header: true})
		}
		if sec == settings.SecTools {
			items = m.piToolRows(items)
		}
		for _, sp := range specs {
			items = m.piRows(items, sp)
		}
	}
	return tabBody{Items: items, Preview: m.piPreview(), Help: m.piHelp()}
}

func (m *Model) piRows(items []dialog.Item, sp settings.KeySpec) []dialog.Item {
	add := func(label, hint, find string, r setRow) {
		items = append(items, dialog.Item{Label: label, Hint: hint, Find: find})
		m.set.rows = append(m.set.rows, r)
	}
	if sp.Type != "modelmap" {
		add(sp.Label, m.piValue(sp), sp.Key, setRow{kind: "pikey", text: sp.Key})
		return items
	}
	entries := m.piEntries(sp)
	hint := "none"
	if len(entries) > 0 {
		hint = strings.Join([]string{fmt.Sprint(len(entries)), "set"}, " ")
	}
	items = append(items, dialog.Item{Label: sp.Label, Hint: hint, Header: true})
	find := sp.Key + " " + sp.Label // a search for the group finds its entries too
	for _, e := range entries {
		add("  "+e, m.piEntryValue(sp, e), find, setRow{kind: "pientry", text: sp.Key, sub: e})
	}
	add("  + add a model", "", find, setRow{kind: "piadd", text: sp.Key})
	return items
}

// piSwitchTools are the tools Pi registers inactive and that the Settings window gives a
// switch: what each is for, and the words a search finds it by.
var piSwitchTools = []struct{ name, label, help, find string }{
	{"codemode", "Code mode", "Lets the model write a short script that calls your other tools and reads only what it prints. Fewer round trips, less clutter in the context.", "codemode code mode script"},
	{"tool_search", "Tool search", "Lets the model look up a tool by what it does instead of carrying every tool's description. Useful when many extensions or MCP servers add tools.", "tool_search tool search"},
}

// piToolInfo is the running session's view of a tool, or just its name when the bridge has none.
func (m *Model) piToolInfo(name string) (ToolInfo, bool) {
	for _, ti := range m.mcp.inv.ToolInfo {
		if ti.Name == name {
			return ti, true
		}
	}
	return ToolInfo{Name: name}, false
}

// piToolRows are the code mode and tool search switches. They edit defaultTools at the
// chosen scope and also change the running session, as the Tools tab does.
func (m *Model) piToolRows(items []dialog.Item) []dialog.Item {
	for _, t := range piSwitchTools {
		items = append(items, dialog.Item{Label: t.label, Hint: m.piToolValue(t.name), Find: t.find + " defaultTools"})
		m.set.rows = append(m.set.rows, setRow{kind: "pitool", text: t.name})
	}
	return items
}

func (m *Model) piToolValue(name string) string {
	if m.set.set == nil {
		return "…"
	}
	sel := m.set.set.Tools()
	chosen := false
	for _, n := range sel.Tools {
		if n == name {
			chosen = true
		}
	}
	out := onOff(chosen) + " · " + sourceTag(sel.Source)
	if ti, have := m.piToolInfo(name); have && ti.Active != chosen {
		out += " · now " + onOff(ti.Active)
	}
	return out
}

// piValue is a row's value and where it comes from: "32768 · user", "on · default".
func (m *Model) piValue(sp settings.KeySpec) string {
	if m.set.set == nil {
		return "…"
	}
	v := m.set.set.Get(sp.Key)
	if sp.Secret {
		if v.Found && v.Source.Layer != settings.Default {
			return "set · " + sourceTag(v.Source)
		}
		return "not set"
	}
	if !v.Found {
		return "not set"
	}
	var text string
	switch {
	case sp.Type == "object":
		text = m.piObjectSummary(sp)
	case v.Raw.Type == gjson.True:
		text = "on"
	case v.Raw.Type == gjson.False:
		text = "off"
	case v.Raw.IsArray():
		var parts []string
		for _, x := range v.Raw.Array() {
			parts = append(parts, x.String())
		}
		text = strings.Join(parts, " ")
	default:
		text = settings.DisplayValue(sp.Key, v.Raw)
	}
	if text == "" {
		text = "empty"
	}
	return text + " · " + sourceTag(v.Source)
}

func (m *Model) piObjectSummary(sp settings.KeySpec) string {
	var parts []string
	for _, f := range sp.Fields {
		if v := m.set.set.Get(settings.Join(sp.Key, f)); v.Found {
			parts = append(parts, f+" "+v.Raw.Raw)
		}
	}
	if len(parts) == 0 {
		return "built-in"
	}
	return strings.Join(parts, ", ")
}

// piEntries are the models a per-model setting has an entry for, in name order.
func (m *Model) piEntries(sp settings.KeySpec) []string {
	if m.set.set == nil {
		return nil
	}
	var out []string
	for _, c := range m.set.set.Object(sp.Key) {
		out = append(out, c.Key)
	}
	sort.Strings(out)
	return out
}

func (m *Model) piEntryValue(sp settings.KeySpec, model string) string {
	if len(sp.Fields) == 0 { // a thinking level
		v := m.set.set.Get(settings.Join(sp.Key, model))
		return v.String() + " · " + sourceTag(v.Source)
	}
	var parts []string
	src := ""
	for _, f := range sp.Fields {
		if v := m.set.set.Get(settings.Join(sp.Key, model, f)); v.Found {
			parts = append(parts, f+" "+v.Raw.Raw)
			src = sourceTag(v.Source)
		}
	}
	return strings.Join(parts, ", ") + " · " + src
}

func (m *Model) piHelp() string {
	r, ok := m.currentRow()
	if !ok {
		return "enter change"
	}
	switch r.kind {
	case "pisection":
		return "enter open or close"
	case "pitool":
		return "enter switch · r reset"
	case "pientry":
		return "enter edit · d remove"
	case "piadd":
		return "enter add"
	}
	return "enter change · r reset"
}

// piPreview is the details pane for the highlighted row.
func (m *Model) piPreview() []string {
	r, ok := m.currentRow()
	if !ok || m.set.set == nil {
		return nil
	}
	if r.kind == "pisection" {
		return []string{"enter opens or closes this group. Searching shows every match, open or not."}
	}
	if r.kind == "pitool" {
		return m.piToolPreview(r.text)
	}
	sp := settings.SpecFor(r.text)
	out := []string{sp.Help, "", "key  " + r.text}
	if sp.TUIOnly {
		out = append(out, "", "plain pi only: this changes Pi's own terminal screen and has no effect inside creampi")
	}
	if sp.Secret {
		out = append(out, "", "shown only as set or not set: it can hold a password")
	}
	v := m.set.set.Get(r.text)
	if v.Found && len(v.Shadowed) > 0 {
		out = append(out, "overrides the "+sourceTag(v.Shadowed[0])+" value")
	}
	if sp.Default != nil {
		out = append(out, fmt.Sprintf("default  %v", sp.Default))
	}
	switch {
	case sp.Type == "int" && sp.Max != 0:
		out = append(out, fmt.Sprintf("from %d to %d", sp.Min, sp.Max))
	case sp.Type == "int":
		out = append(out, fmt.Sprintf("%d or more", sp.Min))
	}
	if sp.AgentOnly || sp.GlobalOnly {
		out = append(out, "read from your user settings only: project scope is ignored")
	}
	out = append(out, "", applyNote(sp.Apply))
	return out
}

func (m *Model) piToolPreview(name string) []string {
	var out []string
	for _, t := range piSwitchTools {
		if t.name == name {
			out = append(out, t.help)
		}
	}
	out = append(out, "", "key  defaultTools  (+"+name+" / -"+name+")")
	if ti, have := m.piToolInfo(name); have {
		out = append(out, "active in this session: "+onOff(ti.Active))
	}
	out = append(out, "saved at the scope above, and switched in the running session now", "r clears this scope's choice")
	return out
}

func applyNote(a settings.Apply) string {
	switch a {
	case settings.ApplyLive:
		return "takes effect at once"
	case settings.ApplyNext:
		return "read when the next session starts"
	case settings.ApplyReload:
		return "takes effect after Apply"
	}
	return "takes effect after Apply, which restarts Pi on this session"
}

func (m *Model) piKey(k string) (tea.Cmd, bool) {
	r, ok := m.currentRow()
	if !ok {
		return nil, k == "enter"
	}
	switch r.kind {
	case "pisection":
		if k == "enter" || k == "space" {
			if m.piOpen == nil {
				m.piOpen = map[string]bool{}
			}
			m.piOpen[r.text] = !m.piOpen[r.text]
			m.refreshSettings()
			return nil, true
		}
	case "pikey":
		sp := settings.SpecFor(r.text)
		switch k {
		case "enter", "space":
			return m.piEdit(sp), true
		case "r", "d":
			return m.piSave(sp, r.text, nil, true), true
		}
	case "pitool":
		ti, _ := m.piToolInfo(r.text)
		switch k {
		case "enter", "space":
			return m.editTool(ti, m.scopeLayer(), -1), true
		case "r", "d":
			return m.editTool(ti, m.scopeLayer(), settings.ToolInherit), true
		}
	case "pientry":
		sp := settings.SpecFor(r.text)
		switch k {
		case "enter", "space":
			return m.piEditEntry(sp, r.sub), true
		case "d", "r", "x":
			return m.piSave(sp, settings.Join(sp.Key, r.sub), nil, true), true
		}
	case "piadd":
		if k == "enter" || k == "space" {
			return m.piAdd(settings.SpecFor(r.text)), true
		}
	}
	return nil, false
}

// piSave asks to write (or, with del, to remove) one key at the chosen scope, through
// the same preview and safe write as every other setting.
func (m *Model) piSave(sp settings.KeySpec, key string, value any, del bool) tea.Cmd {
	if refused := m.piScopeRefusal(sp); refused != nil {
		return refused
	}
	layer := m.scopeLayer()
	label := sp.Label
	if label == "" {
		label = sp.Key
	}
	var after func() tea.Cmd
	if sp.Key == "hideThinkingBlock" { // creampi draws the reasoning, so it follows at once
		after = func() tea.Cmd { m.refreshReasoning(); return nil }
	}
	if sp.Key == "retry.enabled" && !del { // the one of these Pi can change in the running session
		on, _ := value.(bool)
		after = func() tea.Cmd { return m.call("auto-retry", map[string]any{"type": "set_auto_retry", "enabled": on}) }
	}
	if strings.HasPrefix(sp.Key, "subagents.") { // pi-subagents re-reads its settings on each launch
		after = m.agentSaved
	}
	return m.confirmEdits(saveJob{
		edits: []settings.Edit{{Layer: layer, Key: key, Value: value, Delete: del}},
		label: label, how: sp.Apply, after: after,
	})
}

// piScopeRefusal is the notice for a setting Pi reads from the user's settings only when the
// project scope is chosen, or nil. It is checked before a value is asked for.
func (m *Model) piScopeRefusal(sp settings.KeySpec) tea.Cmd {
	if m.scopeLayer() == settings.Project && (sp.AgentOnly || sp.GlobalOnly) {
		return m.showToast(sp.Label + " is read from your user settings only: press s to switch scope")
	}
	return nil
}

func (m *Model) piEdit(sp settings.KeySpec) tea.Cmd {
	if refused := m.piScopeRefusal(sp); refused != nil {
		return refused
	}
	cur := m.set.set.Get(sp.Key)
	switch sp.Type {
	case "bool":
		return m.piSave(sp, sp.Key, !(cur.Found && cur.Raw.Type == gjson.True), false)
	case "enum":
		now := cur.String()
		if cur.Raw.Type == gjson.True || cur.Raw.Type == gjson.False {
			now = strconv.FormatBool(cur.Raw.Bool())
		}
		m.chooseEnum(sp.Label, now, sp.Enum, func(v string) tea.Cmd { return m.piSave(sp, sp.Key, settings.Coerce(sp, v), false) })
	case "int":
		return m.piAskInt(sp, sp.Key, cur.String(), sp.Label)
	case "string":
		return m.piAskText(sp.Label, cur.String(), func(text string) tea.Cmd { return m.piSave(sp, sp.Key, text, false) })
	case "strings":
		var words []string
		for _, x := range cur.Raw.Array() {
			words = append(words, x.String())
		}
		return m.piAskText(sp.Label+" (words separated by spaces)", strings.Join(words, " "), func(text string) tea.Cmd {
			return m.piSave(sp, sp.Key, strings.Fields(text), false)
		})
	case "object":
		m.chooseEnum(sp.Label, "", sp.Fields, func(f string) tea.Cmd {
			now := m.set.set.Get(settings.Join(sp.Key, f))
			return m.piAskInt(sp, settings.Join(sp.Key, f), now.String(), sp.Label+": "+f)
		})
	}
	return nil
}

func (m *Model) piEditEntry(sp settings.KeySpec, model string) tea.Cmd {
	if len(sp.Fields) == 0 {
		m.chooseEnum(sp.Label+": "+model, m.set.set.Get(settings.Join(sp.Key, model)).String(), sp.Enum, func(v string) tea.Cmd {
			return m.piSave(sp, settings.Join(sp.Key, model), v, false)
		})
		return nil
	}
	m.chooseEnum(model, "", sp.Fields, func(f string) tea.Cmd {
		now := m.set.set.Get(settings.Join(sp.Key, model, f))
		return m.piAskInt(sp, settings.Join(sp.Key, model, f), now.String(), sp.Label+": "+model+" "+f)
	})
	return nil
}

// piAdd asks for a model, then what to set for it.
func (m *Model) piAdd(sp settings.KeySpec) tea.Cmd {
	return m.piAskText("Model (provider/model)", "", func(model string) tea.Cmd {
		model = strings.TrimSpace(model)
		if model == "" {
			return nil
		}
		return m.piEditEntry(sp, model) // runs after the model dialog has closed
	})
}

// piAskText asks for a line of text and hands it to do.
func (m *Model) piAskText(title, text string, do func(string) tea.Cmd) tea.Cmd {
	m.followUp = "setinput"
	m.set.input = do
	m.OpenDialog(dialog.Frame{Title: title, Input: true, Text: text, Help: "enter save · esc cancel"})
	return nil
}

// piAskInt asks for a whole number inside the setting's range, and refuses anything
// else without saving.
func (m *Model) piAskInt(sp settings.KeySpec, key, current, title string) tea.Cmd {
	return m.piAskText(title+rangeNote(sp), current, func(text string) tea.Cmd {
		v, err := parseSettingInt(sp, text)
		if err != nil {
			return m.showToast(sp.Label + ": " + err.Error() + " · nothing saved")
		}
		return m.piSave(sp, key, v, false)
	})
}

func rangeNote(sp settings.KeySpec) string {
	switch {
	case sp.Max != 0:
		return fmt.Sprintf(" (%d to %d)", sp.Min, sp.Max)
	case sp.Min > 0:
		return fmt.Sprintf(" (%d or more)", sp.Min)
	}
	return ""
}

func parseSettingInt(sp settings.KeySpec, text string) (any, error) {
	text = strings.TrimSpace(text)
	if sp.AutoOK && strings.EqualFold(text, "auto") {
		return "auto", nil
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return nil, fmt.Errorf("enter a whole number")
	}
	switch {
	case sp.Max != 0 && (n < sp.Min || n > sp.Max):
		return nil, fmt.Errorf("must be from %d to %d", sp.Min, sp.Max)
	case n < sp.Min:
		return nil, fmt.Errorf("must be %d or more", sp.Min)
	}
	return n, nil
}
