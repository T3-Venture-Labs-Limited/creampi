// Package health says what is broken or wasteful in the Pi profile creampi is running, and how to fix each thing.
// Every check only reads what is already on this machine or already known to the session: none makes a network
// request, starts a process, changes a file or calls a model. The functions here take plain data, so the app
// decides what to read and the checks can be tested without it.
package health

import (
	"fmt"
	"sort"
	"strings"
)

// State is how serious a finding is. The zero value is OK.
type State int

const (
	OK State = iota
	Attention
	Broken
)

func (s State) String() string { return [...]string{"ok", "attention", "broken"}[s] }

// Go says where Enter on a finding leads.
type Go struct {
	Kind string // "settings" (Arg is a tab: skills, packages, mcp, tools, memory), "window" (Arg is context or problems), "copy" (Arg is the text), or ""
	Arg  string
}

// Finding is one thing found: what, why it matters and how to fix it.
type Finding struct {
	ID    string
	Area  string
	State State
	Found string
	Why   string
	Fix   string
	Go    Go
}

// Areas are the groups of findings, in the order the window shows them when none is worse than another.
var Areas = []string{"Profile", "Extensions", "Skills", "MCP servers", "Tools", "Context"}

// Worst is the worst state among findings, and how many findings there are.
func Worst(fs []Finding) (State, int) {
	w := OK
	for _, f := range fs {
		if f.State > w {
			w = f.State
		}
	}
	return w, len(fs)
}

// Sort puts the worst findings first, then by area, then by what was found.
func Sort(fs []Finding) {
	rank := map[string]int{}
	for i, a := range Areas {
		rank[a] = i
	}
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.State != b.State {
			return a.State > b.State
		}
		if rank[a.Area] != rank[b.Area] {
			return rank[a.Area] < rank[b.Area]
		}
		return a.Found < b.Found
	})
}

func firstLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			return t
		}
	}
	return ""
}

// headline is what a notice is about: its first line, and when that line only introduces the rest ("MCP servers need
// attention:") the line after it.
func headline(s string) string {
	var lines []string
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			lines = append(lines, t)
		}
		if len(lines) == 2 {
			break
		}
	}
	switch {
	case len(lines) == 0:
		return ""
	case len(lines) == 2 && strings.HasSuffix(lines[0], ":"):
		return lines[0] + " " + lines[1]
	}
	return lines[0]
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// ---- the profile (what creampi doctor finds) ----

// DoctorFinding is one line of `creampi doctor`: its level (0 ok, 1 warning, 2 failure), name and text.
type DoctorFinding struct {
	Level int
	Name  string
	Text  string
}

// FromDoctor keeps what matters for a profile: Pi missing or too old, unreadable settings, and an installed companion
// extension that does not match this build. The helpers, the terminal and the like are about the machine, not the
// profile, and `creampi doctor` keeps reporting them.
func FromDoctor(fs []DoctorFinding) []Finding {
	var out []Finding
	for _, f := range fs {
		if f.Level == 0 {
			continue
		}
		st := Attention
		if f.Level >= 2 {
			st = Broken
		}
		switch {
		case f.Name == "pi":
			out = append(out, Finding{ID: "doctor.pi", Area: "Profile", State: st, Found: f.Text,
				Why: "creampi needs Pi, and features differ between versions", Fix: "install or update Pi (`/update pi` when it runs)"})
		case f.Name == "settings":
			out = append(out, Finding{ID: "doctor.settings", Area: "Profile", State: st, Found: "settings.json: " + f.Text,
				Why: "a settings file that does not parse is ignored by Pi, and creampi cannot change it", Fix: "fix the JSON by hand, then reload", Go: Go{"settings", "session"}})
		case f.Name == "extension" && strings.Contains(f.Text, "differs from this build"):
			out = append(out, Finding{ID: "doctor.extension", Area: "Profile", State: st, Found: "the installed companion extension is not this build's",
				Why: "creampi's features that need the extension may behave as an older version", Fix: "run `creampi install`", Go: Go{"copy", "creampi install"}})
		case f.Name == "config":
			out = append(out, Finding{ID: "doctor.config", Area: "Profile", State: st, Found: f.Text,
				Why: "creampi cannot read its own settings, so it uses the defaults", Fix: "fix the JSON in creampi's config file"})
		}
	}
	return out
}

// ---- what extensions said when Pi started ----

// Notice is something an extension told creampi: its level (info, warning or error) and its text.
type Notice struct{ Level, Text string }

