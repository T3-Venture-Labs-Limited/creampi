package main

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/guide"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/report"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// commit is the commit this binary was built from, read from the build information Go records in a git checkout.
func commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 7 {
			return s.Value[:7]
		}
	}
	return ""
}

// buildReport is `creampi doctor --report`: the block of facts a bug report needs. It starts no program; the secrets of the
// profile are hidden by name and the home folder as ~ (see internal/report).
func buildReport(sys doctor.Env, profileName string, findings, optional []doctor.Finding, withLog bool) string {
	line := func(fs []doctor.Finding) []report.Line {
		var out []report.Line
		for _, f := range fs {
			out = append(out, report.Line{Level: f.Level.String(), Name: f.Name, Text: f.Text})
		}
		return out
	}
	var plain []doctor.Finding
	skip := map[string]bool{}
	for _, f := range optional {
		skip[f.Name+"\x00"+f.Text] = true
	}
	for _, f := range findings {
		if !skip[f.Name+"\x00"+f.Text] {
			plain = append(plain, f)
		}
	}
	state := stateDir()
	vault := secrets.NewVault(secretsPath(state, profileName, sys.AgentDir, sys.Home))
	in := report.Input{
		Version: version, Commit: commit(), PiVersion: doctor.PiVersion(sys), Getenv: os.Getenv,
		Profile: profileName, AgentDir: sys.AgentDir, Findings: line(plain), Optional: line(optional), WithLog: withLog,
		Home: sys.Home, HomeAlso: resolved(sys.Home), Scrub: vault.ScrubReport,
	}
	if withLog {
		in.Log = tailLines(filepath.Join(state, "debug.log"), report.LogLines)
	}
	return report.Build(in)
}

// tailLines are the last n lines of a file; none when it cannot be read.
func tailLines(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var ring []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		ring = append(ring, strings.TrimRight(sc.Text(), "\r"))
		if len(ring) > n {
			ring = ring[1:]
		}
	}
	return ring
}

// guideEnv is what Pi's environment gets for the creampi skill and the prompt section that name it: the skill is written
// for this build at each start, and its folder is handed to the companion, which reads it at load and removes the
// variable so tools and children never see it. Nothing when the switch is off or the skill could not be written (said
// once in the debug log: the session then has no skill).
func guideEnv(home string, cfg config.File, dlog *debuglog.Log) []string {
	if !cfg.AgentGuideOn() {
		return nil
	}
	dir, err := guide.Write(guide.DataDir(home), guide.Facts{Version: version, Commit: commit(), Tracker: tracker, Addons: addons.Catalog()})
	if err != nil {
		dlog.Printf("the creampi skill was not written: %v", err)
		return nil
	}
	return []string{"CREAMPI_SKILL_DIR=" + dir}
}

// tracker is the issue tracker (owner/repo) the skill names: the official repository unless a build sets another one
// (-ldflags "-X main.tracker=owner/repo").
var tracker = ""

// resolved is where a link leads, when the folder is one: the other name its paths may carry.
func resolved(dir string) []string {
	if r, err := filepath.EvalSymlinks(dir); err == nil && r != dir {
		return []string{r}
	}
	return nil
}
