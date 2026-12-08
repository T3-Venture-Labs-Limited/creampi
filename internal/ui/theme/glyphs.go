package theme

import "strings"

// Glyphs is the one place the icons for kinds of things are chosen: a tool's kind in the transcript and a
// section of the sidebar. Two sets:
//
//   - unicode, the default, draws what creampi drew before the setting existed: no icon for a kind. It needs
//     no special font.
//   - nerd adds an icon for each kind of tool and each sidebar section. It needs a Nerd Font, in its "Mono"
//     variant so every icon is one cell wide.
//
// The marks that tell a state (✓ × and the spinner, the diagnostics' marks), the branch mark and the lines of
// rails, bars and boxes are not here: they are the same in both sets, because the specs name them and the text
// layer finds text by them. An icon is followed by a space. Every icon is in the private-use area, which the
// text layer treats as decoration, so the cursor and copying skip it.
type Glyphs struct {
	name     string
	tools    map[string]string
	toolDef  string
	sections map[string]string
}

// GlyphNames are the sets, the default first.
func GlyphNames() []string { return []string{"unicode", "nerd"} }

// GlyphSet is the set called name; anything else is unicode.
func GlyphSet(name string) Glyphs {
	if name == "nerd" {
		return nerdGlyphs
	}
	return Glyphs{name: "unicode"}
}

// Name is "unicode" or "nerd".
func (g Glyphs) Name() string {
	if g.name == "" {
		return "unicode"
	}
	return g.name
}

// Tool is the icon for a kind of tool, or "" when the set has none.
func (g Glyphs) Tool(name string) string {
	if g.tools == nil {
		return ""
	}
	if ic, ok := g.tools[strings.ToLower(name)]; ok {
		return ic
	}
	return g.toolDef
}

// Section is the icon for a sidebar section by its title, or "" when the set has none.
func (g Glyphs) Section(title string) string { return g.sections[title] }

// Nerd Font codepoints from the Font Awesome block (U+F000-U+F2E0), which every Nerd Font patch carries.
var nerdGlyphs = Glyphs{
	name: "nerd",
	tools: map[string]string{
		"read":           "\uf15b", // file
		"bash":           "\uf120", // terminal
		"edit":           "\uf040", // pencil
		"write":          "\uf0c7", // floppy disk
		"grep":           "\uf002", // magnifier
		"find":           "\uf002",
		"ls":             "\uf07b", // folder
		"subagent":       "\uf0c0", // people
		"shell":          "\uf2d0", // window
		"web_fetch":      "\uf0ac", // globe
		"web_search":     "\uf0ac",
		"web_research":   "\uf0ac",
		"web_search_exa": "\uf0ac",
		"request_secret": "\uf084", // key
	},
	toolDef: "\uf013", // cog
	sections: map[string]string{
		"Changes":     "\uf040",
		"Diagnostics": "\uf071", // warning triangle
		"Skills":      "\uf0eb", // light bulb
		"Status":      "\uf05a", // info circle
		"Shells":      "\uf120",
		"Problems":    "\uf06a", // exclamation circle
	},
}
