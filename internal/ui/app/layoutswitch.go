package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
)

// layoutName is the layout in force: the sidebar or the one-line header.
func (m *Model) layoutName() string {
	if m.showLanding() { // the start screen draws neither: report the layout the first message will bring
		if m.sidebarShown && m.canShowSidebar() {
			return "sidebar"
		}
		return "header"
	}
	if m.Layout().Sidebar.Empty() {
		return "header"
	}
	return "sidebar"
}

// canShowSidebar reports whether the window is big enough for the sidebar.
func (m *Model) canShowSidebar() bool {
	return m.w >= layout.WideMinCols && m.h >= layout.WideMinRows
}

// toggleLayout is ctrl+b: switch between the sidebar and the header, and
// remember the choice. In a window too small for the sidebar it says why
// nothing changes.
func (m *Model) toggleLayout() tea.Cmd {
	if !m.canShowSidebar() {
		return m.showToast(fmt.Sprintf("the sidebar needs a window of at least %d×%d: the header is showing", layout.WideMinCols, layout.WideMinRows))
	}
	m.sidebarShown = !m.sidebarShown
	m.detailsOpen, m.detailsByFocus = false, false
	hide := !m.sidebarShown
	return m.saveConfig(func(f *config.File) { f.Compact = hide })
}

// ToggleDetails is ctrl+d: open or close the details panel under the header.
// With the sidebar showing there is nothing to open (the sidebar is the details).
func (m *Model) ToggleDetails() {
	if m.showLanding() {
		m.toast, m.toastKind = "nothing to show yet: the start screen has it all", "info"
		return
	}
	if !m.Layout().Sidebar.Empty() {
		m.toast, m.toastKind = "the sidebar already shows the details · ctrl+b for the header", "info"
		return
	}
	m.detailsOpen, m.detailsByFocus = !m.detailsOpen, false // the user's own toggle: it stays until toggled
}
