// Package doctor reports whether creampi can work here. It only reads files
// and looks things up on PATH: it never starts Pi or any other program.
package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// TestedPi is the oldest Pi version creampi's tests run against; CI also runs the newest (see
// .github/workflows/ci.yml). An older Pi gets a warning, a newer one does not.
const TestedPi = "1.4.0"

// Level is how serious a finding is.
type Level int

const (
	OK Level = iota
	Warn
	Fail
)

func (l Level) String() string { return [...]string{"ok", "warn", "FAIL"}[l] }

// Finding is one line of the report.
type Finding struct {
	Level Level
	Name  string
	Text  string
}

// Env is everything the checks look at, so tests can supply their own.
type Env struct {
	// OwnPi is the version of the Pi creampi brings, when that is the one it runs on: the Pi on PATH does not matter then.
	OwnPi     string
	Getenv    func(string) string
	LookPath  func(string) (string, error)
	ReadFile  func(string) ([]byte, error)
	Stat      func(string) (os.FileInfo, error)
	EvalLinks func(string) (string, error)
	Home      string
	AgentDir  string
	Bridge    []byte // the extension compiled into this binary
	Version   string
	GOOS      string // "" behaves as Linux
}

// System is the real environment.
func System(bridge []byte, version string) Env {
	home, _ := os.UserHomeDir()
	agent := os.Getenv("PI_CODING_AGENT_DIR")
	if agent == "" {
		agent = filepath.Join(home, ".pi", "agent")
	}
	return Env{
		Getenv: os.Getenv, LookPath: lookPath, ReadFile: os.ReadFile, Stat: os.Stat,
		EvalLinks: filepath.EvalSymlinks, Home: home, AgentDir: agent, Bridge: bridge, Version: version,
		GOOS: runtime.GOOS,
	}
}

// Run performs every check.
func Run(e Env) []Finding {
	var out []Finding
	add := func(l Level, name, format string, a ...any) {
		out = append(out, Finding{l, name, fmt.Sprintf(format, a...)})
	}
	add(OK, "creampi", "%s", e.Version)

	// Pi
	piPath, err := e.LookPath("pi")
	if e.OwnPi != "" {
		add(OK, "pi", "%s, creampi's own", e.OwnPi)
	} else if err != nil {
		add(Fail, "pi", "not found on PATH: creampi needs Pi to run")
	} else {
		real := piPath
		if r, err := e.EvalLinks(piPath); err == nil {
			real = r
		}
		ver := piVersion(e, real)
		switch {
		case ver == "":
			add(Warn, "pi", "%s (version unknown)", piPath)
		case ver == TestedPi:
			add(OK, "pi", "%s (%s)", piPath, ver)
		case olderThan(ver, TestedPi):
			add(Warn, "pi", "%s is %s, older than the %s creampi was tested with: some features may not work", piPath, ver, TestedPi)
		default:
			add(OK, "pi", "%s (%s; creampi was tested with %s, newer versions normally work)", piPath, ver, TestedPi)
		}
	}

	// profile
	if st, err := e.Stat(e.AgentDir); err != nil || !st.IsDir() {
		add(Warn, "pi folder", "%s does not exist yet (Pi will create it)", e.AgentDir)
	} else {
		add(OK, "pi folder", "%s", e.AgentDir)
		if b, err := e.ReadFile(filepath.Join(e.AgentDir, "settings.json")); err != nil {
			add(Warn, "settings", "no settings.json")
		} else if !json.Valid(b) {
			add(Fail, "settings", "settings.json is not valid JSON")
		} else {
			add(OK, "settings", "settings.json reads fine")
			if bytes.Contains(b, []byte("pi-memory")) {
				add(OK, "pi-memory", "configured: quitting waits for its exit summary")
			}
		}
		claims := filepath.Join(e.AgentDir, "kendex", "pi-session-manager")
		if st, err := e.Stat(claims); err != nil || !st.IsDir() {
			add(Warn, "claims", "session manager records not found: creampi cannot warn when plain Pi has a session open")
		} else {
			add(OK, "claims", "session manager records found")
		}
	}

	// the extension
	installed := filepath.Join(e.Home, ".local", "share", "creampi", "creampi-bridge.ts")
	switch b, err := e.ReadFile(installed); {
	case err != nil:
		add(Warn, "extension", "not installed (run `creampi install`); creampi uses its built-in copy")
	case !bytes.Equal(b, e.Bridge):
		add(Warn, "extension", "%s differs from this build (run `creampi install`)", installed)
	default:
		add(OK, "extension", "%s matches this build", installed)
	}
	glyphs := "powerline"
	if b, err := e.ReadFile(filepath.Join(e.Home, ".config", "creampi", "config.json")); err == nil {
		if !json.Valid(b) {
			add(Fail, "config", "~/.config/creampi/config.json is not valid JSON")
		} else {
			var c struct {
				ModeLineGlyphs string `json:"modeLineGlyphs"`
			}
			if json.Unmarshal(b, &c) == nil && c.ModeLineGlyphs == "plain" {
				glyphs = "plain"
			}
		}
	}
	// a note, not a warning: creampi cannot see the font. Boxes mean the setting should be plain.
	if glyphs == "plain" {
		add(OK, "mode line", "plain glyphs: segments are separated by spaces")
	} else {
		add(OK, "mode line", "powerline glyphs need a patched (Nerd) font; if you see boxes at the bottom of the screen, set Mode line glyphs to plain in Settings > Appearance")
	}

	// terminal
	term := e.Getenv("TERM")
	switch {
	case term == "" || term == "dumb":
		add(Fail, "terminal", "TERM=%q: creampi needs a real terminal", term)
	case strings.Contains(e.Getenv("COLORTERM"), "truecolor") || strings.Contains(e.Getenv("COLORTERM"), "24bit"):
		add(OK, "terminal", "TERM=%s, truecolor", term)
	default:
		add(Warn, "terminal", "TERM=%s without COLORTERM=truecolor: gradients use 256 colours", term)
	}
	if e.Getenv("TMUX") != "" {
		add(passthrough(e), "tmux", "%s", passthroughText(e))
	}

	// helpers
	helpers := []struct{ name, why string }{
		{"wl-copy", "copy"}, {"wl-paste", "paste images"}, {"xclip", "copy/paste fallback"},
		{"notify-send", "desktop notification fallback"}, {"xdg-open", "open images"}, {"git", "branch and @ files"},
	}
	if e.GOOS == "darwin" {
		helpers = []struct{ name, why string }{
			{"pbcopy", "copy"}, {"osascript", "desktop notification fallback"}, {"open", "open images and links"},
			{"git", "branch and @ files"},
		}
	}
	for _, h := range helpers {
		if _, err := e.LookPath(h.name); err != nil {
			add(Warn, h.name, "not found (%s)", h.why)
		} else {
			add(OK, h.name, "found")
		}
	}
	return out
}

