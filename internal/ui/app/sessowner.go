package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// sessOwner says who has a session open.
type sessOwner int

const (
	ownerNone    sessOwner = iota // nobody: it can be resumed
	ownerCurrent                  // this creampi, right now
	ownerCreampi                  // another running creampi
	ownerPi                       // a plain Pi (or another tool) that registered a live claim
)

// ownerOf looks at the lock file and the live claims. A lock left by a process
// that has since exited is not an owner.
func (m *Model) ownerOf(s pi.Summary) (sessOwner, int) {
	if m.be != nil && samePath(m.be.SessionFile(), s.File) {
		return ownerCurrent, os.Getpid()
	}
	if info, ok := lock.Live(s.File); ok && info.PID != os.Getpid() {
		return ownerCreampi, info.PID
	}
	if c, ok := pi.FindClaim(m.agentDir, s.File, s.ID); ok {
		return ownerPi, c.PID
	}
	return ownerNone, 0
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra, e1 := filepath.EvalSymlinks(a)
	rb, e2 := filepath.EvalSymlinks(b)
	return e1 == nil && e2 == nil && ra == rb
}

// ownerHint is the short word on a row.
func ownerHint(o sessOwner, pid int) string {
	switch o {
	case ownerCurrent:
		return "● current"
	case ownerCreampi:
		return fmt.Sprintf("open in creampi %d", pid)
	case ownerPi:
		return fmt.Sprintf("open in pi %d", pid)
	}
	return ""
}

// ownerExplain is the side-pane text for a session someone has open.
func ownerExplain(o sessOwner, pid int) []string {
	switch o {
	case ownerCurrent:
		return []string{"This is the session you are in. Enter closes this window."}
	case ownerCreampi, ownerPi:
		who := "another creampi"
		if o == ownerPi {
			who = "a plain pi"
		}
		return []string{
			fmt.Sprintf("Open in %s (process %d).", who, pid),
			"Resuming it here would have two programs writing one file. Enter forks a copy you can use here; the other one is not touched.",
		}
	}
	return nil
}
