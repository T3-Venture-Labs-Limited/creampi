package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/guide"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

type skillsLoadedMsg struct {
	inv   skills.Inventory
	profs []profState // the other profiles' settings and skills, read with the same call
}

func (m *Model) homeDir() string {
	if m.home != "" {
		return m.home
	}
	h, _ := os.UserHomeDir()
	return h
}

// loadSkills walks the skill folders off the UI goroutine and marks which
// skills Pi reports as loaded (the `skill` entries of get_commands).
func (m *Model) loadSkills() tea.Cmd {
	if m.set.set == nil {
		return nil
	}
	set, cwd, home, cmds := m.set.set, m.cwd, m.homeDir(), append(m.commands[:0:0], m.commands...)
	others := m.otherProfiles()
	return func() tea.Msg {
		inv := skills.Discover(skills.Options{Home: home, Cwd: cwd, Set: set})
		inv.MarkLoaded(cmds, len(cmds) > 0)
		return skillsLoadedMsg{inv: inv, profs: readProfiles(others, cwd, home)}
	}
}

func (m *Model) skillsLoaded(msg skillsLoadedMsg) tea.Cmd {
	m.set.skills, m.set.skillsReady = msg.inv, true
	if msg.profs != nil || len(m.otherProfiles()) == 0 {
		m.set.profs = msg.profs
	}
	m.refreshSettings()
	return nil
}

func (m *Model) skillMark(s skills.Skill) string {
	switch {
	case s.Disagree && m.hasPendingReload():
		return "…" // expected: a saved change waits for Apply
	case s.Disagree:
		return "?"
	case s.Collision != "":
		return "⇄"
	case s.Effective():
		return "✓"
	}
	return "×"
}

// skillsBody builds the Skills tab and records its rows.
func (m *Model) skillsBody() tabBody {
	m.set.rows = nil
	m.set.skillRows = nil
	if !m.set.skillsReady {
		return tabBody{Items: []dialog.Item{{Label: "reading skills…", Header: true}}}
	}
	var items []dialog.Item
	counts := map[string]int{}
	for _, s := range m.set.skills.Skills {
		counts[s.Origin.Label()]++
	}
	group := ""
	for _, s := range m.set.skills.Skills {
		if g := s.Origin.Label(); g != group { // skills come grouped by where they were found
			group = g
			items = append(items, dialog.Item{Label: fmt.Sprintf("%s (%d)", g, counts[g]), Header: true})
		}
		items = append(items, m.skillItem(s))
		m.set.skillRows = append(m.set.skillRows, s)
		m.set.rows = append(m.set.rows, setRow{kind: "skill"})
	}
	if len(items) == 0 {
		items = []dialog.Item{{Label: "no skills found", Header: true}}
	}
	return tabBody{Items: items, Preview: m.skillPreview(), Help: m.skillsHelp()}
}

func (m *Model) skillHint(s skills.Skill) string {
	src := s.Source
	if s.Disagree {
		src = "?"
		if m.hasPendingReload() {
			src = "changes at Apply"
		}
	}
	h := src
	if m.skillOff(s.File) {
		h = "off this session · " + h
	}
	return fmt.Sprintf("%s · ≈%d tok", h, s.Tokens)
}

func (m *Model) currentSkill() (skills.Skill, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.set.skillRows) {
		return skills.Skill{}, false
	}
	return m.set.skillRows[top.Cursor], true
}

func scopeWord(w skills.Want) string {
	if w == skills.Inherit {
		return "inherits"
	}
	return string(w)
}

func (m *Model) skillPreview() []string {
	s, ok := m.currentSkill()
	if !ok {
		return nil
	}
	opts := skills.Options{Home: m.homeDir(), Cwd: m.cwd, Set: m.set.set}
	out := []string{ansi.Truncate(strings.Join(strings.Fields(s.Description), " "), 76, "…")}
	out = append(out, s.Origin.Label()+" · "+s.File)
	if m.ownSkill(s) { // Pi's settings do not govern it: the user and project lines would say what is not so
		line := "creampi's own: Agent guide in Appearance turns it off for good"
		if m.skillOff(s.File) {
			line += " · session: off"
		}
		return append(out, line)
	}
	line := "user: " + scopeWord(skills.LayerSays(m.set.set, opts, s, settings.User))
	if m.set.set.ProjectTrusted() {
		line += " · project: " + scopeWord(skills.LayerSays(m.set.set, opts, s, settings.Project))
	} else {
		line += " · project: not trusted"
	}
	if m.skillOff(s.File) {
		line += " · session: off"
	}
	out = append(out, line)
	if pl := m.profilesLine(s); pl != "" {
		out = append(out, pl)
	}
	out = append(out, "updated from: "+m.skillSourceOf(s).text)
	switch {
	case s.Disagree:
		state := "not loaded"
		if s.Loaded {
			state = "loaded"
		}
		out = append(out, "? Pi says "+state+" although the settings say otherwise; Pi's state is shown")
	case s.Collision != "":
		out = append(out, "⇄ same name as "+s.Collision+": Pi keeps the first one")
	}
	return out
}

