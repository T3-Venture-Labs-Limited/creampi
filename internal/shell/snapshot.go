package shell

import (
	"github.com/charmbracelet/x/ansi"
)

// Snapshot is what a real terminal needs to show a session as it is now.
type Snapshot struct {
	Screen       string // the emulator's rendering of the active screen
	Cols, Rows   int
	CursorX      int // 0-based
	CursorY      int
	CursorHidden bool
	AltScreen    bool
	Modes        []ansi.Mode
	Title        string
}

// Attach takes a snapshot and subscribes to raw output in one step, so that the
// subscriber receives exactly the output that came after the snapshot: nothing
// is lost between the two and nothing is shown twice.
func (s *Session) Attach() (*Sub, Snapshot) {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	sub := s.Subscribe()
	pos := s.em.CursorPosition()
	snap := Snapshot{
		Screen: s.em.Render(), Cols: s.em.Width(), Rows: s.em.Height(),
		CursorX: pos.X, CursorY: pos.Y, CursorHidden: s.em.CursorHidden(),
		AltScreen: s.AltScreen(), Modes: s.Modes(), Title: s.Title(),
	}
	return sub, snap
}
