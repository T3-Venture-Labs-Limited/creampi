package render

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Highlighter colours source code with Chroma using the theme's palette. Lexers
// are cached by file extension, so repeated reads of .go files pay the lookup
// once (design D5).
type Highlighter struct {
	style *chroma.Style
	fmtr  chroma.Formatter

	mu     sync.Mutex
	lexers map[string]chroma.Lexer // by extension or base name; nil value = no lexer
}

// NewHighlighter builds the Chroma style from the theme roles.
func NewHighlighter(th theme.Theme) *Highlighter {
	return &Highlighter{style: chromaStyle(th), fmtr: formatters.Get("terminal16m"), lexers: map[string]chroma.Lexer{}}
}

// SetTheme recolours code from the next call on.
func (h *Highlighter) SetTheme(th theme.Theme) {
	h.mu.Lock()
	h.style = chromaStyle(th)
	h.mu.Unlock()
}

func chromaStyle(th theme.Theme) *chroma.Style {
	c := theme.Hex
	return chroma.MustNewStyle("creampi", chroma.StyleEntries{
		chroma.Text:                c(th.Fg),
		chroma.Keyword:             c(th.Primary),
		chroma.KeywordType:         c(th.Secondary),
		chroma.Operator:            c(th.FgSubtle),
		chroma.Punctuation:         c(th.FgSubtle),
		chroma.NameFunction:        c(th.Info),
		chroma.NameClass:           c(th.Accent),
		chroma.NameBuiltin:         c(th.Secondary),
		chroma.NameTag:             c(th.Primary),
		chroma.NameAttribute:       c(th.Info),
		chroma.LiteralString:       c(th.Success),
		chroma.LiteralNumber:       c(th.Warning),
		chroma.Comment:             "italic " + c(th.FgMuted),
		chroma.GenericDeleted:      c(th.DiffDel),
		chroma.GenericInserted:     c(th.DiffAdd),
		chroma.GenericHeading:      "bold " + c(th.Primary),
		chroma.GenericSubheading:   c(th.Primary),
		chroma.GenericEmph:         "italic",
		chroma.GenericStrong:       "bold",
		chroma.NameConstant:        c(th.Warning),
		chroma.NameDecorator:       c(th.Accent),
		chroma.LiteralStringEscape: c(th.Warning),
	})
}

func (h *Highlighter) lexerFor(name string) chroma.Lexer {
	key := strings.ToLower(filepath.Ext(name))
	if key == "" {
		key = strings.ToLower(filepath.Base(name))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if lx, ok := h.lexers[key]; ok {
		return lx
	}
	lx := lexers.Match(name)
	if lx == nil {
		lx = lexers.Get(strings.TrimPrefix(key, "."))
	}
	if lx != nil {
		lx = chroma.Coalesce(lx)
	}
	h.lexers[key] = lx
	return lx
}

// Lines highlights code for a file name (only its extension or base name is
// used) and returns one string per line. Unknown file types, and any error,
// return the code unchanged.
func (h *Highlighter) Lines(code, name string) []string {
	code = strings.TrimRight(code, "\n")
	plain := strings.Split(code, "\n")
	lx := h.lexerFor(name)
	if lx == nil {
		return plain
	}
	h.mu.Lock()
	style := h.style
	h.mu.Unlock()
	it, err := lx.Tokenise(nil, code)
	if err != nil {
		return plain
	}
	var sb strings.Builder
	if err := h.fmtr.Format(&sb, style, it); err != nil {
		return plain
	}
	out := strings.Split(sb.String(), "\n")
	if len(out) != len(plain) { // never lose or invent lines
		return plain
	}
	return out
}

// CachedLexers is the number of file types looked up so far (for tests).
func (h *Highlighter) CachedLexers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.lexers)
}
