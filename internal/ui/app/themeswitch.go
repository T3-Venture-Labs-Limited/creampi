package app

import (
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

const themeWatchEvery = time.Second

type themeStatMsg struct {
	gen    int
	mod    time.Time
	size   int64
	exists bool
}

// SetTheme chooses the theme at start-up. A note (for example "Omarchy theme
// unavailable") is shown once as a toast when the UI opens.
func (m *Model) SetTheme(name string) {
	t, note := theme.ByName(name, m.omarchyPath(), m.themeDir())
	m.themeName = t.Name
	m.themeNote = note
	m.applyTheme(t)
}

func (m *Model) omarchyPath() string {
	if m.omarchyFile != "" {
		return m.omarchyFile
	}
	return theme.OmarchyPath()
}

// themeDir is the user's themes folder: "themes" beside creampi's config file.
func (m *Model) themeDir() string {
	if m.themesDir != "" {
		return m.themesDir
	}
	return filepath.Join(filepath.Dir(m.cfgPath()), "themes")
}

// applyTheme recolours everything that caches colour.
func (m *Model) applyTheme(t theme.Theme) {
	m.styles = theme.Build(t)
	m.styles.Glyphs = theme.GlyphSet(m.glyphSet)
	m.md.SetTheme(t)
	m.hl.SetTheme(t)
	m.clock.Rebuild()
	m.ed.SetStyles(&m.styles)
	m.list.Invalidate()
}

// watchTheme polls the Omarchy colour file once a second while that theme is
// in use, so a desktop theme switch shows up within about a second.
func (m *Model) watchTheme() tea.Cmd {
	if m.themeName != "omarchy" {
		return nil
	}
	m.themeGen++
	return m.themePoll(m.themeGen)
}

func (m *Model) themePoll(gen int) tea.Cmd {
	path := m.omarchyPath()
	return func() tea.Msg {
		st, err := os.Stat(path)
		if err != nil {
			return themeStatMsg{gen: gen}
		}
		return themeStatMsg{gen: gen, mod: st.ModTime(), size: st.Size(), exists: true}
	}
}

func (m *Model) onThemeStat(msg themeStatMsg) tea.Cmd {
	if msg.gen != m.themeGen || m.themeName != "omarchy" {
		return nil
	}
	next := m.after(themeWatchEvery, func() tea.Msg { return themeTick{msg.gen} })
	changed := msg.exists != m.themeSeen || !msg.mod.Equal(m.themeMod) || msg.size != m.themeSize
	m.themeSeen, m.themeMod, m.themeSize = msg.exists, msg.mod, msg.size
	if !changed {
		return next
	}
	t, note := theme.ByName("omarchy", m.omarchyPath(), m.themeDir())
	m.applyTheme(t)
	if note != "" && !m.themeWarned {
		m.themeWarned = true // say it once, not every second
		return tea.Batch(next, m.showToastKind(note, "warning"))
	}
	if note == "" {
		m.themeWarned = false
	}
	return next
}

type themeTick struct{ gen int }

func (m *Model) openThemePicker() {
	m.picker = "theme"
	m.palette = false
	f := dialog.Frame{Title: "Theme", Help: "enter choose · esc close"}
	for i, n := range theme.Names(m.themeDir()) {
		hint := ""
		if n == m.themeName {
			hint = "current"
			f.Cursor = i
		}
		f.Items = append(f.Items, dialog.Item{Label: n, Hint: hint})
	}
	m.OpenDialog(f)
}

func (m *Model) chooseTheme() tea.Cmd {
	top := m.dialogs.Top()
	it, ok := top.Selected()
	if !ok {
		return nil
	}
	name := it.Label
	m.picker = ""
	m.closeDialog()
	return m.setThemeNamed(name)
}

// setGlyphSet chooses the icon set (unicode or nerd) and redraws the transcript with it at once.
func (m *Model) setGlyphSet(name string) {
	if name != "nerd" {
		name = "unicode"
	}
	m.glyphSet = name
	m.styles.Glyphs = theme.GlyphSet(name)
	m.list.Invalidate()
}
