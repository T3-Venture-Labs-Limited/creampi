package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// optionalFindings tells which optional extensions the profile has. A missing one is never a
// problem: it is a feature creampi will not show, and the line says how to get it.
func optionalFindings(agentDir, profileArg string, lookPath func(string) (string, error)) []doctor.Finding {
	cwd, _ := os.Getwd()
	var out []doctor.Finding
	for _, s := range addons.Inspect(settings.Load(agentDir, cwd), lookPath) {
		a := s.Addon
		switch {
		case s.Present:
			text := "found"
			if s.Version != "" {
				text += " (" + s.Version + ")"
			}
			out = append(out, doctor.Finding{Level: doctor.OK, Name: a.ID, Text: text + ": " + a.Title})
		case a.Kind == addons.KindProgram:
			out = append(out, doctor.Finding{Level: doctor.OK, Name: a.ID, Text: "optional, not found: " + a.Without + ". Install: " + a.HowTo})
		case s.Configured:
			out = append(out, doctor.Finding{Level: doctor.OK, Name: a.ID, Text: "optional, listed in settings but not installed: " + a.Without + ". Try: pi update --extensions"})
		default:
			out = append(out, doctor.Finding{Level: doctor.OK, Name: a.ID, Text: "optional, not installed: " + a.Without + ". Add it: creampi extensions install " + a.ID + profileArg})
		}
	}
	return out
}

// profileArg is what to add to a `creampi extensions install` hint so it targets the profile that
// was just checked: --profile NAME, or nothing when this shell is already in that profile
// (PI_CODING_AGENT_DIR is set and no profile was named).
func profileArg(name, home, agentDir string, shellInProfile bool) string {
	if name != "" {
		return " --profile " + name
	}
	if shellInProfile {
		return ""
	}
	if filepath.Clean(agentDir) == filepath.Join(home, ".pi", "agent") {
		return " --profile default"
	}
	return ""
}

// replacedUIFindings names the installed extensions whose user interface creampi replaces:
// each one's own commands, statuses or widgets are hidden under creampi unless config
// extensions.keepUI keeps them.
func replacedUIFindings(agentDir string, keep []string) []doctor.Finding {
	m := pi.NewMatcher()
	m.Keep(keep)
	var replaced, kept []string
	seen := map[string]bool{}
	for _, e := range pi.ListExtensions(agentDir) {
		if e.Row == nil || e.Disabled || seen[e.Row.Name] {
			continue
		}
		seen[e.Row.Name] = true
		if m.Kept(e.Row) {
			kept = append(kept, e.Row.Name)
		} else {
			replaced = append(replaced, e.Row.Name)
		}
	}
	var out []doctor.Finding
	if len(replaced) > 0 {
		out = append(out, doctor.Finding{Level: doctor.OK, Name: "replaced UI",
			Text: strings.Join(replaced, ", ") + ": creampi shows its own instead; keep theirs with \"extensions\": {\"keepUI\": [...]} in config.json"})
	}
	if len(kept) > 0 {
		out = append(out, doctor.Finding{Level: doctor.OK, Name: "kept UI", Text: strings.Join(kept, ", ") + ": shown as the extension draws it (extensions.keepUI)"})
	}
	return out
}
