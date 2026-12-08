package chat

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// TextItem is a user or assistant message made of plain text. (Assistant
// Markdown replaces the body renderer in task 3.4.)
type TextItem struct {
	id      string
	User    bool
	text    string
	version int
	at      time.Time // when the message was sent, when known
}

func NewUser(id, text string) *TextItem      { return &TextItem{id: id, User: true, text: text} }
func NewAssistant(id, text string) *TextItem { return &TextItem{id: id, text: text} }

// WithTime records when the message was sent.
func (t *TextItem) WithTime(at time.Time) *TextItem {
	t.at = at
	return t
}

// At is when the message was sent, or the zero time when that is not known.
func (t *TextItem) At() time.Time { return t.at }

func (t *TextItem) ID() string   { return t.id }
func (t *TextItem) Version() int { return t.version }
func (t *TextItem) Text() string { return t.text }
func (t *TextItem) SetText(s string) {
	if s != t.text {
		t.text, t.version = s, t.version+1
	}
}

const accentBar = "│ "

func (t *TextItem) Render(width int, st *theme.Styles, _ bool) []string {
	if t.User {
		inner := max(width-ansi.StringWidth(accentBar), 1)
		bar := st.Primary.Render("│") + " "
		var out []string
		for _, ln := range strings.Split(ansi.Wrap(t.text, inner, ""), "\n") {
			out = append(out, bar+ln)
		}
		return out
	}
	return strings.Split(ansi.Wrap(t.text, max(width, 1), ""), "\n")
}

// SoftLines says which wrapped lines continue the one before.
func (t *TextItem) SoftLines(width int, _ *theme.Styles, _ bool, lines []string) []render.Wrap {
	inner := width
	if t.User {
		inner = max(width-ansi.StringWidth(accentBar), 1)
	}
	got, wraps := wrapSoft(t.text, inner)
	if len(got) != len(lines) {
		return nil
	}
	return wraps
}

// Notice is a one-off labelled line group: custom extension messages, errors,
// crash output.
type Notice struct {
	id    string
	label string
	text  string
	err   bool
}

func NewNotice(id, label, text string, isErr bool) *Notice {
	return &Notice{id: id, label: label, text: text, err: isErr}
}

func (n *Notice) ID() string { return n.id }

// IsErr reports whether the notice is drawn as a failure.
func (n *Notice) IsErr() bool  { return n.err }
func (n *Notice) Version() int { return 0 }
func (n *Notice) Render(width int, st *theme.Styles, _ bool) []string {
	lab := st.Muted.Render("[" + n.label + "]")
	if n.err {
		lab = st.Err.Render("[" + n.label + "]")
	}
	body := strings.Split(ansi.Wrap(n.text, max(width-2, 1), ""), "\n")
	out := []string{lab}
	for _, ln := range body {
		out = append(out, "  "+st.Subtle.Render(ln))
	}
	return out
}

// SoftLines: the label line is a line of its own; the text under it wraps.
func (n *Notice) SoftLines(width int, _ *theme.Styles, _ bool, lines []string) []render.Wrap {
	got, wraps := wrapSoft(n.text, max(width-2, 1))
	if len(got)+1 != len(lines) {
		return nil
	}
	return append([]render.Wrap{render.WrapNone}, wraps...)
}

// Bash is a `!cmd` execution: the command and its (collapsed) output.
type Bash struct {
	id        string
	Command   string
	Output    string
	ExitCode  int
	Cancelled bool
	Exclude   bool
}

func NewBash(id, cmd, output string, exit int, cancelled, exclude bool) *Bash {
	return &Bash{id: id, Command: cmd, Output: output, ExitCode: exit, Cancelled: cancelled, Exclude: exclude}
}

func (b *Bash) ID() string   { return b.id }
func (b *Bash) Version() int { return 0 }

const bashPreviewLines = 10

func (b *Bash) Render(width int, st *theme.Styles, expanded bool) []string {
	pfx := "$ "
	if b.Exclude {
		pfx = "!! $ "
	}
	head := st.Primary.Render(pfx) + st.Base.Render(b.Command)
	switch {
	case b.Cancelled:
		head += st.Warn.Render("  cancelled")
	case b.ExitCode != 0:
		head += st.Err.Render(fmt.Sprintf("  exit %d", b.ExitCode))
	}
	out := []string{ansi.Truncate(head, max(width, 1), "…")}
	body := strings.Split(strings.TrimRight(ansi.Wrap(b.Output, max(width-2, 1), ""), "\n"), "\n")
	if b.Output == "" {
		return out
	}
	shown := body
	if !expanded && len(body) > bashPreviewLines {
		shown = body[:bashPreviewLines]
	}
	for _, ln := range shown {
		out = append(out, "  "+st.Subtle.Render(ln))
	}
	if len(shown) < len(body) {
		out = append(out, st.Muted.Render(fmt.Sprintf("  … %d more lines · space or click to expand", len(body)-len(shown))))
	}
	return out
}

