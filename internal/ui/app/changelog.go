package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// /changelog shows what changed in the installed Pi, from the CHANGELOG.md that ships next
// to its executable.

var mdLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)

// piChangelogPath finds CHANGELOG.md beside the Pi that creampi runs, or "".
func (m *Model) piChangelogPath() string {
	bin := m.piPath
	if bin == "" {
		bin, _ = exec.LookPath("pi")
	}
	if bin == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	dir := filepath.Dir(bin)
	// the executable sits at the package root, or one level down (bin/)
	for _, d := range []string{dir, filepath.Dir(dir)} {
		p := filepath.Join(d, "CHANGELOG.md")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// changelogLines turns the markdown into plain rows wrapped to width: links become their
// text and bold marks go; headings stay as they are.
func changelogLines(md string, width int) []string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	md = mdLink.ReplaceAllString(md, "$1")
	md = strings.ReplaceAll(md, "**", "")
	var out []string
	for _, ln := range strings.Split(strings.TrimRight(md, "\n"), "\n") {
		if strings.TrimSpace(ln) == "" {
			out = append(out, "")
			continue
		}
		indent := ""
		if strings.HasPrefix(ln, "- ") {
			indent = "  "
		}
		for i, w := range strings.Split(ansi.Wrap(ln, max(width, 20), ""), "\n") {
			if i > 0 {
				w = indent + w
			}
			out = append(out, w)
		}
	}
	return out
}

func (m *Model) openChangelog() tea.Cmd {
	path := m.piChangelogPath()
	if path == "" {
		return m.showToast("no CHANGELOG.md found next to the pi that creampi runs")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return m.showToast("changelog: " + err.Error())
	}
	f := dialog.Frame{Title: "Pi changelog", Help: "↑↓ scroll · esc close", Large: true}
	for _, ln := range changelogLines(string(b), min(m.w-16, 110)) {
		f.Items = append(f.Items, dialog.Item{Label: ln})
	}
	m.picker = "changelog"
	m.OpenDialog(f)
	return nil
}

func init() {
	localCommands["changelog"] = func(m *Model, _ string) tea.Cmd { return m.openChangelog() }
}
