package app

import (
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// Extension status entries (ponytail's mode, pi-lens' LSP state, Langfuse, ...) are shown with the
// session facts: the sidebar's Status section and the details panel under the header (and, since
// that screen has neither, one line on the start screen). The status line above the prompt keeps only creampi's own short-lived state.

type statusEntry struct {
	key, text string
	warn      bool // drawn in the warning colour, whatever the extension sent
}

// statusEntries lists the extension status entries in the order they first appeared.
func (m *Model) statusEntries() []statusEntry {
	var out []statusEntry
	for _, k := range m.statusKeys {
		t := strings.TrimSpace(strings.ReplaceAll(cleanStatus(k, m.statuses[k]), "\n", " "))
		if t == "" {
			continue
		}
		warn := k == "pi-lens-lsp" && strings.Contains(strings.ToLower(t), "fail")
		out = append(out, statusEntry{key: k, text: t, warn: warn})
	}
	return out
}

// statusSection is the sidebar's Status section, absent while no extension has an entry.
func (m *Model) statusSection() (sidebar.Section, bool) {
	var sec sidebar.Section
	for _, e := range m.statusEntries() {
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: e.text, Info: true, Warn: e.warn, Plain: true})
	}
	sec.Title = "Status"
	return sec, len(sec.Entries) > 0
}

// statusJoined is the entries on one line, joined by " · ", for the start screen (which has no
// sidebar). The header does not show them.
func (m *Model) statusJoined() string {
	var bits []string
	for _, e := range m.statusEntries() {
		style := m.styles.Subtle
		if e.warn {
			style = m.styles.Warn
		}
		bits = append(bits, style.Render(e.text))
	}
	return strings.Join(bits, m.styles.Faint.Render(" · "))
}