// SoftLines: the command line is a line of its own, then the wrapped output.
func (b *Bash) SoftLines(width int, _ *theme.Styles, expanded bool, lines []string) []render.Wrap {
	if b.Output == "" {
		return nil
	}
	got, wraps := wrapSoft(strings.TrimRight(b.Output, "\n"), max(width-2, 1))
	shown := len(got)
	if !expanded && shown > bashPreviewLines {
		shown = bashPreviewLines
	}
	more := 0
	if shown < len(got) {
		more = 1 // the "… N more lines" line
	}
	if 1+shown+more != len(lines) {
		return nil
	}
	out := append([]render.Wrap{render.WrapNone}, wraps[:shown]...)
	if more == 1 {
		out = append(out, render.WrapNone)
	}
	return out
}

// Summary is a compaction or branch summary: a labelled row whose text
// collapses to a few lines.
type Summary struct {
	id    string
	label string // "compaction" or "branch summary"
	meta  string // "150k → ~32k tokens"
	text  string
}

func NewSummary(id, label, meta, text string) *Summary {
	return &Summary{id: id, label: label, meta: meta, text: text}
}

// SoftLines: the label line is a line of its own, then the wrapped summary.
func (s *Summary) SoftLines(width int, _ *theme.Styles, expanded bool, lines []string) []render.Wrap {
	txt := strings.TrimSpace(s.text)
	if txt == "" {
		return nil
	}
	got, wraps := wrapSoft(txt, max(width-2, 1))
	shown, more := len(got), 0
	if !expanded && shown > summaryPreviewLines {
		shown, more = summaryPreviewLines, 1
	}
	if 1+shown+more != len(lines) {
		return nil
	}
	out := append([]render.Wrap{render.WrapNone}, wraps[:shown]...)
	if more == 1 {
		out = append(out, render.WrapNone)
	}
	return out
}

func (s *Summary) ID() string   { return s.id }
func (s *Summary) Version() int { return 0 }

func (s *Summary) Render(width int, st *theme.Styles, expanded bool) []string {
	head := st.Info.Render("◆ " + s.label)
	if s.meta != "" {
		head += " " + st.Muted.Render(s.meta)
	}
	out := []string{ansi.Truncate(head, max(width, 1), "…")}
	txt := strings.TrimSpace(s.text)
	if txt == "" {
		return out
	}
	body := strings.Split(ansi.Wrap(txt, max(width-2, 1), ""), "\n")
	shown := body
	if !expanded && len(body) > summaryPreviewLines {
		shown = body[:summaryPreviewLines]
	}
	for _, ln := range shown {
		out = append(out, "  "+st.Subtle.Render(ln))
	}
	if len(shown) < len(body) {
		out = append(out, st.Muted.Render(fmt.Sprintf("  … %d more lines", len(body)-len(shown))))
	}
	return out
}

const summaryPreviewLines = 4

// Tokens formats a token count as "150k".
func Tokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprint(n)
}

// Copier is implemented by items that know their plain text.
type Copier interface{ CopyText() string }

// CopyText is the message text.
func (t *TextItem) CopyText() string { return t.text }

// CopyText is the notice text with its label.
func (n *Notice) CopyText() string { return "[" + n.label + "] " + n.text }

// CopyText is the command and its output.
func (b *Bash) CopyText() string { return strings.TrimRight("$ "+b.Command+"\n"+b.Output, "\n") }

// CopyText is the summary text.
func (s *Summary) CopyText() string { return s.text }

// PlainText is the text to copy for any item: its own CopyText, or its
// rendered lines stripped of colour.
func PlainText(it Item, width int, st *theme.Styles) string {
	if c, ok := it.(Copier); ok {
		return c.CopyText()
	}
	var out []string
	for _, ln := range it.Render(width, st, true) {
		out = append(out, strings.TrimRight(ansi.Strip(ln), " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// ReplyRule closes an assistant reply: a thin line naming the model that wrote it
// and, when known, how long the run took: "◇ model via provider in 3.2s ────".
type ReplyRule struct {
	id       string
	model    string
	provider string
	took     time.Duration // < 0 when not known (a reply read back from history)
	marks    int           // how many scores the turn's trace has, when it was looked up or scored in this run
}

func NewReplyRule(id, model, provider string, took time.Duration) *ReplyRule {
	return &ReplyRule{id: id, model: model, provider: provider, took: took}
}

func (r *ReplyRule) ID() string   { return r.id }
func (r *ReplyRule) Version() int { return r.marks }

func (r *ReplyRule) Render(width int, st *theme.Styles, _ bool) []string {
	label := r.model
	if label == "" {
		label = "reply"
	}
	if r.provider != "" {
		label += " via " + r.provider
	}
	if r.took >= 0 {
		label += " in " + Elapsed(r.took)
	}
	if r.marks > 0 {
		label += "  ✎ " + strconv.Itoa(r.marks)
	}
	head := st.Primary.Render("◇") + " " + st.Muted.Render(ansi.Truncate(label, max(width-4, 1), "…")) + " "
	fill := max(width-ansi.StringWidth(head), 0)
	return []string{head + st.Faint.Render(strings.Repeat("─", fill))}
}
