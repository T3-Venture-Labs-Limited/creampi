package chat

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/charmbracelet/x/ansi"
)

// TurnSummary is the one line a finished turn's tool rows fold into. Its members
// are hidden by the list until the summary is expanded.
type TurnSummary struct {
	id      string
	members []string // the tool rows, the notes and the reasoning of the turn, in their order
	counts  []nameCount
	total   int
	notes   int // how many of the members are notes
	took    time.Duration
}

type nameCount struct {
	name string
	n    int
}

func (s *TurnSummary) ID() string        { return s.id }
func (s *TurnSummary) Version() int      { return 0 }
func (s *TurnSummary) Railed() bool      { return true }
func (s *TurnSummary) Members() []string { return s.members }

// ExpandsWithAll is true: expand-all opens a folded turn.
func (s *TurnSummary) ExpandsWithAll() bool { return true }

// Text is the summary without decoration: "6 tools · read 3 · edit 2 · 14s", with "2 notes" after the tools when the turn
// wrote any.
func (s *TurnSummary) Text() string {
	parts := []string{plural(s.total, "tool")}
	if s.notes > 0 {
		parts = append(parts, plural(s.notes, "note"))
	}
	for _, c := range s.counts {
		parts = append(parts, fmt.Sprintf("%s %d", c.name, c.n))
	}
	if s.took > 0 {
		parts = append(parts, Elapsed(s.took))
	}
	return strings.Join(parts, " · ")
}

func (s *TurnSummary) Render(width int, st *theme.Styles, expanded bool) []string {
	glyph := "▸"
	hint := "  space or click to open"
	if expanded {
		glyph, hint = "▾", ""
	}
	line := st.ToolRail.Render(railGlyph) + " " + st.Muted.Render(glyph) + " " + st.ToolMeta.Render(s.Text()) + st.Faint.Render(hint)
	return []string{ansi.Truncate(line, max(width, 1), "…")}
}

// CopyText is the summary line.
func (s *TurnSummary) CopyText() string { return s.Text() }

// FoldTurns folds the finished turns that are not folded yet and reports how many it
// folded. A turn folds when it ran at least two tools, every one of them succeeded,
// and its tool rows are followed by the assistant's text; a turn that is still going,
// or with a failed tool, stays as it is. What folds is the tool rows, the notes the agent wrote
// between them and the reasoning between the first tool and the answer: the turn reads as its
// prompt, one line of work, the files it changed (TurnFiles) and its answer. A turn that does not fold gets the files
// too. Folding is only how the transcript is drawn:
// the rows are still there, and expanding the summary shows them.
func (l *List) FoldTurns() int {
	type plan struct {
		at      int
		summary *TurnSummary // nil when only the files are shown
		files   *TurnFiles
		filesAt int
	}
	var plans []plan
	folded := 0
	start := 0
	flush := func(end int) {
		var rows []*ToolRow
		first, last := -1, -1
		for i := start; i < end; i++ {
			if r, ok := l.items[i].(*ToolRow); ok {
				if first < 0 {
					first = i
				}
				last = i
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			return
		}
		answer := -1 // the first finished text after the last tool: what the turn ended on
		for i := last + 1; i < end && answer < 0; i++ {
			if a, ok := l.items[i].(*AssistantText); ok && a.Done() && strings.TrimSpace(a.Text()) != "" {
				answer = i
			}
		}
		if answer < 0 {
			return
		}
		p := plan{at: -1, filesAt: answer}
		if len(rows) >= 2 && !hasFiles(l.items[start:end]) { // one call says it all in its own row
			if files := editsOf(l.items[start:answer]); len(files) > 0 {
				p.files = &TurnFiles{id: "files:" + rows[0].ID(), files: files, clock: rows[0].clock, hl: rows[0].hl, summary: l.fold[rows[0].ID()]}
			}
		}
		defer func() {
			if p.summary != nil || p.files != nil {
				if p.summary != nil && p.files != nil {
					p.files.summary = p.summary.id
				}
				plans = append(plans, p)
			}
		}()
		s := &TurnSummary{}
		order := map[string]int{}
		var counts []nameCount
		at := -1 // where the summary goes: the first thing it hides
		for i := start; i < answer; i++ {
			switch it := l.items[i].(type) {
			case *ToolRow:
				if _, done := l.fold[it.ID()]; done || it.Status != ToolOK {
					return // already folded, or something has not succeeded
				}
				s.members = append(s.members, it.ID())
				if at < 0 {
					at = i
				}
				if it.indent() > 0 { // a call made by another tool is part of it, not another tool
					continue
				}
				s.total++
				s.took += it.took
				j, seen := order[it.Name]
				if !seen {
					j = len(counts)
					order[it.Name] = j
					counts = append(counts, nameCount{name: it.Name})
				}
				counts[j].n++
			case *AssistantText:
				if l.isNoteAt(i) {
					if _, done := l.fold[it.ID()]; done {
						return
					}
					s.members = append(s.members, it.ID())
					s.notes++
					if at < 0 {
						at = i
					}
				}
			case *Thinking:
				if i > first && it.Done() { // the reasoning between the first tool and the answer goes with the work
					if _, done := l.fold[it.ID()]; !done {
						s.members = append(s.members, it.ID())
					}
				}
			}
		}
		if s.total < 2 {
			return
		}
		s.id = "fold:" + l.items[at].ID()
		sort.SliceStable(counts, func(a, b int) bool { return counts[a].n > counts[b].n })
		s.counts = counts
		p.at, p.summary = at, s
	}
	for i, it := range l.items {
		if t, ok := it.(*TextItem); ok && t.User {
			flush(i)
			start = i + 1
		}
	}
	flush(len(l.items))
	for i := len(plans) - 1; i >= 0; i-- { // last first, so earlier positions stay valid
		p := plans[i]
		if p.files != nil { // it comes after the rows, so putting it in first leaves p.at right
			l.insert(p.filesAt, p.files)
		}
		if p.summary == nil {
			continue
		}
		folded++
		l.insert(p.at, p.summary)
		l.setFold(p.summary.ID(), p.summary.members)
	}
	if len(plans) > 0 {
		l.Changed()
	}
	return folded
}

func hasFiles(items []Item) bool {
	for _, it := range items {
		if _, ok := it.(*TurnFiles); ok {
			return true
		}
	}
	return false
}

// UnfoldAll removes every summary and file block and shows the rows it hid.
func (l *List) UnfoldAll() {
	var ids []string
	for _, it := range l.items {
		switch it.(type) {
		case *TurnSummary, *TurnFiles:
			ids = append(ids, it.ID())
		}
	}
	for _, id := range ids {
		l.Remove(id)
	}
	l.fold = map[string]string{}
}
