// Package theme is the only source of colour (design D11). A Theme is a set of
// roles; every style in the UI is built from it, so switching theme rebuilds
// styles in one place.
package theme

import (
	"fmt"
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/exp/charmtone"
)

// Theme is the role palette.
type Theme struct {
	Name string

	Primary, Secondary, Accent color.Color

	// Foreground levels, brightest first; background levels, base first.
	Fg, FgSubtle, FgMuted, FgFaint color.Color
	Bg, BgRaised, BgOverlay, BgSel color.Color

	Error, Warning, Info, Success color.Color
	DiffAdd, DiffDel              color.Color
	Border, BorderFocus           color.Color

	// Roles for the work trail and the cursor. A theme may leave them nil; Build
	// derives them from the roles above (see Complete).
	ToolRail color.Color // the rail beside tool rows
	ToolName color.Color // a tool's name
	ToolMeta color.Color // summaries, counts and durations
	Cursor   color.Color // the prompt cursor

	// The mode block's colour for each mode on the mode line (see Complete). INSERT is the
	// prompt, NORMAL the chat, SIDE the sidebar or details panel, SEARCH a panel's search,
	// PANEL an open panel and SHELL a shell session or /btw.
	ModeInsert, ModeNormal, ModeSide, ModeSearch, ModePanel, ModeShell, ModeVisual color.Color
}

// Complete fills the roles a theme left nil from the ones it set, so every theme
// has the same set of roles whatever its source.
func (t Theme) Complete() Theme {
	if t.ToolRail == nil {
		t.ToolRail = t.Border
	}
	if t.ToolName == nil {
		t.ToolName = t.FgSubtle
	}
	if t.ToolMeta == nil {
		t.ToolMeta = t.FgMuted
	}
	if t.Cursor == nil {
		t.Cursor = t.Secondary
	}
	fill := func(dst *color.Color, from color.Color) {
		if *dst == nil {
			*dst = from
		}
	}
	fill(&t.ModeInsert, t.Success)
	fill(&t.ModeNormal, t.Primary)
	fill(&t.ModeSide, t.Info)
	fill(&t.ModeSearch, t.Warning)
	fill(&t.ModePanel, t.Accent)
	fill(&t.ModeShell, t.Secondary)
	fill(&t.ModeVisual, t.Secondary)
	return t
}

func hex(k charmtone.Key) color.Color { return lipgloss.Color(k.Hex()) }

// Charm is the default theme: charmtone's Charple/Dolly on Pepper.
func Charm() Theme {
	return Theme{
		Name:    "charm",
		Primary: hex(charmtone.Charple), Secondary: hex(charmtone.Dolly), Accent: hex(charmtone.Bok),
		Fg: hex(charmtone.Sash), FgSubtle: hex(charmtone.Smoke), FgMuted: hex(charmtone.Squid), FgFaint: hex(charmtone.Oyster),
		Bg: hex(charmtone.Pepper), BgRaised: hex(charmtone.BBQ), BgOverlay: hex(charmtone.Char), BgSel: hex(charmtone.Iron),
		Error: hex(charmtone.Sriracha), Warning: hex(charmtone.Mustard), Info: hex(charmtone.Malibu), Success: hex(charmtone.Julep),
		DiffAdd: lipgloss.Color("#629657"), DiffDel: lipgloss.Color("#a45c59"),
		Border: hex(charmtone.Char), BorderFocus: hex(charmtone.Charple),
	}
}

// Styles are the derived lipgloss styles used across the UI.
type Styles struct {
	T Theme

	// Glyphs is the set of icons for kinds of things: unicode (none) or nerd.
	Glyphs Glyphs

	Base, Subtle, Muted, Faint lipgloss.Style
	Primary, Secondary, Accent lipgloss.Style
	Err, Warn, Info, OK        lipgloss.Style

	// Reasoning is the body of a thinking block: faint like Faint, and italic so a
	// font with a touch of cursive (Maple Mono NF) shows the model's reasoning in
	// a different hand from its answer.
	Reasoning lipgloss.Style

	ToolRail, ToolName, ToolMeta lipgloss.Style

	HelpKey, HelpDesc, HelpSep lipgloss.Style
	Rule                       lipgloss.Style
}

// Build derives styles from a theme.
func Build(t Theme) Styles {
	t = t.Complete()
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	return Styles{
		T:    t,
		Base: fg(t.Fg), Subtle: fg(t.FgSubtle), Muted: fg(t.FgMuted), Faint: fg(t.FgFaint),
		Primary: fg(t.Primary), Secondary: fg(t.Secondary), Accent: fg(t.Accent),
		Err: fg(t.Error), Warn: fg(t.Warning), Info: fg(t.Info), OK: fg(t.Success),
		Reasoning: fg(t.FgFaint).Italic(true),
		HelpKey:   fg(t.FgSubtle), HelpDesc: fg(t.FgMuted), HelpSep: fg(t.FgFaint),
		Rule:     fg(t.Border),
		ToolRail: fg(t.ToolRail), ToolName: fg(t.ToolName), ToolMeta: fg(t.ToolMeta),
	}
}

// IsLight says whether a colour is light: its relative luminance (sRGB, as in WCAG) is above one half.
func IsLight(c color.Color) bool {
	if c == nil {
		return false
	}
	return luminance(c) > 0.5
}

// luminance is a colour's relative luminance (sRGB, as in WCAG): 0 is black and 1 is white.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		x := float64(v>>8) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// Contrast is the WCAG contrast ratio of two colours: 1 when they are the same, 21 for black on white.
func Contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Hex renders a colour as "#rrggbb" (Glamour style files want strings).
func Hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}
