package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
)

// The branch's diff counts ("+20.9k −518") shown next to the branch name. They are read off the UI
// loop, no more than once every diffEvery, and a result for another folder is thrown away.
const (
	diffEvery    = 2 * time.Second
	diffDebounce = 150 * time.Millisecond // a burst of triggers waits this long and gives one read
)

type diffStats struct {
	// fn reads the counts; tests replace it.
	fn func(ctx context.Context, dir string) (gitdiff.Stat, error)
	// filesFn lists the uncommitted files the sidebar shows, like git status; nil skips it.
	filesFn func(ctx context.Context, dir string) ([]gitdiff.File, error)
	files   []gitdiff.File
	cwd     string // the folder stat belongs to
	stat    gitdiff.Stat
	// known is false until a read succeeded for cwd, and again after one failed or timed out: no
	// number is better than a wrong one.
	known    bool
	notRepo  bool
	last     time.Time // when the last read started
	due      time.Time // a read is scheduled for then; zero if none
	gen      int
	inflight bool
	again    bool // a trigger arrived while a read was running
}

type diffTickMsg struct{ gen int }

type diffStatsMsg struct {
	cwd      string
	stat     gitdiff.Stat
	err      error
	files    []gitdiff.File
	gotFiles bool
}

func realDiffStats(ctx context.Context, dir string) (gitdiff.Stat, error) {
	return gitdiff.Stats(ctx, dir)
}

func realDiffFiles(ctx context.Context, dir string) ([]gitdiff.File, error) {
	return gitdiff.Files(ctx, dir, gitdiff.Uncommitted)
}

// diffKick asks for a fresh read. It is cheap to call on every trigger: a read is already
// scheduled, or it schedules one for the next free moment.
func (m *Model) diffKick() tea.Cmd {
	ds := &m.ds
	if ds.fn == nil || m.cwd == "" {
		return nil
	}
	if ds.cwd != m.cwd { // another folder: the old numbers do not apply
		*ds = diffStats{fn: ds.fn, filesFn: ds.filesFn, cwd: m.cwd, gen: ds.gen}
	}
	if ds.notRepo || !ds.due.IsZero() {
		return nil
	}
	now := m.now()
	due := now.Add(diffDebounce)
	if t := ds.last.Add(diffEvery); t.After(due) {
		due = t
	}
	ds.due = due
	ds.gen++
	gen := ds.gen
	return tea.Tick(due.Sub(now), func(time.Time) tea.Msg { return diffTickMsg{gen: gen} })
}

// diffTick starts the scheduled read.
func (m *Model) diffTick(msg diffTickMsg) tea.Cmd {
	ds := &m.ds
	if msg.gen != ds.gen || ds.due.IsZero() {
		return nil
	}
	ds.due = time.Time{}
	if ds.inflight {
		ds.again = true
		return nil
	}
	ds.inflight, ds.last = true, m.now()
	fn, filesFn, cwd := ds.fn, ds.filesFn, m.cwd
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		st, err := fn(ctx, cwd)
		msg := diffStatsMsg{cwd: cwd, stat: st, err: err}
		if err == nil && filesFn != nil {
			if fs, ferr := filesFn(ctx, cwd); ferr == nil {
				msg.files, msg.gotFiles = fs, true
			}
		}
		return msg
	}
}

// diffDone takes a finished read.
func (m *Model) diffDone(msg diffStatsMsg) tea.Cmd {
	ds := &m.ds
	ds.inflight = false
	if msg.cwd != m.cwd { // the folder changed while git ran: this answer is for the old one
		ds.again = false
		return m.diffKick()
	}
	switch {
	case errors.Is(msg.err, gitdiff.ErrNotRepo):
		ds.known, ds.notRepo = false, true
	case msg.err != nil:
		ds.known = false
	default:
		ds.stat, ds.known = msg.stat, true
	}
	if msg.gotFiles {
		ds.files = msg.files
	} else if !ds.known {
		ds.files = nil // an unknown answer is not shown as a file list either
	}
	if ds.again {
		ds.again = false
		return m.diffKick()
	}
	return nil
}

// diffEvent turns Pi events into refresh triggers: a tool that can change files finished, or the
// turn ended.
func (m *Model) diffEvent(typ string, toolName string) tea.Cmd {
	switch typ {
	case "agent_end", "agent_settled":
		return m.diffKick()
	case "tool_execution_end":
		switch toolName {
		case "edit", "write", "bash":
			return m.diffKick()
		}
	}
	return nil
}

// Diff is the counts as shown: the added and removed parts, or empty when there is nothing to show.
func (m *Model) diffParts() (add, del string) {
	ds := &m.ds
	if !ds.known || ds.cwd != m.cwd || (ds.stat.Added == 0 && ds.stat.Removed == 0) {
		return "", ""
	}
	return "+" + shortCount(ds.stat.Added), "−" + shortCount(ds.stat.Removed)
}

// diffText is the counts as plain text ("+20.9k −518"), or "".
func (m *Model) diffText() string {
	a, d := m.diffParts()
	if a == "" {
		return ""
	}
	return a + " " + d
}

// diffStyled is the counts in the added and removed colours.
func (m *Model) diffStyled() string {
	a, d := m.diffParts()
	if a == "" {
		return ""
	}
	return lipgloss.NewStyle().Foreground(m.styles.T.DiffAdd).Render(a) + " " + lipgloss.NewStyle().Foreground(m.styles.T.DiffDel).Render(d)
}

// shortCount writes 1,000 and more as 1.2k, 20.9k, 150k and 1.3M.
func shortCount(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 999_500:
		f := float64(n) / 1000
		if f < 100 {
			s := fmt.Sprintf("%.1f", f)
			if strings.HasSuffix(s, ".0") {
				s = strings.TrimSuffix(s, ".0")
			}
			if s != "100" {
				return s + "k"
			}
		}
		return fmt.Sprintf("%.0fk", f)
	}
	f := float64(n) / 1e6
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0") + "M"
}

// toolNameOf reads the tool's name out of a tool_execution_* event.
func toolNameOf(raw []byte) string {
	var e struct {
		Name string `json:"toolName"`
	}
	_ = json.Unmarshal(raw, &e)
	return e.Name
}
