package theme

import (
	"embed"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

// Theme packs. Besides charm and omarchy, a theme is a terminal colour scheme: sixteen
// palette colours, a foreground and a background, in the file format Ghostty uses (which the
// iTerm2-Color-Schemes collection ships for several hundred schemes). A few well-known ones are built
// in; any other is a file dropped into the user's themes folder. creampi does not paint the
// background, so a pack is meant for a terminal that already uses the same scheme.

//go:embed packs/*
var packFS embed.FS

const packDir = "packs"

// PackNames are the built-in packs, in alphabetical order.
func PackNames() []string {
	ents, err := packFS.ReadDir(packDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// UserNames are the themes in the user's themes folder: one per file, named after the file without
// its extension, in lower case. Names that the fixed themes use are left out.
func UserNames(dir string) []string {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	seen := map[string]bool{"charm": true, "omarchy": true, "": true}
	var out []string
	for _, e := range ents {
		if n := themeFileName(e.Name()); !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func themeFileName(file string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(file, filepath.Ext(file))))
}

// userFile finds the file of a user theme by its name.
func userFile(dir, name string) (string, bool) {
	if dir == "" {
		return "", false
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range ents {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && themeFileName(e.Name()) == name {
			return filepath.Join(dir, e.Name()), true
		}
	}
	return "", false
}

// ParseScheme reads a terminal colour scheme in Ghostty's format: `palette = N=#rrggbb` for the
// sixteen colours, and `background`, `foreground` and the rest as `key = #rrggbb`. ok is false when
// the text has no palette line, which is how a scheme is told from an Omarchy colours file.
func ParseScheme(text string) (c map[string]string, ok bool) {
	c = map[string]string{}
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		k, v, found := strings.Cut(ln, "=")
		if !found {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "palette" {
			n, hex, found := strings.Cut(v, "=")
			if !found {
				continue
			}
			k, v, ok = "color"+strings.TrimSpace(n), strings.TrimSpace(hex), true
		}
		if v = strings.Trim(v, `"'`); v != "" && !strings.HasPrefix(v, "#") {
			v = "#" + v
		}
		c[k] = strings.ToLower(v)
	}
	return c, ok
}

// FromScheme maps a terminal colour scheme onto creampi's roles. The accents come from the palette
// (blue, magenta, cyan, red, yellow, green). The levels of text and of raised surfaces are mixed
// from the foreground and the background instead of taken from the palette's greys, each level as
// far from the text colour as it can go and still be read, so they are readable in every scheme,
// dark or light: a scheme's "bright black" is often too dim to read, and its selection colour is
// often as light as its text.
func FromScheme(name string, c map[string]string) (Theme, error) {
	get := func(k string) (color.Color, bool) {
		v, ok := c[k]
		if !ok || !validHex(v) {
			return nil, false
		}
		return lipgloss.Color(v), true
	}
	fg, okF := get("foreground")
	bg, okB := get("background")
	if !okF || !okB {
		return Charm(), errors.New("the theme has no foreground and background colour")
	}
	t := Charm()
	t.Name = name
	// every role Charm derives later is cleared, so it is derived from this theme's colours
	t.ToolRail, t.ToolName, t.ToolMeta, t.Cursor = nil, nil, nil, nil
	accent := func(dst *color.Color, keys ...string) {
		for _, k := range keys {
			if col, ok := get(k); ok {
				*dst = col
				return
			}
		}
	}
	accent(&t.Primary, "color4", "color12")
	accent(&t.Secondary, "color5", "color13")
	accent(&t.Accent, "color6", "color14")
	accent(&t.Error, "color1", "color9")
	accent(&t.Warning, "color3", "color11")
	accent(&t.Info, "color4", "color12")
	accent(&t.Success, "color2", "color10")
	accent(&t.DiffAdd, "color2", "color10")
	accent(&t.DiffDel, "color1", "color9")
	t.Fg, t.Bg = fg, bg
	t.FgSubtle, t.FgMuted, t.FgFaint = level(fg, bg, 8), level(fg, bg, 4.5), level(fg, bg, 2.8)
	t.BgRaised, t.BgOverlay, t.BgSel = mix(bg, fg, 6), mix(bg, fg, 10), mix(bg, fg, 20)
	t.Border, t.BorderFocus = level(fg, bg, 1.7), t.Primary
	return t, nil
}

// level is the text colour furthest from fg towards bg that still has the contrast ratio want on bg,
// the ratios being the default theme's own for its levels of text. A scheme whose text has less
// contrast than that keeps its text colour for the level: readable comes before a visible step.
func level(fg, bg color.Color, want float64) color.Color {
	steps := lipgloss.Blend1D(101, fg, bg)
	best := fg
	for _, c := range steps {
		if Contrast(c, bg) < want {
			break
		}
		best = c
	}
	return best
}

// mix is the colour pct percent of the way from a to b.
func mix(a, b color.Color, pct int) color.Color {
	return lipgloss.Blend1D(101, a, b)[min(max(pct, 0), 100)]
}

// loadTheme reads one theme file's text, in either format.
func loadTheme(name, text string) (Theme, error) {
	if c, ok := ParseScheme(text); ok {
		return FromScheme(name, c)
	}
	t, err := FromColors(ParseColors(text))
	if err != nil {
		return Charm(), errors.New("no usable colours in the theme file")
	}
	t.Name = name
	return t, nil
}

// Pack is a built-in pack by name.
func Pack(name string) (Theme, bool) {
	b, err := packFS.ReadFile(packDir + "/" + name)
	if err != nil {
		return Theme{}, false
	}
	t, err := loadTheme(name, string(b))
	return t, err == nil
}
