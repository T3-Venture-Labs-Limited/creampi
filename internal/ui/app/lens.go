package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lens"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// BridgeEvent is a push from the companion extension (a topic and its data).
type BridgeEvent struct {
	Topic string
	Data  json.RawMessage
}

// maxLensFiles caps the sidebar list; the rest is counted.
const maxLensFiles = 12

// lensEvent takes a forwarded pi-lens event into the diagnostics store.
func (m *Model) lensEvent(ev BridgeEvent) {
	if ev.Topic != "lens" {
		return
	}
	var e struct {
		Name    string          `json:"name"`
		Payload json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(ev.Data, &e) != nil {
		return
	}
	m.lens.Apply(e.Name, e.Payload)
}

// resetLens forgets diagnostics on a new session or another folder.
func (m *Model) resetLens() { m.lens.Reset() }

// lensLoaded reports whether pi-lens is running in Pi: it has sent an event, or
// it set its LSP status, or it is a listed extension.
func (m *Model) lensLoaded() bool {
	if m.lens.Seen {
		return true
	}
	if _, ok := m.statuses["pi-lens-lsp"]; ok {
		return true
	}
	for _, e := range m.exts {
		if strings.Contains(e.Name, "pi-lens") {
			return true
		}
	}
	return false
}

// relPath shows a path relative to the working folder when it is inside it.
func (m *Model) relPath(p string) string {
	if m.cwd != "" {
		if rel, err := filepath.Rel(m.cwd, p); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return p
}

// lensSection is the Diagnostics section, absent when pi-lens is not loaded: a totals line (errors and
// warnings in their colours) that opens the problems window, then the first five files.
func (m *Model) lensSection() (sidebar.Section, bool) {
	if !m.lensLoaded() {
		return sidebar.Section{}, false
	}
	sec := sidebar.Section{Title: "Diagnostics", Cmd: "/problems"}
	files := m.lens.Files()
	if len(files) == 0 {
		sec.Entries = []sidebar.Entry{{Ref: "view:problems", Label: "no problems", Totals: []sidebar.Badge{{Text: "✓ no problems", Kind: sidebar.KindAdded}}}}
		return sec, true
	}
	e, w := m.lens.Totals()
	sec.Entries = append(sec.Entries, sidebar.Entry{Ref: "view:problems", Label: "problems", Totals: totalsBadges(
		totalPart{e, nounFor(e, "error"), sidebar.KindError}, totalPart{w, nounFor(w, "warning"), sidebar.KindWarning})})
	for i, f := range files {
		if i == maxSideEntries {
			sec.Entries = append(sec.Entries, moreLine(len(files)-i))
			break
		}
		ref := fmt.Sprintf("lens:%s:%d", f.Path, f.FirstLine())
		en := sidebar.Entry{Label: m.relPath(f.Path), Ref: ref, Lead: "!", Kind: sidebar.KindWarning}
		if f.Errors() > 0 {
			en.Lead, en.Kind = "✗", sidebar.KindError
		}
		if n := f.Errors(); n > 0 {
			en.Badges = append(en.Badges, sidebar.Badge{Text: fmt.Sprintf("%dE", n), Kind: sidebar.KindError})
		}
		if n := f.Warnings(); n > 0 {
			en.Badges = append(en.Badges, sidebar.Badge{Text: fmt.Sprintf("%dW", n), Kind: sidebar.KindWarning})
		}
		if f.Pending {
			en.Badges = append(en.Badges, sidebar.Badge{Text: "…", Kind: sidebar.KindNone})
		}
		sec.Entries = append(sec.Entries, en)
	}
	return sec, true
}

// nounFor is the noun for n of them: "1 error", "5 errors".
func nounFor(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

func lensMark(f lens.File) string {
	var parts []string
	if n := f.Errors(); n > 0 {
		parts = append(parts, fmt.Sprintf("%dE", n))
	}
	if n := f.Warnings(); n > 0 {
		parts = append(parts, fmt.Sprintf("%dW", n))
	}
	if f.Pending {
		parts = append(parts, "…")
	}
	return strings.Join(parts, " ")
}

// insertLensRef puts @path:line in the editor for the user to send or edit.
func (m *Model) insertLensRef(ref string) {
	rest := strings.TrimPrefix(ref, "lens:")
	i := strings.LastIndex(rest, ":")
	if i < 0 {
		return
	}
	path, line := rest[:i], rest[i+1:]
	text := "@" + m.relPath(path)
	if line != "" && line != "0" {
		text += ":" + line
	}
	cur := m.ed.Value()
	if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") {
		cur += " "
	}
	m.ed.SetValue(cur + text + " ")
	m.setFocus(keys.Editor)
}

// cleanStatus prepares an extension status entry so that every entry looks alike: colour codes
// are stripped (they would fight creampi's own styling), whitespace is collapsed, and a leading
// marker (ponytail's ● / ○ and its 🐴, anything before the first letter or digit) is dropped.
func cleanStatus(_, text string) string {
	t := strings.Join(strings.Fields(ansi.Strip(text)), " ")
	return strings.TrimLeftFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