// ownSkill says whether the skill is the one creampi wrote for the model. Pi's settings do not govern a skill an extension
// supplies, so only the session switch and the Agent guide setting act on it.
func (m *Model) ownSkill(s skills.Skill) bool { return guide.Own(guide.DataDir(m.homeDir()), s.File) }

// skillsKey handles the Skills tab's keys.
func (m *Model) skillsKey(k string) (tea.Cmd, bool) {
	s, ok := m.currentSkill()
	if !ok {
		return nil, k == "enter"
	}
	if m.ownSkill(s) {
		switch k {
		case "enter", "space", "u", "p", "r", "P", "C", "m", "M", "U":
			return m.showToast("creampi's own skill: o for this session, Agent guide in Appearance for good"), true
		}
	}
	switch k {
	case "enter", "space":
		return m.toggleSkill(s, m.scopeLayer()), true
	case "u":
		return m.toggleSkill(s, settings.User), true
	case "p":
		return m.toggleSkill(s, settings.Project), true
	case "r":
		return m.editSkill(s, m.scopeLayer(), skills.Inherit), true
	case "o":
		return m.sessionToggleSkill(s), true
	case "P":
		return m.skillOtherProfile(s), true
	case "C":
		return m.askCopySkill(s), true
	case "m", "M": // many: `a` is Apply in every Settings window, so the group keys are m and M
		return m.skillsGroupKey(k, s), true
	case "U":
		return m.skillUpdate(s), true
	}
	return nil, false
}

// skillsHelp is the Skills tab's key line.
func (m *Model) skillsHelp() string {
	h := "enter toggle · u user · p project · o session · r reset · m/M group · C copy · U update"
	if len(m.otherProfiles()) > 0 {
		h = strings.Replace(h, "· C copy", "· P profile · C copy", 1)
	}
	return h
}

// toggleSkill turns the skill off if Pi has it on, else on, at one scope.
func (m *Model) toggleSkill(s skills.Skill, layer settings.Layer) tea.Cmd {
	want := skills.Off
	if !s.Effective() {
		want = skills.On
	}
	return m.editSkill(s, layer, want)
}

func (m *Model) editSkill(s skills.Skill, layer settings.Layer, want skills.Want) tea.Cmd {
	if layer == settings.Project && !m.set.set.ProjectTrusted() {
		return m.showToast("project scope needs a trusted project: open plain `pi` there and trust it")
	}
	opts := skills.Options{Home: m.homeDir(), Cwd: m.cwd, Set: m.set.set}
	edits, err := skills.Plan(m.set.set, opts, s, layer, want)
	if err != nil {
		return m.showToast("skill: " + err.Error())
	}
	if len(edits) == 0 {
		return m.showToast("nothing to change at " + string(layer) + " scope")
	}
	what := map[skills.Want]string{skills.On: "on", skills.Off: "off", skills.Inherit: "reset"}[want]
	return m.confirmEdits(saveJob{
		edits: edits, label: "skill " + s.Name + " " + what + " (" + string(layer) + ")",
		how:   settings.ApplyReload,
		after: func() tea.Cmd { return m.loadSkills() },
	})
}

// sessionToggleSkill switches a loaded skill off (or back on) for this session
// only. It needs no Apply and writes no settings file.
func (m *Model) sessionToggleSkill(s skills.Skill) tea.Cmd {
	off := m.skillOff(s.File)
	if !off && !s.Effective() {
		return m.showToast("only a loaded skill can be turned off for this session")
	}
	return tea.Batch(m.toggleSkillOff(s.File, !off), func() tea.Msg { return skillsLoadedMsg{inv: m.set.skills, profs: m.set.profs} })
}

var _ = filepath.Join

// hasPendingReload reports whether a saved change is waiting for Apply, which is
// the usual reason for Pi's loaded state to differ from the settings.
func (m *Model) hasPendingReload() bool { return len(m.applying.pending) > 0 }
