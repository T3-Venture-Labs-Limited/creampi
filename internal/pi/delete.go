package pi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
)

// ErrNoTrash means no trash tool is installed. Delete never falls back to
// removing the file by itself: the caller must ask and pass permanent=true.
var ErrNoTrash = errors.New("no trash tool found")

// TrashTimeout bounds one trash command.
const TrashTimeout = 5 * time.Second

// RefusedError is why a session cannot be deleted or renamed right now.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// Guard checks, at the moment of asking, that nothing is using a session:
// it is not the session creampi has open, no live Pi has claimed it, and no
// other creampi holds its lock. Call it again right before acting.
func Guard(agentDir, file, id, open string) error {
	if open != "" && canonical(open) == canonical(file) {
		return &RefusedError{"this is the open session"}
	}
	if c, ok := FindClaim(agentDir, file, id); ok {
		return &RefusedError{fmt.Sprintf("open in pi (pid %d)", c.PID)}
	}
	if l, ok := lock.Live(file); ok {
		return &RefusedError{fmt.Sprintf("locked by creampi (pid %d)", l.PID)}
	}
	return nil
}

// Trasher moves a file to the trash. found is false when no tool exists.
type Trasher func(ctx context.Context, file string) (found bool, err error)

// SystemTrash uses `trash`, else `gio trash`, with a 5 s timeout.
func SystemTrash(ctx context.Context, file string) (bool, error) {
	if !filepath.IsAbs(file) { // an absolute path can never be read as an option
		return true, fmt.Errorf("refusing a relative path: %s", file)
	}
	var argv []string
	if p, err := exec.LookPath("trash"); err == nil {
		argv = []string{p, file}
	} else if p, err := exec.LookPath("gio"); err == nil {
		argv = []string{p, "trash", file}
	} else {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, TrashTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return true, fmt.Errorf("trash timed out after %s", TrashTimeout)
		}
		return true, fmt.Errorf("trash failed: %s", firstLine(string(out), err))
	}
	return true, nil
}

func firstLine(s string, err error) string {
	for i, r := range s {
		if r == '\n' {
			s = s[:i]
			break
		}
	}
	if s == "" {
		return err.Error()
	}
	return s
}

// Deleter removes sessions.
type Deleter struct {
	AgentDir string
	Open     string // the session creampi has open
	Trash    Trasher
}

// Delete re-checks the guards, then moves the file to the trash. If no trash
// tool exists it returns ErrNoTrash unless permanent is true, in which case it
// removes the file (the caller has asked the user). A failing trash command is
// an error, never a silent permanent delete. It returns how the file went.
func (d Deleter) Delete(ctx context.Context, file, id string, permanent bool) (string, error) {
	if err := Guard(d.AgentDir, file, id, d.Open); err != nil {
		return "", err
	}
	trash := d.Trash
	if trash == nil {
		trash = SystemTrash
	}
	found, err := trash(ctx, file)
	switch {
	case found && err != nil:
		return "", err
	case found:
		_ = os.Remove(lock.Path(file)) // a dead owner's lock file
		return "moved to trash", nil
	case !permanent:
		return "", ErrNoTrash
	}
	if err := Guard(d.AgentDir, file, id, d.Open); err != nil { // asked a person meanwhile: check again
		return "", err
	}
	if err := os.Remove(file); err != nil {
		return "", err
	}
	_ = os.Remove(lock.Path(file))
	return "deleted", nil
}
