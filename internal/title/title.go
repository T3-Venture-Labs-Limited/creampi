// Package title makes the short names sessions are listed under. A session's name is what the
// session browser shows, so it has to say what the session is about and fit in a list row: at most
// MaxLen columns, a few words, no quotes or punctuation.
//
// Two titles are made for a new session. Fallback is instant and local: the first prompt, cleaned and
// cut. Generate asks a model for a better one: through the running Pi when Options.Ask is set (its
// providers and sign-ins, extensions' included), else one `pi --print` run with no session, no tools
// and no extensions. A failed or slow model leaves the fallback in place, so a session always has a name.
package title

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// MaxLen is the most columns a title may take. The session browser's list has about 40 columns for a
// name beside its details at the widest layout.
const MaxLen = 40

// Kind says what the title is made from.
type Kind int

const (
	// FirstPrompt: the user's opening request in a new session.
	FirstPrompt Kind = iota
	// Compaction: the summary Pi wrote when it compacted the session.
	Compaction
)

// inputLimit bounds what is sent to the model: a title needs the gist, not the whole text.
const inputLimit = 1500

// Prompt is what the model is asked.
func Prompt(kind Kind, text string) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > inputLimit {
		text = string(r[:inputLimit]) + "…"
	}
	what := "the opening request of a coding session"
	if kind == Compaction {
		what = "the summary of a coding session so far"
	}
	return "Write a title for a coding session, from " + what + " below. Rules: at most 6 words and 40 characters; " +
		"say what the work is about, in plain words; no quotes, no trailing punctuation, no markdown, no \"Title:\" prefix. " +
		"Reply with the title alone.\n\n<text>\n" + text + "\n</text>"
}

// Clean turns a model's reply into a title: its first non-empty line without markup, quotes or a
// "Title:" label, one space between words, cut at a word to at most MaxLen columns. It returns ""
// when nothing usable is left.
func Clean(raw string) string {
	line := ""
	for _, ln := range strings.Split(raw, "\n") {
		if strings.TrimSpace(ln) != "" {
			line = ln
			break
		}
	}
	line = ansi.Strip(line)
	line = strings.TrimSpace(line)
	for _, p := range []string{"title:", "session title:", "# ", "## ", "### ", "- ", "* "} {
		if strings.HasPrefix(strings.ToLower(line), p) {
			line = strings.TrimSpace(line[len(p):])
		}
	}
	line = strings.Map(func(r rune) rune {
		switch r {
		case '"', '\'', '`', '*', '_', '“', '”', '‘', '’', '«', '»':
			return -1
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, line)
	line = strings.TrimRight(strings.Join(strings.Fields(line), " "), ".,;:!?-– ")
	return cut(line, MaxLen)
}

// cut shortens s to at most n columns, at a word boundary when there is one past half the width.
func cut(s string, n int) string {
	if ansi.StringWidth(s) <= n {
		return s
	}
	out := ansi.Truncate(s, n, "")
	// cut in the middle of a word: go back to the end of the word before, if that keeps most of it
	if rest := s[len(out):]; rest != "" && !strings.HasPrefix(rest, " ") {
		if i := strings.LastIndex(out, " "); i > n/2 {
			out = out[:i]
		}
	}
	return strings.TrimRight(strings.TrimSpace(out), ".,;:!?-– ")
}

// Fallback is a title made from the text alone, with no model: its first line or sentence, cleaned
// and cut to MaxLen. A prompt that is only a command or a path still yields something.
func Fallback(text string) string {
	text = strings.TrimSpace(ansi.Strip(text))
	for _, ln := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			text = t
			break
		}
	}
	if i := strings.IndexAny(text, ".?!"); i > 8 && i < len(text)-1 && text[i+1] == ' ' {
		text = text[:i] // the first sentence
	}
	words := strings.Fields(text)
	for _, lead := range []string{"i need you to ", "i want you to ", "i would like you to ", "can you ", "could you ", "would you ", "please ", "i need to ", "i want to ", "let's ", "lets "} {
		if low := strings.ToLower(strings.Join(words, " ")); strings.HasPrefix(low, lead) && len(strings.Fields(lead)) < len(words) {
			words = words[len(strings.Fields(lead)):]
		}
	}
	if len(words) > 6 {
		words = words[:6]
	}
	for len(words) > 2 && trailing[strings.ToLower(strings.Trim(words[len(words)-1], ".,;:"))] {
		words = words[:len(words)-1] // never end on "the", "to", "on"...
	}
	out := Clean(strings.Join(words, " "))
	if out == "" {
		return ""
	}
	return strings.ToUpper(out[:1]) + out[1:]
}

var trailing = map[string]bool{"the": true, "a": true, "an": true, "to": true, "on": true, "of": true, "in": true, "for": true,
	"and": true, "or": true, "with": true, "about": true, "into": true, "at": true, "by": true, "from": true, "that": true, "is": true}

// Options say how to run the model.
type Options struct {
	PiPath string
	Cwd    string
	Env    []string
	Model  string // provider/id; "" lets Pi choose
	// Ask, when set, asks the running Pi: model is provider/id, "" for the session's.
	// It returns ErrAskUnavailable when the running Pi cannot be asked; only then is a separate
	// Pi started instead.
	Ask     func(ctx context.Context, model, prompt string) (string, error)
	Timeout time.Duration
}

// ErrNoTitle is every failure to get a usable title from the model. It never carries the model's text.
var ErrNoTitle = errors.New("no title from the model")

// ErrAskUnavailable is what Options.Ask returns when the running Pi cannot make model calls.
var ErrAskUnavailable = errors.New("the running Pi cannot be asked")

// Generate asks a model for a title, without tools and without a saved session: through the running
// Pi when it can be asked, else with one `pi --print` with no session, no tools, no extensions, no
// skills and no context files, so nothing in the folder can change and nothing is saved. The answer
// is cleaned; an empty one is an error.
func Generate(ctx context.Context, o Options, kind Kind, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", ErrNoTitle
	}
	t := o.Timeout
	if t <= 0 {
		t = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	if o.Ask != nil {
		raw, err := o.Ask(ctx, o.Model, Prompt(kind, text))
		if err == nil {
			if got := Clean(raw); got != "" {
				return got, nil
			}
			return "", ErrNoTitle
		}
		if !errors.Is(err, ErrAskUnavailable) {
			return "", ErrNoTitle
		}
	}
	if o.PiPath == "" {
		return "", ErrNoTitle
	}
	args := []string{"--print", "--no-session", "-ne", "-ns", "-nt", "-nc", "-np", "--no-mcp", "--thinking", "off"}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	args = append(args, Prompt(kind, text))
	cmd := exec.CommandContext(ctx, o.PiPath, args...)
	cmd.Dir = o.Cwd
	cmd.Env = o.Env
	cmd.WaitDelay = 500 * time.Millisecond // a child that keeps the pipe open must not outlive the timeout
	out, err := cmd.Output()               // stderr is dropped: it can hold anything
	if err != nil {
		return "", ErrNoTitle
	}
	if got := Clean(string(out)); got != "" {
		return got, nil
	}
	return "", ErrNoTitle
}