// known notices are written by extensions at a level that understates them: the finding, and the command that fixes it.
var knownNotices = []struct {
	has, found, why string
}{
	{"requires qmd", "pi-memory needs qmd for its search", "memory_search does not work until it is installed; the memory files are still read and written"},
}

// installCommand is the first indented command line of a notice that says how to install something.
func installCommand(text string) string {
	for _, ln := range strings.Split(text, "\n") {
		t := strings.TrimSpace(ln)
		if i := strings.Index(t, "#"); i > 0 { // a trailing comment
			t = strings.TrimSpace(t[:i])
		}
		for _, p := range []string{"npm install", "npm i ", "bun install", "pnpm add", "pnpm install", "pip install", "brew install", "cargo install", "go install"} {
			if strings.HasPrefix(t, p) {
				return t
			}
		}
	}
	return ""
}

// FromNotices turns what extensions reported at start into findings: every warning and error, and the known notices
// that arrive as information although they are a problem.
func FromNotices(ns []Notice) []Finding {
	var out []Finding
	seen := map[string]bool{}
	for _, n := range ns {
		text := strings.TrimSpace(n.Text)
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		var f *Finding
		for _, k := range knownNotices {
			if strings.Contains(text, k.has) {
				f = &Finding{ID: "notice." + k.has, Area: "Extensions", State: Attention, Found: k.found, Why: k.why, Fix: text}
			}
		}
		if f == nil {
			switch n.Level {
			case "warning":
				f = &Finding{ID: "notice", Area: "Extensions", State: Attention, Found: headline(text), Why: "an extension reported this when Pi started", Fix: "see the extension's own notes: " + text}
			case "error":
				f = &Finding{ID: "notice", Area: "Extensions", State: Broken, Found: headline(text), Why: "an extension reported this when Pi started", Fix: "see the extension's own notes: " + text}
			}
		}
		if f == nil {
			continue
		}
		if cmd := installCommand(text); cmd != "" {
			f.Go = Go{"copy", cmd}
		} else {
			f.Go = Go{"settings", "packages"}
		}
		out = append(out, *f)
	}
	return out
}

