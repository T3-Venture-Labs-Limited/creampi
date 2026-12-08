package app

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// The /problems window lists everything creampi knows is wrong: first the extensions that failed to load, then
// every error and warning that pi-lens reported, errors first. Enter on a diagnostic puts @file:line in the prompt.

// problem is one row of the window.
type problem struct {
	ext   string // an extension that failed to load: its name; else ""
	why   string // why it failed
	sev   string // "error" or "warning"
	path  string
	line  int
	label string
}

// problemRows are the rows, filtered by text.
func (m *Model) problemRows(filter string) []problem {
	var rows []problem
	for _, e := range m.exts {
		if !m.extFailed(e) {
			continue
		}
		why := m.extFailure(e)
		p := problem{ext: e.Name, why: why, label: "✗ " + e.Name + "  failed to load"}
		if why != "" {
			p.label += ": " + why
		}
		rows = append(rows, p)
	}
	var diags []problem
	for _, f := range m.lens.Files() {
		for _, d := range f.Diags {
			if d.Severity != "error" && d.Severity != "warning" {
				continue
			}
			mark := "!"
			if d.Severity == "error" {
				mark = "✗"
			}
			loc := m.relPath(f.Path)
			if d.Line > 0 {
				loc += fmt.Sprintf(":%d", d.Line)
			}
			msg := strings.Join(strings.Fields(d.Message), " ")
			diags = append(diags, problem{sev: d.Severity, path: f.Path, line: d.Line, label: mark + " " + loc + "  " + msg})
		}
	}
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if a.sev != b.sev {
			return a.sev == "error"
		}
		if a.path != b.path {
			return a.path < b.path
		}
		return a.line < b.line
	})
	rows = append(rows, diags...)
	if q := strings.ToLower(strings.TrimSpace(filter)); q != "" {
		kept := rows[:0:0]
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.label), q) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	return rows
}

// extFailure is why an extension failed to load, as far as Pi said.
func (m *Model) extFailure(e pi.Extension) string {
	for p, err := range m.extErr {
		if err == "" {
			continue
		}
		if e.Path != "" && (p == e.Path || strings.HasPrefix(p, e.Path)) || e.Name != "" && strings.Contains(p, e.Name) {
			return strings.Join(strings.Fields(err), " ")
		}
	}
	return ""
}

func (m *Model) problemsFrame(filter string) dialog.Frame {
	f := dialog.Frame{
		Title: "Problems", Large: true, ShowFilter: true, Filter: filter,
		Help: "enter put @file:line in the prompt · / search · g G first last · esc close",
	}
	rows := m.problemRows(filter)
	for _, r := range rows {
		f.Items = append(f.Items, dialog.Item{Label: r.label})
	}
	if len(rows) == 0 {
		msg := "no problems"
		if filter != "" {
			msg = "nothing matches"
		}
		f.Items = append(f.Items, dialog.Item{Label: msg, Header: true})
	}
	return f
}

// openProblems opens the window, or says where diagnostics come from when there is nothing to list.
func (m *Model) openProblems() tea.Cmd {
	failed := false
	for _, e := range m.exts {
		failed = failed || m.extFailed(e)
	}
	if !m.lensLoaded() && !failed {
		return m.showToast("diagnostics come from the pi-lens extension, which is not loaded")
	}
	m.palette = false
	m.picker = "problems"
	m.OpenDialog(m.problemsFrame(""))
	return nil
}

// refreshProblems rebuilds the rows after the search changed.
func (m *Model) refreshProblems() {
	top := m.dialogs.Top()
	if top == nil || m.picker != "problems" {
		return
	}
	top.Items = m.problemsFrame(top.Filter).Items
	if top.Cursor >= len(top.Selectable()) {
		top.Cursor = 0
	}
}

// problemsAccept is Enter: a diagnostic goes into the prompt as @file:line and the prompt gets the keyboard; an
// extension that failed opens the Packages tab.
func (m *Model) problemsAccept() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	rows := m.problemRows(top.Filter)
	if top.Cursor < 0 || top.Cursor >= len(rows) {
		return nil
	}
	r := rows[top.Cursor]
	m.picker = ""
	m.closeDialog()
	if r.ext != "" {
		return m.openSettings(setPackages)
	}
	m.insertLensRef(fmt.Sprintf("lens:%s:%d", r.path, r.line))
	m.setFocus(keys.Editor)
	return nil
}
