package app

import (
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// sideSkills is the inventory the Skills section is drawn from: the Settings window's when it has read the
// folders more recently, else the startup scan's.
func (m *Model) sideSkills() (skills.Inventory, bool) {
	if m.set.skillsReady {
		return m.set.skills, true
	}
	return m.skillInv, m.skillInvOK
}

// skillCounts are the Skills section's totals: skills loaded, turned off, and loaded from the project.
type skillCounts struct{ loaded, off, project int }

// countSkills counts an inventory. A skill is loaded when Pi loads it (or, when Pi's list is not known,
// when its settings say it should be), off otherwise. A project skill is one under the session's folder,
// in `.pi/skills` or a project settings entry.
func countSkills(inv skills.Inventory) (c skillCounts, loaded []skills.Skill) {
	for _, s := range inv.Skills {
		if !s.Effective() {
			c.off++
			continue
		}
		c.loaded++
		loaded = append(loaded, s)
		if k := s.Origin.Kind; k == "project" || k == "settings-project" {
			c.project++
		}
	}
	return c, loaded
}

// skillsSection is the Skills section: a totals line that opens the Skills tab, then the first five loaded
// skills (the project's first), each of which opens its own switch. Without the skill folders read yet it
// counts the skills Pi reported.
func (m *Model) skillsSection() (sidebar.Section, bool) {
	sec := sidebar.Section{Title: "Skills", Cmd: "/skills"}
	if inv, ok := m.sideSkills(); ok && len(inv.Skills) > 0 {
		c, loaded := countSkills(inv)
		sort.SliceStable(loaded, func(i, j int) bool {
			pi, pj := loaded[i].Origin.Kind == "project", loaded[j].Origin.Kind == "project"
			if pi != pj {
				return pi
			}
			return strings.ToLower(loaded[i].Name) < strings.ToLower(loaded[j].Name)
		})
		sec.Entries = append(sec.Entries, sidebar.Entry{Ref: "view:skills", Label: "skills", Totals: totalsBadges(
			totalPart{c.loaded, "loaded", sidebar.KindNone}, totalPart{c.off, "off", sidebar.KindNone}, projectPart(c.project))})
		for i, s := range loaded {
			if i == maxSideEntries {
				sec.Entries = append(sec.Entries, moreLine(len(loaded)-i))
				break
			}
			sec.Entries = append(sec.Entries, sidebar.Entry{Label: s.Name, Ref: "skill:" + s.Name})
		}
		return sec, c.loaded+c.off > 0
	}
	if len(m.skills) == 0 {
		return sidebar.Section{}, false
	}
	sec.Entries = append(sec.Entries, sidebar.Entry{Ref: "view:skills", Label: "skills", Totals: totalsBadges(totalPart{len(m.skills), "loaded", sidebar.KindNone})})
	for i, name := range m.skills {
		if i == maxSideEntries {
			sec.Entries = append(sec.Entries, moreLine(len(m.skills)-i))
			break
		}
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: name, Ref: "skill:" + name})
	}
	return sec, true
}

// projectPart is "12 from the project", or nothing at zero.
func projectPart(n int) totalPart { return totalPart{n, "from the project", sidebar.KindNone} }
