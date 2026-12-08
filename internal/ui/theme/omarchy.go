package theme

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
)

// OmarchyPath is the file the desktop theme writes its colours to.
func OmarchyPath() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "omarchy", "current", "theme", "colors.toml")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "state", "omarchy", "current", "theme", "colors.toml")
}

// ParseColors reads the flat `key = "value"` lines of colors.toml. Comments,
// blank lines, sections and anything that is not a quoted string are ignored.
func ParseColors(text string) map[string]string {
	out := map[string]string{}
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") || strings.HasPrefix(ln, "[") {
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if q := v[:min(len(v), 1)]; q == `"` || q == `'` {
			// a quoted value ends at its closing quote; a comment may follow
			if end := strings.Index(v[1:], q); end >= 0 {
				v = v[1 : 1+end]
			} else {
				v = strings.Trim(v, q)
			}
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func validHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// FromColors maps Omarchy colour names onto creampi's roles. A role whose
// colour is missing or malformed keeps the default theme's colour, so a partial
// file still gives a complete theme.
func FromColors(c map[string]string) (Theme, error) {
	t := Charm()
	t.Name = "omarchy"
	found := 0
	set := func(dst *color.Color, keys ...string) {
		for _, k := range keys {
			if v, ok := c[k]; ok && validHex(v) {
				*dst = lipgloss.Color(strings.ToLower(v))
				found++
				return
			}
		}
	}
	set(&t.Primary, "accent", "blue")
	set(&t.Secondary, "bright_magenta", "magenta")
	set(&t.Accent, "bright_cyan", "cyan")
	set(&t.Fg, "bright_foreground", "foreground")
	set(&t.FgSubtle, "foreground")
	set(&t.FgMuted, "dark_foreground", "muted")
	set(&t.FgFaint, "muted", "dark_foreground")
	set(&t.Bg, "background")
	set(&t.BgRaised, "lighter_background")
	set(&t.BgOverlay, "dark_background")
	set(&t.BgSel, "selection")
	set(&t.Error, "red")
	set(&t.Warning, "yellow")
	set(&t.Info, "blue")
	set(&t.Success, "green")
	set(&t.DiffAdd, "green")
	set(&t.DiffDel, "red")
	set(&t.Border, "muted")
	set(&t.BorderFocus, "accent", "blue")
	if found == 0 {
		return Charm(), errors.New("no usable colours in the Omarchy theme file")
	}
	return t, nil
}

// LoadOmarchy reads and maps the file at path.
func LoadOmarchy(path string) (Theme, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Charm(), err
	}
	return FromColors(ParseColors(string(b)))
}

// Names are the themes the picker offers: the two fixed ones, the built-in packs, then the files in
// the user's themes folder that are not a pack's namesake (a file named as a pack replaces it).
func Names(userDir string) []string {
	out := []string{"charm", "omarchy"}
	seen := map[string]bool{}
	for _, n := range PackNames() {
		seen[n] = true
		out = append(out, n)
	}
	for _, n := range UserNames(userDir) {
		if !seen[n] {
			out = append(out, n)
		}
	}
	return out
}

// ByName resolves a theme. For "omarchy" a missing or unreadable file falls
// back to charm and returns a one-line note saying so; so does a user theme that cannot be read
// and a name nothing has. A file in the user's themes folder comes before a pack of the same name.
func ByName(name, omarchyPath, userDir string) (Theme, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "omarchy":
		t, err := LoadOmarchy(omarchyPath)
		if err != nil {
			return Charm(), "Omarchy theme unavailable (" + shortErr(err) + "); using charm"
		}
		return t, ""
	case "", "charm":
		return Charm(), ""
	}
	if file, ok := userFile(userDir, name); ok {
		b, err := os.ReadFile(file)
		if err != nil {
			return Charm(), "theme " + name + " unavailable (" + shortErr(err) + "); using charm"
		}
		t, err := loadTheme(name, string(b))
		if err != nil {
			return Charm(), "theme " + name + " unavailable (" + shortErr(err) + "); using charm"
		}
		return t, ""
	}
	if t, ok := Pack(name); ok {
		return t, ""
	}
	return Charm(), "unknown theme " + name + "; using charm"
}

func shortErr(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return "file not found"
	}
	return err.Error()
}
