// Package notify decides when creampi should raise a desktop notification and
// builds the terminal sequence that delivers it (design D14).
package notify

import (
	"strings"
	"time"
)

// Should reports whether a trigger (a settled run, a dialog, or a crash) is
// worth a desktop notification.
//
// A focused window never notifies. With no focus reports at all, only a run
// that has already lasted more than 10 seconds notifies: a short run that
// finishes before the terminal has said whether we are focused stays quiet.
func Should(enabled, focusKnown, focused bool, runFor time.Duration) bool {
	if !enabled {
		return false
	}
	if !focusKnown {
		return runFor > 10*time.Second
	}
	return !focused
}

// PassthroughOff reports that tmux will not forward the sequence, so the
// caller should use notify-send instead. "on" and "all" both forward.
func PassthroughOff(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "all":
		return false
	}
	return true
}

// Fallback is the program that raises a desktop notification when the terminal sequence cannot
// get through (tmux without allow-passthrough): osascript on macOS, notify-send elsewhere.
func Fallback(goos, title, body string) (name string, args []string) {
	if goos == "darwin" {
		esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
		script := `display notification "` + esc.Replace(clean(body)) + `" with title "` + esc.Replace(clean(title)) + `"`
		return "osascript", []string{"-e", script}
	}
	return "notify-send", []string{"--app-name", "creampi", clean(title), clean(body)}
}

// OSC777 is the notification sequence. Inside tmux it is wrapped so tmux
// passes it through (inner escapes doubled, DCS frame).
func OSC777(title, body string, inTmux bool) string {
	seq := "\x1b]777;notify;" + clean(title) + ";" + clean(body) + "\x07"
	if !inTmux {
		return seq
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

func clean(s string) string {
	s = strings.ReplaceAll(s, "\x1b", "")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, ";", ",")
	return s
}
