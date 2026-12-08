package shell

import "strings"

// ChildEnv is the environment a shell session gets: the given one without
// creampi's private variables (the bridge token and socket among them) and
// without TMUX, so programs do not try tmux-specific behaviour inside a PTY that
// is not tmux, with TERM set for the emulator.
func ChildEnv(env []string, extra ...string) []string {
	out := make([]string, 0, len(env)+len(extra)+2)
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(name, "CREAMPI_"),
			name == "TMUX", name == "TMUX_PANE",
			name == "TERM", name == "COLORTERM", name == "TERM_PROGRAM", name == "TERM_PROGRAM_VERSION":
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
	return append(out, extra...)
}
