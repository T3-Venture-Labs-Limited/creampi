package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Appearance rows are creampi's own settings. They live in creampi's config
// file, not in Pi's settings.json, so they have no User/Project scope, need no
// Apply and take effect at once.

func (m *Model) cfgPath() string {
	if m.configFile != "" {
		return m.configFile
	}
	return config.Path()
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

var appearanceHelp = map[string]string{
	"theme":       "The colours creampi draws with. \"omarchy\" follows your desktop theme. The others are terminal colour schemes: pick the one your terminal uses, since creampi does not paint the background. A scheme file put in the themes folder beside creampi's config file (Ghostty's format, or an Omarchy colors.toml) is listed here by its file name.",
	"notify":      "Desktop notifications when a turn finishes or needs you while the terminal is not focused.",
	"progress":    "Shows on the terminal's tab or taskbar entry what the agent is doing: working, waiting for you (a subagent or a secret request) or stopped on an error. Drawn by Ghostty, WezTerm, Windows Terminal and ConEmu, where it is on unless you turn it off. Elsewhere it is off unless you turn it on: tmux does not pass it to the terminal, and a terminal that does not know it may show a notification instead.",
	"images":      "How pictures in the conversation are shown: auto asks the terminal, on forces them, off shows a marker only. Takes effect the next time creampi starts.",
	"cursorshape": "The prompt cursor's shape: bar, block or underline.",
	"cursorblink": "Whether the prompt cursor blinks. The terminal does the blinking, so it costs nothing. Reduced motion turns it off.",
	"cursorcolor": "theme: the cursor takes the theme's accent colour. terminal: it keeps the colour your terminal uses. Terminals that ignore colour requests keep their own either way.",
	"density":     "How much of a tool's output the chat shows. compact: headers and summaries only. balanced: ten lines of a command or an edit, and a summary for reads and searches. verbose: twenty lines of everything. Failed calls always show their error. zR in the chat opens every tool at once.",
	"fold":        "When a turn has finished and answered, its tool rows fold into one line (6 tools · read 3 · edit 2 · bash 1). Space or a click opens it. A turn with a failed tool never folds.",
	"motion":      "Replace animations with static markers.",
	"mouse":       "The wheel scrolls what is under the pointer and a click expands or focuses. A plain drag selects and copies chat text. Shift+drag still selects with the terminal in Ghostty, kitty, foot, alacritty and WezTerm. Off: the terminal handles the mouse itself.",
	"iconset":     "The icons for kinds of things: a tool's kind in the chat and a sidebar section. unicode draws none and needs no special font. nerd draws one for each and needs a Nerd Font (a \"Mono\" variant, so each icon is one cell wide). Shows at once.",
	"glyphs":      "How the mode line at the bottom separates its segments. powerline draws arrow glyphs and needs a patched (Nerd) font; plain uses spaces.",
	"openurls":    "How a link in the chat opens with o or gx. system: the system's default browser. terminal-browser: a pane beside creampi (in tmux), which shows the page where you are even over SSH. Falls back to the system browser, with a note, when it cannot.",
	"guide":       "Tells the agent that it runs in creampi: a short note in its system prompt and a skill named creampi that says how to update, extend and report problems the creampi way. Off: neither. Takes effect the next time creampi starts a session.",
	"opensplit":   "Where the editor or browser pane goes in tmux when you open something from the chat: right of creampi, or below it. Applies to the next open.",
	"layout":      "Sidebar: the model card and sections sit at the right. Header: one line at the top, details with ctrl+d. Same as ctrl+b.",
}

// glyphsName is the Appearance value of the mode line's glyph style.
func (m *Model) glyphsName() string {
	if m.powerline {
		return "powerline"
	}
	return "plain"
}

func (m *Model) appearanceBody() tabBody {
	m.set.rows = nil
	cfg := config.Load(m.cfgPath())
	images := cfg.Images
	if images == "" {
		images = "auto"
	}
	var items []dialog.Item
	add := func(kind, label, value string, choice bool) {
		if choice {
			value += " ›"
		}
		items = append(items, dialog.Item{Label: label, Hint: value})
		m.set.rows = append(m.set.rows, setRow{kind: kind})
	}
	add("theme", "Theme", m.themeName, true)
	add("layout", "Sidebar layout", m.layoutName(), true)
	add("notify", "Notifications", onOff(m.notifyOn), false)
	add("progress", "Terminal progress", onOff(m.termProgress), false)
	add("images", "Images", images, true)
	add("cursorshape", "Cursor shape", orDefault(m.cursor.Shape, "bar"), true)
	add("cursorblink", "Cursor blink", onOff(m.cursor.BlinkOn()), false)
	add("cursorcolor", "Cursor colour", orDefault(m.cursor.Color, "theme"), true)
	add("density", "Tool density", m.clock.Density.String(), true)
	add("fold", "Fold finished turns", onOff(m.foldOn), false)
	add("motion", "Reduced motion", onOff(m.reduced), false)
	add("mouse", "Mouse", onOff(m.mouseOn), false)
	add("glyphs", "Mode line glyphs", m.glyphsName(), true)
	add("iconset", "Icons", orDefault(m.glyphSet, "unicode"), true)
	add("openurls", "Links open in", orDefault(cfg.Open.URLs, "system"), true)
	add("opensplit", "Panes open", orDefault(cfg.Open.Split, "right"), true)
	add("guide", "Agent guide", onOff(cfg.AgentGuideOn()), false)

	var prev []string
	if top := m.dialogs.Top(); top != nil && top.Cursor >= 0 && top.Cursor < len(m.set.rows) {
		prev = []string{appearanceHelp[m.set.rows[top.Cursor].kind], "", "Saved in creampi's own config file: " + m.cfgPath()}
	}
	return tabBody{Items: items, Preview: prev, Help: "enter change · space toggle"}
}

func (m *Model) appearanceKey(k string) (tea.Cmd, bool) {
	if k != "enter" && k != "space" {
		return nil, false
	}
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.set.rows) {
		return nil, true
	}
	switch m.set.rows[top.Cursor].kind {
	case "theme":
		m.chooseEnum("Theme", m.themeName, theme.Names(m.themeDir()), func(name string) tea.Cmd { return m.setThemeNamed(name) })
	case "layout":
		return m.toggleLayout(), true
	case "notify":
		m.notifyOn = !m.notifyOn
		on := m.notifyOn
		return tea.Batch(m.saveConfig(func(f *config.File) { f.Notifications = &on }), m.showToast("notifications "+onOff(on))), true
	case "progress":
		m.termProgress = !m.termProgress
		on := m.termProgress
		return tea.Batch(m.saveConfig(func(f *config.File) { f.TerminalProgress = &on }), m.showToast("terminal progress "+onOff(on))), true
	case "images":
		cur := config.Load(m.cfgPath()).Images
		if cur == "" {
			cur = "auto"
		}
		m.chooseEnum("Images", cur, []string{"auto", "on", "off"}, func(v string) tea.Cmd {
			return tea.Batch(m.saveConfig(func(f *config.File) { f.Images = v }), m.showToast("images "+v+": applies the next time creampi starts"))
		})
	case "mouse":
		m.mouseOn = !m.mouseOn
		on := m.mouseOn
		return tea.Batch(m.saveConfig(func(f *config.File) { f.Mouse = &on }), m.showToast("mouse "+onOff(on))), true
	case "glyphs":
		m.chooseEnum("Mode line glyphs", m.glyphsName(), []string{"powerline", "plain"}, func(v string) tea.Cmd {
			m.powerline = v != "plain"
			return m.saveConfig(func(f *config.File) { f.ModeLineGlyphs = v })
		})
	case "iconset":
		m.chooseEnum("Icons", orDefault(m.glyphSet, "unicode"), theme.GlyphNames(), func(v string) tea.Cmd {
			m.setGlyphSet(v)
			return m.saveConfig(func(f *config.File) { f.Glyphs = v })
		})
	case "openurls":
		cur := orDefault(config.Load(m.cfgPath()).Open.URLs, "system")
		m.chooseEnum("Links open in", cur, []string{"system", "terminal-browser"}, func(v string) tea.Cmd {
			return m.saveConfig(func(f *config.File) { f.Open.URLs = v })
		})
	case "guide":
		on := !config.Load(m.cfgPath()).AgentGuideOn()
		return tea.Batch(m.saveConfig(func(f *config.File) { f.AgentGuide = &on }), m.showToast("agent guide "+onOff(on)+": applies the next time creampi starts")), true
	case "opensplit":
		cur := orDefault(config.Load(m.cfgPath()).Open.Split, "right")
		m.chooseEnum("Panes open", cur, []string{"right", "down"}, func(v string) tea.Cmd {
			return m.saveConfig(func(f *config.File) { f.Open.Split = v })
		})
	case "cursorshape":
		m.chooseEnum("Cursor shape", orDefault(m.cursor.Shape, "bar"), []string{"bar", "block", "underline"}, func(v string) tea.Cmd {
			m.cursor.Shape = v
			return m.saveConfig(func(f *config.File) { f.Cursor.Shape = v })
		})
	case "cursorblink":
		on := !m.cursor.BlinkOn()
		m.cursor.Blink = &on
		return tea.Batch(m.saveConfig(func(f *config.File) { f.Cursor.Blink = &on }), m.showToast("cursor blink "+onOff(on))), true
	case "cursorcolor":
		m.chooseEnum("Cursor colour", orDefault(m.cursor.Color, "theme"), []string{"theme", "terminal"}, func(v string) tea.Cmd {
			m.cursor.Color = v
			return m.saveConfig(func(f *config.File) { f.Cursor.Color = v })
		})
	case "density":
		m.chooseEnum("Tool density", m.clock.Density.String(), []string{"compact", "balanced", "verbose"}, func(v string) tea.Cmd {
			m.SetToolDensity(chat.ParseDensity(v))
			return m.saveConfig(func(f *config.File) { f.ToolDensity = v })
		})
	case "fold":
		m.SetFoldTurns(!m.foldOn)
		on := m.foldOn
		return tea.Batch(m.saveConfig(func(f *config.File) { f.FoldTurns = &on }), m.showToast("folding finished turns "+onOff(on))), true
	case "motion":
		m.SetReducedMotion(!m.reduced)
		on := m.reduced
		return m.saveConfig(func(f *config.File) { f.ReducedMotion = on }), true
	}
	m.refreshSettings()
	return nil, true
}

// saveConfig changes one setting in creampi's config file without touching the rest.
func (m *Model) saveConfig(change func(*config.File)) tea.Cmd {
	path := m.cfgPath()
	m.refreshSettings()
	return func() tea.Msg {
		if err := config.Update(path, change); err != nil {
			return errMsg{"save setting", err}
		}
		return nil
	}
}

// setThemeNamed switches theme at once and remembers it.
func (m *Model) setThemeNamed(name string) tea.Cmd {
	t, note := theme.ByName(name, m.omarchyPath(), m.themeDir())
	m.themeName = t.Name
	m.themeSeen = false
	m.themeWarned = note != ""
	m.applyTheme(t)
	cmds := []tea.Cmd{m.saveConfig(func(f *config.File) { f.Theme = name }), m.watchTheme()}
	if note != "" {
		cmds = append(cmds, m.showToastKind(note, "warning"))
	}
	return tea.Batch(cmds...)
}
