// Package report builds the block of facts a bug report needs: versions, the system, the terminal, what doctor finds
// for the profile and which optional extensions it has, and, only when asked, the end of creampi's debug log. It
// starts no process and changes nothing, and it hides every secret value of the profile (by its name) and the home
// folder (as ~) in everything it prints.
package report

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
)

// LogLines is how much of the debug log --log adds.
const LogLines = 40

// Line is one finding as the report prints it: its level ("ok", "warn", "FAIL"), name and text.
type Line struct{ Level, Name, Text string }

// Input is everything the report is made from, so tests can supply their own.
type Input struct {
	Version   string
	Commit    string // the commit the build was made from, when known
	PiVersion string // "" when unknown
	GOOS      string // "" is runtime.GOOS
	GOARCH    string // "" is runtime.GOARCH
	Getenv    func(string) string
	Profile   string // the profile's name, "" when none was named
	AgentDir  string
	Findings  []Line // doctor's findings for the profile
	Optional  []Line // the optional extensions: found or not
	Log       []string
	WithLog   bool
	Home      string
	HomeAlso  []string            // other names of the home folder (where a link leads), shown as ~ too
	Scrub     func(string) string // hides secret values; nil hides none
}

// Build is the Markdown block.
func Build(in Input) string {
	env := in.Getenv
	if env == nil {
		env = func(string) string { return "" }
	}
	goos, arch := in.GOOS, in.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("<!-- creampi doctor --report -->")
	creampi := in.Version
	if in.Commit != "" {
		creampi += " (" + in.Commit + ")"
	}
	w("- creampi: %s", creampi)
	w("- Pi: %s", orUnknown(in.PiVersion))
	w("- OS: %s/%s", goos, arch)
	w("- Terminal: TERM=%s, TERM_PROGRAM=%s, COLORTERM=%s", orUnset(env("TERM")), orUnset(env("TERM_PROGRAM")), orUnset(env("COLORTERM")))
	if env("TMUX") != "" {
		w("- tmux: %s", tmuxVersion(env))
	}
	profile := in.Profile
	if profile == "" {
		profile = "(not named)"
	}
	w("- Profile: %s", profile)
	w("")
	w("**Findings for this profile**")
	w("```")
	for _, f := range in.Findings {
		w("%-5s %-11s %s", f.Level, f.Name, f.Text)
	}
	w("```")
	if len(in.Optional) > 0 {
		w("")
		w("**Optional extensions**")
		w("```")
		for _, f := range in.Optional {
			w("%-11s %s", f.Name, f.Text)
		}
		w("```")
	}
	if in.WithLog {
		w("")
		w("**creampi's debug log (the last %d lines)**", LogLines)
		w("```")
		lines := in.Log
		if len(lines) > LogLines {
			lines = lines[len(lines)-LogLines:]
		}
		for _, ln := range lines {
			w("%s", ln)
		}
		if len(lines) == 0 {
			w("(empty)")
		}
		w("```")
	}
	return clean(b.String(), in)
}

// clean hides what must not leave: secret values by name, then the home folder as ~.
func clean(s string, in Input) string {
	if in.Scrub != nil {
		s = in.Scrub(s)
	}
	for _, h := range in.homes() {
		s = strings.ReplaceAll(s, h+"/", "~/")
		s = strings.ReplaceAll(s, h, "~")
	}
	return s
}

// homes are the folders shown as ~: the home folder as given and, when it is a link, where it really is (a path Pi or a
// tool resolved shows the second). The longest goes first, so a path under it is changed whole.
func (in Input) homes() []string {
	var out []string
	for _, h := range append([]string{in.Home}, in.HomeAlso...) {
		if h = strings.TrimRight(h, "/"); h != "" && h != "/" && !contains(out, h) {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func orUnset(s string) string {
	if s == "" {
		return "(not set)"
	}
	return s
}

// tmuxVersion is tmux's version as tmux reports it in TERM_PROGRAM_VERSION inside its panes, else "unknown": nothing is run
// to ask tmux.
func tmuxVersion(env func(string) string) string {
	if env("TERM_PROGRAM") == "tmux" && env("TERM_PROGRAM_VERSION") != "" {
		return env("TERM_PROGRAM_VERSION")
	}
	return "unknown"
}
