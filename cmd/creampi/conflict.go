package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

type choice int

const (
	choiceCancel choice = iota
	choiceFork
	choiceOpenAnyway
)

// askConflict is the start-up question when a session is already in use. It
// runs before the screen opens (the in-app picker offers the same choices
// later). Anything other than a clear answer cancels, so a stray Enter or a
// closed stdin never opens a session somebody else is using.
func askConflict(in io.Reader, out io.Writer, warning string, allowOpenAnyway bool) choice {
	opts := "[f]ork into a new session, [c]ancel"
	if allowOpenAnyway {
		opts = "[o]pen anyway, [f]ork into a new session, [c]ancel"
	}
	fmt.Fprintf(out, "%s\n%s (default: cancel): ", warning, opts)
	line, _ := bufio.NewReader(in).ReadString('\n')
	fmt.Fprintln(out)
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "f", "fork":
		return choiceFork
	case "o", "open", "open anyway":
		if allowOpenAnyway {
			return choiceOpenAnyway
		}
	}
	return choiceCancel
}

// guardSession runs the checks before Pi opens an existing session (design
// D9): the creampi lock first, then another Pi's live claim. It returns the
// target to open: the same file (lock held by holder), or a fork of it.
func guardSession(h *lock.Holder, agentDir string, t pi.Target, in io.Reader, out io.Writer) (pi.Target, error) {
	l, err := lock.Acquire(t.File, version)
	var held *lock.HeldError
	switch {
	case errors.As(err, &held):
		msg := fmt.Sprintf("This session is open in another creampi (pid %d on %s).", held.By.PID, held.By.Host)
		if askConflict(in, out, msg, false) != choiceFork {
			return t, errors.New("cancelled")
		}
		return pi.Target{Fork: t.File}, nil // locked once Pi reports the new file
	case err != nil:
		return t, err
	}
	var id string
	if hd, err := pi.ReadHeader(t.File); err == nil {
		id = hd.ID
	}
	if c, ok := pi.FindClaim(agentDir, t.File, id); ok {
		msg := fmt.Sprintf("A Pi process (pid %d) may be using this session.", c.PID)
		switch askConflict(in, out, msg, true) {
		case choiceOpenAnyway:
		case choiceFork:
			l.Release()
			return pi.Target{Fork: t.File}, nil
		default:
			l.Release()
			return t, errors.New("cancelled")
		}
	}
	h.Adopt(l)
	return t, nil
}