// FromExtensionErrors turns the extensions that failed to load into findings.
func FromExtensionErrors(failed map[string]string) []Finding {
	var names []string
	for n := range failed {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Finding
	for _, n := range names {
		why := firstLine(failed[n])
		out = append(out, Finding{ID: "ext." + n, Area: "Extensions", State: Broken, Found: n + " failed to load",
			Why: "its tools and commands are not there", Fix: ifEmpty(why, "see the extension's error") + ": fix or remove it", Go: Go{"settings", "packages"}})
	}
	return out
}

func ifEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---- skills ----

// Skill is a skill as the checks need it.
type Skill struct {
	Name, File, Description string
	Collision               string // the file of the earlier skill with the same name, which Pi keeps
	Enabled                 bool   // the settings switch it on
	KnownLoaded, Loaded     bool   // what Pi reports, when it does
	Origin                  string
}

// MaxDescription is the longest description Pi accepts for a skill.
const MaxDescription = 1024

// FromSkills finds skills whose names collide, that the settings switch on but Pi did not load, and whose description
// is missing or longer than Pi allows.
func FromSkills(list []Skill) []Finding {
	var out []Finding
	for _, s := range list {
		switch {
		case s.Collision != "":
			out = append(out, Finding{ID: "skill.collision." + s.Name, Area: "Skills", State: Attention,
				Found: fmt.Sprintf("two skills are named %s", s.Name), Why: "Pi keeps the first one and ignores the other",
				Fix: fmt.Sprintf("Pi loaded %s and skipped %s: turn one off or rename it", s.Collision, s.File), Go: Go{"settings", "skills"}})
		case s.Enabled && s.KnownLoaded && !s.Loaded:
			out = append(out, Finding{ID: "skill.notloaded." + s.Name, Area: "Skills", State: Attention,
				Found: fmt.Sprintf("%s is on in the settings but Pi did not load it", s.Name), Why: "the agent cannot use it",
				Fix: "Apply (or /reload) after a change, or check the skill file for errors: " + s.File, Go: Go{"settings", "skills"}})
		}
		if strings.TrimSpace(s.Description) == "" {
			out = append(out, Finding{ID: "skill.nodesc." + s.Name, Area: "Skills", State: Attention,
				Found: fmt.Sprintf("%s has no description", s.Name), Why: "Pi decides when to use a skill from its description, so it will not be used",
				Fix: "add a description to the skill's frontmatter: " + s.File, Go: Go{"settings", "skills"}})
		} else if n := len([]rune(s.Description)); n > MaxDescription {
			out = append(out, Finding{ID: "skill.longdesc." + s.Name, Area: "Skills", State: Attention,
				Found: fmt.Sprintf("%s has a description of %d characters", s.Name, n), Why: fmt.Sprintf("Pi allows %d; a longer one may be cut or refused", MaxDescription),
				Fix: "shorten it in the skill's frontmatter: " + s.File, Go: Go{"settings", "skills"}})
		}
	}
	return out
}

// ---- MCP servers ----

// MCPServer is a configured MCP server as the checks need it.
type MCPServer struct {
	Name        string
	Enabled     bool
	Invalid     string
	Tools       int    // tools of it that are connected, when the tool inventory is known
	ToolsKnown  bool   // whether Tools was counted
	CheckState  string // what the user's own "check connections" found: "", "ok", or a failure
	CheckDetail string
}

// FromMCP finds servers that are configured and switched on but not connected.
func FromMCP(list []MCPServer) []Finding {
	var out []Finding
	for _, s := range list {
		switch {
		case s.Invalid != "":
			out = append(out, Finding{ID: "mcp.invalid." + s.Name, Area: "MCP servers", State: Broken, Found: fmt.Sprintf("%s is not configured correctly: %s", s.Name, s.Invalid),
				Why: "Pi cannot start it", Fix: "correct its entry in mcp.json", Go: Go{"settings", "mcp"}})
		case !s.Enabled:
		case s.CheckState != "" && s.CheckState != "ok" && s.CheckState != "connected":
			out = append(out, Finding{ID: "mcp.down." + s.Name, Area: "MCP servers", State: Broken, Found: fmt.Sprintf("%s did not connect: %s", s.Name, ifEmpty(firstLine(s.CheckDetail), s.CheckState)),
				Why: "its tools are not available to the agent", Fix: "check the server's command or address, or its sign-in", Go: Go{"settings", "mcp"}})
		case s.ToolsKnown && s.Tools == 0:
			out = append(out, Finding{ID: "mcp.notools." + s.Name, Area: "MCP servers", State: Attention, Found: fmt.Sprintf("%s is on but none of its tools are connected", s.Name),
				Why: "it may have failed to start, or it is not signed in", Fix: "press c on it in the MCP tab to check the connection", Go: Go{"settings", "mcp"}})
		}
	}
	return out
}

// ---- tools that keep failing ----

// ToolStat counts a tool's calls in this session.
type ToolStat struct {
	Name      string
	OK, Fail  int
	LastError string
}

// FromTools finds tools that failed three times or more and more often than they succeeded.
func FromTools(stats []ToolStat) []Finding {
	var out []Finding
	for _, t := range stats {
		if t.Fail < 3 || t.Fail <= t.OK {
			continue
		}
		total := t.OK + t.Fail
		found := fmt.Sprintf("%s failed %d of %d", t.Name, t.Fail, total)
		if e := firstLine(t.LastError); e != "" {
			found += ": " + e
		}
		out = append(out, Finding{ID: "tool." + t.Name, Area: "Tools", State: Attention, Found: found,
			Why: "the agent keeps trying something that does not work, which costs turns", Fix: "fix what the error says, or turn the tool off", Go: Go{"settings", "tools"}})
	}
	return out
}

// ---- the fixed context ----

// FixedContextShare is the share of the context window the fixed parts take: the system prompt (which holds the
// skills list, the context files and the memory) and the tool declarations. Both are in characters; four make a token.
// It is 0 when the window is not known.
func FixedContextShare(systemChars, toolChars, window int) float64 {
	if window <= 0 {
		return 0
	}
	return float64((systemChars+toolChars)/4) / float64(window)
}

// FixedContextThreshold is the share from which the fixed context is worth a look. It is a first guess, to be tuned on
// real profiles.
const FixedContextThreshold = 0.30

// FromContext finds a fixed context that takes a large share of the window. Without the sizes it finds nothing.
func FromContext(systemChars, toolChars, window int) []Finding {
	share := FixedContextShare(systemChars, toolChars, window)
	if share < FixedContextThreshold {
		return nil
	}
	return []Finding{{ID: "context.fixed", Area: "Context", State: Attention,
		Found: fmt.Sprintf("the fixed context takes %.0f%% of the window (about %dk of %dk tokens)", share*100, (systemChars+toolChars)/4/1000, window/1000),
		Why:   "it is sent with every request, so it leaves less room for the conversation and costs on each turn",
		Fix:   "turn off skills and tools this profile does not need: /context lists the largest", Go: Go{"window", "context"}}}
}

// ---- tracing ----

// TracingStatusKey is the key the Langfuse Pi plugin (@langfuse/pi-observability-plugin 0.1.2) sets its status under.
const TracingStatusKey = "langfuse"

// FromTracing reads the plugin's status line: "langfuse: off (no keys)" when tracing is off (no keys, or the kill switch),
// "langfuse ✓" and "langfuse ✓ (trace sent)" when it is on. An empty status (the plugin is not loaded, or has said nothing yet) is
// not a finding.
func FromTracing(status string) []Finding {
	if !strings.HasPrefix(strings.TrimSpace(status), "langfuse: off") {
		return nil
	}
	return []Finding{{ID: "tracing.off", Area: "Extensions", State: Attention,
		Found: "tracing is installed but switched off: " + strings.TrimSpace(status),
		Why:   "the turns are not sent to Langfuse, so there is nothing to review or to annotate with ga",
		Fix:   "set LANGFUSE_PUBLIC_KEY and LANGFUSE_SECRET_KEY (and LANGFUSE_BASE_URL) in the profile's secrets, or put publicKey, secretKey and baseUrl in langfuse.json in the profile's agent folder; /reload applies it",
		Go:    Go{"window", "secrets"}}}
}

// ---- packages and subagent children ----

// LocalSource reports whether a package source is a folder on this machine rather than an npm, git or web source.
func LocalSource(source string) bool {
	for _, pre := range []string{"npm:", "git:", "git+", "http://", "https://", "ssh://", "git@"} {
		if strings.HasPrefix(source, pre) {
			return false
		}
	}
	return strings.TrimSpace(source) != ""
}

// PackageEntry is one package of the settings: its source as written and the folder it resolves to.
type PackageEntry struct {
	Source string
	Dir    string
	Exists bool // the folder is there
}

// FromPackages finds packages given as a local path whose folder does not exist: Pi skips them without a word.
func FromPackages(list []PackageEntry) []Finding {
	var out []Finding
	for _, p := range list {
		if !LocalSource(p.Source) || p.Exists {
			continue
		}
		out = append(out, Finding{ID: "pkg.missing." + p.Source, Area: "Profile", State: Broken,
			Found: "package " + p.Source + " points to a folder that does not exist (" + p.Dir + ")",
			Why:   "Pi skips it, so its tools, commands and skills are not there",
			Fix:   "correct the path, or remove the entry", Go: Go{"settings", "packages"}})
	}
	return out
}

// ChildPkg is an installed package the parent session loads.
type ChildPkg struct {
	Name   string // package.json name, else the folder name
	Source string
	Dir    string
}

// loginLike is a package whose name says it provides a login.
func loginLike(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "auth") || strings.Contains(n, "login")
}

