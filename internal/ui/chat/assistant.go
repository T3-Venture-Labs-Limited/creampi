package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// AssistantText is the text part of an assistant message: Markdown, rendered
// incrementally while streaming and once exactly when it ends.
type AssistantText struct {
	clock   *Clock // optional: with it, a caret blinks at the end of text that is still arriving
	id      string
	md      *render.Markdown
	text    string
	done    bool
	version int
	norm    body // the rendering as an answer
	dim     body // the rendering as a note (see note.go): the same text one step dimmer, drawn narrower
	note    bool // the list found a tool call of the same turn after this text

	soft    []render.Wrap // SoftLines' answer for softFor, kept so a blink of the caret does not redo it
	softFor softKey
}

// softKey is what a soft-wrap answer is good for: the text, the width and the theme generation.
type softKey struct{ n, width, gen int }

// NewAssistantText makes an empty streaming text item.
func NewAssistantText(id string, md *render.Markdown) *AssistantText {
	return &AssistantText{id: id, md: md}
}

// WithClock gives the text the animation clock, so a caret shows at the end of it
// while it is still streaming.
func (a *AssistantText) WithClock(c *Clock) *AssistantText {
	a.clock = c
	return a
}

func (a *AssistantText) ID() string { return a.id }

// caretOn is whether the streaming caret is drawn now: ten frames on, ten off.
func (a *AssistantText) caretOn() bool {
	return a.clock != nil && !a.clock.Reduced && !a.done && a.text != "" && (a.clock.frame/10)%2 == 0
}

// Animating is true while text is arriving and the caret blinks.
func (a *AssistantText) Animating() bool {
	return a.clock != nil && !a.clock.Reduced && !a.done && a.text != ""
}

// Version changes with the text, and, while it streams, when the caret blinks.
func (a *AssistantText) Version() int {
	if a.Animating() {
		return a.version<<8 | (a.clock.frame/10)&0xFF
	}
	return a.version << 8
}
func (a *AssistantText) Text() string { return a.text }
func (a *AssistantText) Done() bool   { return a.done }

// Append adds a streamed delta.
func (a *AssistantText) Append(delta string) {
	if delta == "" || a.done {
		return
	}
	a.text += delta
	a.version++
}

// Finish sets the authoritative final text (text_end / message_end). It
// replaces whatever the deltas built up, even if they differ.
func (a *AssistantText) Finish(final string) {
	a.text, a.done = final, true
	a.norm.final, a.dim.final = nil, nil
	a.version++
}

// body is one rendering of the text: the streaming state and the finished lines, for the width and theme they were made for.
type body struct {
	stream render.Stream
	final  []string
	finalW int
	gen    int
}

func (a *AssistantText) Render(width int, _ *theme.Styles, _ bool) []string {
	return a.render(&a.norm, a.md, width)
}

// render makes the lines of the text with one markdown renderer and the state that goes with it.
func (a *AssistantText) render(b *body, md *render.Markdown, width int) []string {
	if g := md.Gen(); g != b.gen {
		b.gen, b.final, b.stream = g, nil, render.Stream{}
	}
	if a.done {
		if b.final == nil || b.finalW != width {
			b.final = b.stream.Final(md, a.text, width)
			b.finalW = width
		}
		return b.final
	}
	lines := b.stream.Lines(md, a.text, width)
	if a.caretOn() && len(lines) > 0 {
		caret := a.clock.st.Secondary.Render("▍")
		last := len(lines) - 1
		for last > 0 && ansi.Strip(lines[last]) == "" { // the caret goes after the last text, not after trailing blank lines
			last--
		}
		// the renderer pads each line to the width: put the caret after the last character
		text := strings.TrimRight(ansi.Strip(lines[last]), " ")
		if w := ansi.StringWidth(text); w+1 <= width {
			joined := ansi.Truncate(lines[last], w, "") + "\x1b[m" + caret
			lines = append(lines[:last:last], append([]string{joined}, lines[last+1:]...)...)
		}
	}
	return lines
}

// SoftLines finds which lines of the rendering only continue the one before, by rendering the
// same Markdown once more at a width where nothing wraps and matching the words (see
// render.SoftWraps). It answers nil when the two do not line up.
func (a *AssistantText) SoftLines(width int, _ *theme.Styles, _ bool, lines []string) []render.Wrap {
	key := softKey{len(a.text) + a.version<<20, width, a.md.Gen()}
	if a.softFor == key && len(a.soft) == len(lines) {
		return a.soft
	}
	wide := a.md.Lines(a.text, render.WideWidth(a.text, width))
	a.soft, a.softFor = render.SoftWraps(a.text, lines, wide), key
	return a.soft
}

// CopyText is the Markdown source, not the rendered box.
func (a *AssistantText) CopyText() string { return a.text }
