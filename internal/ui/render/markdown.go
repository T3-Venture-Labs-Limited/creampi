// Package render turns Markdown into terminal lines, incrementally while a
// reply streams (design D5).
package render

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Markdown wraps Glamour: one TermRenderer per wrap width, behind a mutex
// (Glamour's goldmark state is not concurrency-safe).
type Markdown struct {
	mu     sync.Mutex
	th     theme.Theme
	rends  map[int]*glamour.TermRenderer
	gen    int
	dim    bool      // the text colour is one step down (a note between tool calls)
	dimmed *Markdown // the dim sibling, made when first asked for and kept on the same theme
	// Renders counts Glamour calls (for tests).
	Renders int
}

// NewMarkdown makes a renderer for a theme.
func NewMarkdown(th theme.Theme) *Markdown {
	return &Markdown{th: th, rends: map[int]*glamour.TermRenderer{}}
}

// SetTheme switches colours. Renderers are rebuilt on next use and Gen changes,
// so cached output made with the old colours can be recognised and dropped.
func (m *Markdown) SetTheme(th theme.Theme) {
	m.mu.Lock()
	m.th, m.rends = th, map[int]*glamour.TermRenderer{}
	m.gen++
	d := m.dimmed
	m.mu.Unlock()
	if d != nil {
		d.SetTheme(th)
	}
}

// Dim is the same renderer with the text one step down (the theme's subtle colour in place of its text colour), for the
// notes an agent writes between tool calls. It follows this renderer's theme.
func (m *Markdown) Dim() *Markdown {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dim {
		return m
	}
	if m.dimmed == nil {
		m.dimmed = &Markdown{th: m.th, rends: map[int]*glamour.TermRenderer{}, dim: true, gen: m.gen}
	}
	return m.dimmed
}

// Gen counts theme switches.
func (m *Markdown) Gen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

func ptr[T any](v T) *T { return &v }

// style is the dark style with our colours and no document margins, so chunks
// can be rendered separately and joined without stray blank lines.
func style(th theme.Theme, dim bool) ansi.StyleConfig {
	s := styles.DarkStyleConfig
	s.Document.BlockPrefix, s.Document.BlockSuffix = "", ""
	s.Document.Margin = ptr(uint(0))
	s.Document.Color = ptr(theme.Hex(th.Fg))
	if dim {
		s.Document.Color = ptr(theme.Hex(th.FgSubtle))
	}
	s.Heading.Color = ptr(theme.Hex(th.Primary))
	s.H1.Color = ptr(theme.Hex(th.Fg))
	if dim {
		s.H1.Color = ptr(theme.Hex(th.FgSubtle))
	}
	s.H1.BackgroundColor = ptr(theme.Hex(th.Primary))
	s.H1.Prefix, s.H1.Suffix = "", "" // the label's background starts at the margin, like everything else
	s.Link.Color = ptr(theme.Hex(th.Info))
	s.LinkText.Color = ptr(theme.Hex(th.Secondary))
	s.Code.Color = ptr(theme.Hex(th.Accent))
	s.Code.BackgroundColor = ptr(theme.Hex(th.BgRaised))
	s.CodeBlock.Margin = ptr(uint(0))
	return s
}

func (m *Markdown) renderer(width int) (*glamour.TermRenderer, error) {
	if r, ok := m.rends[width]; ok {
		return r, nil
	}
	if len(m.rends) > 6 { // widths change on resize; keep memory bounded
		m.rends = map[int]*glamour.TermRenderer{}
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(style(m.th, m.dim)),
		glamour.WithWordWrap(width),
		glamour.WithChromaFormatter("terminal16m"),
	)
	if err != nil {
		return nil, err
	}
	m.rends[width] = r
	return r, nil
}

// Lines renders a complete Markdown document to trimmed lines. On a render
// error it returns the source wrapped as plain text.
func (m *Markdown) Lines(src string, width int) []string {
	width = max(width, 8)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Renders++
	r, err := m.renderer(width)
	if err != nil {
		return plain(src, width)
	}
	out, err := r.Render(src)
	if err != nil {
		return plain(src, width)
	}
	return alignTables(trimBlank(strings.Split(strings.TrimRight(out, "\n"), "\n")))
}