// FromChildExtensions finds a login package the parent loads that subagent children, given their own extension list,
// will not load: the children then reach the provider without it and can be refused. Nothing when there is no list.
func FromChildExtensions(parent []ChildPkg, children []string, listed bool) []Finding {
	if !listed {
		return nil
	}
	covered := func(p ChildPkg) bool {
		dir := strings.TrimSuffix(p.Dir, "/")
		for _, c := range children {
			c = strings.TrimSpace(c)
			if c == p.Source || (dir != "" && (c == dir || strings.HasPrefix(c, dir+"/"))) {
				return true
			}
		}
		return false
	}
	var out []Finding
	for _, p := range parent {
		if !loginLike(p.Name) || covered(p) {
			continue
		}
		out = append(out, Finding{ID: "subagents.login." + p.Name, Area: "Extensions", State: Attention,
			Found: "subagent children will not load " + p.Name + ", which the main session uses for its login",
			Why:   "subagents.defaultExtensions sets the children's extensions, and it leaves this one out: a child can be refused by the provider (for example a client version that is too old)",
			Fix:   "add the package's extension file to subagents.defaultExtensions (an agent with its own extensions list is not checked)",
			Go:    Go{"settings", "packages"}})
	}
	return out
}

// TracingInfo is the information line for a profile without the tracing package: not a finding.
func TracingInfo(installed bool) []string {
	if installed {
		return nil
	}
	return []string{"tracing is not installed: turns are not sent to Langfuse (creampi extensions install langfuse adds it)"}
}

// ---- updates, as information ----

// Info says what the window shows besides findings: updates that exist. They are not findings.
func Info(packageUpdates int, newerPi string) []string {
	var out []string
	if packageUpdates > 0 {
		out = append(out, plural(packageUpdates, "extension update")+" available: /update installs them")
	}
	if newerPi != "" {
		out = append(out, "Pi "+newerPi+" is available: /update pi")
	}
	return out
}