func lookPath(name string) (string, error) {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s not found", name)
}

// olderThan reports whether version a is below b, comparing the numbers of major.minor.patch.
// Anything it cannot read counts as not older, so an odd version string is never blamed.
func olderThan(a, b string) bool {
	pa, pb := versionParts(a), versionParts(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func versionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	fields := strings.Split(v, ".")
	out := make([]int, 3)
	for i := 0; i < 3 && i < len(fields); i++ {
		n := 0
		if fields[i] == "" {
			return nil
		}
		for _, r := range fields[i] {
			if r < '0' || r > '9' {
				return nil
			}
			n = n*10 + int(r-'0')
		}
		out[i] = n
	}
	return out
}

// PiVersion is the version of the Pi on PATH, read from its package.json: "" when Pi is not found or says none.
// No process is started.
func PiVersion(e Env) string {
	if e.OwnPi != "" {
		return e.OwnPi
	}
	p, err := e.LookPath("pi")
	if err != nil {
		return ""
	}
	if r, err := e.EvalLinks(p); err == nil {
		p = r
	}
	return piVersion(e, p)
}

// piVersion reads package.json next to the Pi binary (no process is started).
func piVersion(e Env, bin string) string {
	dir := filepath.Dir(bin)
	for i := 0; i < 3; i++ {
		if b, err := e.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			var p struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			}
			if json.Unmarshal(b, &p) == nil && p.Version != "" {
				return p.Version
			}
		}
		dir = filepath.Dir(dir)
	}
	return ""
}

// passthrough reads the user's tmux config for allow-passthrough.
func passthroughValue(e Env) string {
	for _, p := range []string{
		filepath.Join(e.Home, ".tmux.conf"), filepath.Join(e.Home, ".config", "tmux", "tmux.conf"),
	} {
		b, err := e.ReadFile(p)
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n") {
			f := strings.Fields(ln)
			for i, w := range f {
				if w == "allow-passthrough" && i+1 < len(f) {
					return f[i+1]
				}
			}
		}
	}
	return ""
}

func passthrough(e Env) Level {
	switch passthroughValue(e) {
	case "on", "all":
		return OK
	}
	return Warn
}

func passthroughText(e Env) string {
	switch v := passthroughValue(e); v {
	case "on", "all":
		return "allow-passthrough " + v + ": thumbnails and notifications can reach the terminal"
	case "":
		return "allow-passthrough not set in your tmux config: images show as markers, notifications use notify-send"
	default:
		return "allow-passthrough " + v + ": images show as markers, notifications use notify-send"
	}
}

// Worst is the most serious level found.
func Worst(fs []Finding) Level {
	w := OK
	for _, f := range fs {
		if f.Level > w {
			w = f.Level
		}
	}
	return w
}

// Format is the printable report.
func Format(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "%-5s %-11s %s\n", f.Level, f.Name, f.Text)
	}
	return b.String()
}