// alignTables removes the one-cell margin glamour puts in front of table cells, so a
// table starts at the same column as the paragraphs around it. A table is the run of
// lines around a "┼" rule; every line of the run loses its first cell, the rule too, so
// the column separators still line up.
func alignTables(ls []string) []string {
	isRow := func(l string) bool { return strings.Contains(xansi.Strip(l), "│") }
	for i, l := range ls {
		st := xansi.Strip(l)
		if !strings.Contains(st, "┼") || !strings.HasPrefix(st, "─") {
			continue
		}
		from, to := i, i
		for from > 0 && isRow(ls[from-1]) {
			from--
		}
		for to+1 < len(ls) && isRow(ls[to+1]) {
			to++
		}
		for j := from; j <= to; j++ {
			ls[j] = xansi.Cut(ls[j], 1, xansi.StringWidth(ls[j]))
		}
	}
	return ls
}

func plain(src string, width int) []string {
	return strings.Split(xansi.Wrap(src, width, ""), "\n")
}

func trimBlank(ls []string) []string {
	blank := func(s string) bool { return strings.TrimSpace(xansi.Strip(s)) == "" }
	for len(ls) > 0 && blank(ls[0]) {
		ls = ls[1:]
	}
	for len(ls) > 0 && blank(ls[len(ls)-1]) {
		ls = ls[:len(ls)-1]
	}
	return ls
}

// Stream renders a growing message. Source up to the last safe boundary is
// rendered once and kept; only the open tail is re-rendered, and only when it
// changed. Width changes and non-extending content reset the cache.
type Stream struct {
	width     int
	stableSrc string
	stable    []string
	tailSrc   string
	tail      []string
}

// Lines returns the current rendering of src.
func (s *Stream) Lines(md *Markdown, src string, width int) []string {
	if width != s.width || !strings.HasPrefix(src, s.stableSrc) {
		*s = Stream{width: width}
	}
	if b := SafeBoundary(src, len(s.stableSrc)); b > len(s.stableSrc) {
		chunk := md.Lines(src[len(s.stableSrc):b], width)
		if len(chunk) > 0 {
			if len(s.stable) > 0 {
				s.stable = append(s.stable, "")
			}
			s.stable = append(s.stable, chunk...)
		}
		s.stableSrc = src[:b]
		s.tailSrc, s.tail = "", nil
	}
	rest := src[len(s.stableSrc):]
	if rest != s.tailSrc {
		s.tailSrc, s.tail = rest, s.renderTail(md, rest, width)
	}
	if len(s.tail) == 0 {
		return s.stable
	}
	if len(s.stable) == 0 {
		return s.tail
	}
	out := make([]string, 0, len(s.stable)+1+len(s.tail))
	out = append(out, s.stable...)
	out = append(out, "")
	return append(out, s.tail...)
}

// renderTail renders the open block. An unclosed code fence is shown as plain
// code (no syntax highlighting) until it closes, so a long fence is not
// re-highlighted on every token.
func (s *Stream) renderTail(md *Markdown, rest string, width int) []string {
	if rest == "" {
		return nil
	}
	if f := OpenFenceStart(rest); f >= 0 {
		var out []string
		if f > 0 {
			out = md.Lines(rest[:f], width)
			if len(out) > 0 {
				out = append(out, "")
			}
		}
		body := rest[f:]
		if i := strings.IndexByte(body, '\n'); i >= 0 {
			body = body[i+1:] // drop the opening fence line
		} else {
			body = ""
		}
		for _, ln := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
			if body == "" {
				break
			}
			out = append(out, "  "+xansi.Truncate(ln, max(width-2, 1), ""))
		}
		return out
	}
	return md.Lines(rest, width)
}

// Final renders the finished message in one go and resets the cache, so the
// stitched streaming output is replaced by the exact rendering (the spec says
// the final content wins).
func (s *Stream) Final(md *Markdown, src string, width int) []string {
	*s = Stream{width: width}
	return md.Lines(src, width)
}
