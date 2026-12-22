package theme

import (
	"os"
	"path/filepath"
	"testing"
)

// The text colours of some of Omarchy's own themes. In most of them the text and the bright text are one colour, and
// the greys are too dim to read.
var omarchyThemes = map[string]map[string]string{
	"everforest":       {"background": "#2d353b", "foreground": "#d3c6aa", "bright_foreground": "#d3c6aa", "light_foreground": "#9da9a0", "dark_foreground": "#4f585e", "muted": "#475258"},
	"tokyo-night":      {"background": "#1a1b26", "foreground": "#a9b1d6", "bright_foreground": "#c0caf5", "light_foreground": "#b4bee6", "dark_foreground": "#565f89", "muted": "#414868"},
	"catppuccin-latte": {"background": "#eff1f5", "foreground": "#4c4f69", "bright_foreground": "#4c4f69", "light_foreground": "#5c5f77", "dark_foreground": "#9ca0b0", "muted": "#acb0be"},
	"matte-black":      {"background": "#121212", "foreground": "#bebebe", "bright_foreground": "#bebebe", "light_foreground": "#8a8a8d", "dark_foreground": "#555555", "muted": "#333333"},
	"nord":             {"background": "#2e3440", "foreground": "#d8dee9", "bright_foreground": "#d8dee9", "light_foreground": "#adb5c4", "dark_foreground": "#667080", "muted": "#4c566a"},
	"white":            {"background": "#ffffff", "foreground": "#000000", "bright_foreground": "#000000", "light_foreground": "#000000", "dark_foreground": "#c0c0c0", "muted": "#808080"},
	"vantablack":       {"background": "#000000", "foreground": "#ffffff", "bright_foreground": "#ffffff", "light_foreground": "#ececec", "dark_foreground": "#505050", "muted": "#7a7a7a"},
	"last-horizon":     {"background": "#0c0b0c", "foreground": "#FAFCFB", "bright_foreground": "#e2dddc", "light_foreground": "#cfd3cd", "dark_foreground": "#584e51", "muted": "#584e51"},
}

func checkLevels(t *testing.T, name string, c map[string]string) {
	t.Helper()
	th, err := FromColors(c)
	if err != nil {
		t.Fatal(err)
	}
	fg, sub, muted, faint := Contrast(th.Fg, th.Bg), Contrast(th.FgSubtle, th.Bg), Contrast(th.FgMuted, th.Bg), Contrast(th.FgFaint, th.Bg)
	if !(fg > sub*1.1 && sub > muted*1.05 && muted > faint*1.05) {
		t.Errorf("%s: the levels must be told apart: text %.1f, tool output %.1f, hints %.1f, line numbers %.1f", name, fg, sub, muted, faint)
	}
	if sub < 4 || muted < 3 || faint < 2.4 {
		t.Errorf("%s: a level cannot be read: tool output %.1f, hints %.1f, line numbers %.1f", name, sub, muted, faint)
	}
}

func TestOmarchyTextLevelsDifferAndCanBeRead(t *testing.T) {
	for name, c := range omarchyThemes {
		checkLevels(t, name, c)
	}
}

// On a machine with Omarchy every theme it ships is checked.
func TestEveryInstalledOmarchyTheme(t *testing.T) {
	files, _ := filepath.Glob("/usr/share/omarchy/themes/*/colors.toml")
	if len(files) == 0 {
		t.Skip("no Omarchy themes here")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checkLevels(t, filepath.Base(filepath.Dir(f)), ParseColors(string(b)))
	}
}
