package shell

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Limits for output queries.
const (
	DefaultLines = 20
	MaxLines     = 200
	DefaultChars = 5 * 1024
	MaxChars     = 50 * 1024
)

// Query asks for a session's output.
type Query struct {
	Lines       int    // how many rendered lines (default 20, max 200)
	MaxChars    int    // character cap (default 5 KB, max 50 KB)
	Offset      int    // with Paged: the first rendered line to return
	Paged       bool   // use Offset (0 is the first line of all output)
	Incremental bool   // only lines not returned to this caller before
	Drain       bool   // raw output since this caller's last drain
	Caller      string // whose cursor to use; "" is a shared default caller
}

// Result is the answer to a Query.
type Result struct {
	Text      string
	Lines     int   // how many lines the text holds
	Total     int   // rendered lines in the session now
	Truncated bool  // older output was dropped (ring overrun or character cap)
	Offset    int   // for paging: the first line returned
	Next      int   // for paging: the offset after the last line returned
	RingEnd   int64 // for drain: the ring offset after the data
}

func clampQuery(q Query) Query {
	if q.Lines <= 0 {
		q.Lines = DefaultLines
	}
	if q.Lines > MaxLines {
		q.Lines = MaxLines
	}
	if q.MaxChars <= 0 {
		q.MaxChars = DefaultChars
	}
	if q.MaxChars > MaxChars {
		q.MaxChars = MaxChars
	}
	return q
}

// renderedLines is the scrollback followed by the screen, as plain text with
// trailing spaces and trailing blank lines removed. The screen comes from
// Render(), a snapshot taken under the emulator's lock: the cells the emulator
// hands out are pointers into its live buffer and must not be read after the
// lock is released.
func (s *Session) renderedLines() []string {
	var out []string
	cols := s.em.Width()
	for y := 0; y < s.em.ScrollbackLen(); y++ {
		var b strings.Builder
		for x := 0; x < cols; {
			c := s.em.ScrollbackCellAt(x, y)
			w := 1
			if c != nil {
				b.WriteString(c.Content)
				w = max(c.Width, 1)
				if c.Content == "" {
					b.WriteByte(' ')
				}
			} else {
				b.WriteByte(' ')
			}
			x += w
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	for _, ln := range strings.Split(ansi.Strip(s.em.Render()), "\n") {
		out = append(out, strings.TrimRight(ln, " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Output answers a query.
func (s *Session) Output(q Query) Result {
	q = clampQuery(q)
	if q.Drain {
		return s.drain(q)
	}
	all := s.renderedLines()
	res := Result{Total: len(all)}
	var pick []string
	switch {
	case q.Incremental:
		s.mu.Lock()
		cur := s.cursors[q.Caller]
		if cur > len(all) { // the screen was cleared: start over
			cur = 0
		}
		end := min(cur+q.Lines, len(all))
		pick = all[cur:end]
		res.Offset, res.Next = cur, end
		s.cursors[q.Caller] = end
		s.mu.Unlock()
		res.Truncated = len(all)-cur > q.Lines // more waiting for the next call
	case q.Paged:
		off := min(max(q.Offset, 0), len(all))
		end := min(off+q.Lines, len(all))
		pick = all[off:end]
		res.Offset, res.Next = off, end
	default:
		off := max(len(all)-q.Lines, 0)
		pick = all[off:]
		res.Offset, res.Next = off, len(all)
	}
	text := strings.Join(pick, "\n")
	if len(text) > q.MaxChars {
		text = "…" + text[len(text)-q.MaxChars:]
		res.Truncated = true
	}
	res.Text, res.Lines = text, len(pick)
	return res
}

func (s *Session) drain(q Query) Result {
	s.mu.Lock()
	from := s.drains[q.Caller]
	s.mu.Unlock()
	data, end, trunc := s.ring.Since(from)
	s.mu.Lock()
	s.drains[q.Caller] = end
	s.mu.Unlock()
	text := ansi.Strip(string(data))
	if len(text) > q.MaxChars {
		text = "…" + text[len(text)-q.MaxChars:]
		trunc = true
	}
	return Result{Text: text, Lines: strings.Count(text, "\n") + 1, Truncated: trunc, RingEnd: end}
}
