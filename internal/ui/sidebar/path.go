package sidebar

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ShortPath fits a folder into width columns the way Crush does: home becomes
// ~, and when the path is still too long the folders between ~ and the last one
// shrink to their first letter, oldest first, so the last two names stay whole for as
// long as there is room ("~/.l/s/work-scratch/creampi/work"). The last folder is never cut
// unless nothing else is left.
func ShortPath(p, home string, width int) string {
	if p == "" {
		return "—"
	}
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		p = "~" + strings.TrimPrefix(p, home)
	}
	if ansi.StringWidth(p) <= width {
		return p
	}
	parts := strings.Split(p, "/")
	if len(parts) < 3 {
		return ansi.Truncate(p, width, "…")
	}
	root, last := parts[0], parts[len(parts)-1] // "" for an absolute path, "~" under home
	mid := parts[1 : len(parts)-1]
	// shorten folders from the left, one more at a time, so the last two names stay whole
	// for as long as there is room
	for k := 1; k <= len(mid); k++ {
		out := root + "/"
		for i, f := range mid {
			if i < k {
				f = abbreviate(f)
			}
			out += f + "/"
		}
		out += last
		if ansi.StringWidth(out) <= width {
			return out
		}
	}
	short := make([]string, len(mid))
	for i, f := range mid {
		short[i] = abbreviate(f)
	}
	for start := 1; start <= len(short); start++ { // still too long: drop the oldest folders
		out := root + "/…/" + strings.Join(short[start:], "/")
		if start < len(short) {
			out += "/"
		}
		out += last
		if ansi.StringWidth(out) <= width {
			return out
		}
	}
	return ansi.Truncate(last, width, "…")
}

// abbreviate keeps a folder's first letter, and the dot of a hidden folder.
func abbreviate(s string) string {
	r := []rune(s)
	if len(r) > 1 && r[0] == '.' {
		return string(r[:2])
	}
	if len(r) > 0 {
		return string(r[:1])
	}
	return s
}
