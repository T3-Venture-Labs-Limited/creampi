// Package addons knows which optional Pi packages and programs add features to creampi, tells
// whether a Pi profile has them, and installs the missing Pi packages into one profile safely.
//
// creampi works with none of them. Each one switches on a window, a panel or a section that
// would otherwise have nothing to show. Installing goes through Pi's own `pi install`, into one
// profile only, and is checked afterwards: if anything in that profile's settings other than the
// packages list had to change, the settings are put back as they were.
package addons

import (
	"fmt"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Kind says how an add-on is installed.
type Kind string

const (
	// KindPackage is a Pi package, installed into a profile with `pi install`.
	KindPackage Kind = "package"
	// KindProgram is a program on PATH. creampi names it but never installs it.
	KindProgram Kind = "program"
)

// Addon is one optional thing that adds features to creampi.
type Addon struct {
	ID      string // short name used on the command line
	Kind    Kind
	Title   string // what it is for, in a few words
	Gives   string // what creampi does with it
	Without string // what creampi does without it

	Package string // KindPackage: the npm package name
	Version string // KindPackage: the version creampi is known to work with

	Program string // KindProgram: the command looked up on PATH
	HowTo   string // KindProgram: how to install it
}

// Catalog lists every add-on. The versions are the ones creampi's author runs every day.
func Catalog() []Addon {
	return []Addon{
		{
			ID: "subagents", Kind: KindPackage, Package: "pi-subagents", Version: "0.73.1",
			Title:   "Subagent fleet",
			Gives:   "the fleet window (ctrl+f), live subagent cards in the chat, the pinned block of running children and the agents window (/agents)",
			Without: "a subagent call is one plain tool row",
		},
		{
			ID: "lens", Kind: KindPackage, Package: "pi-lens", Version: "4.4.8",
			Title:   "Diagnostics",
			Gives:   "the sidebar's Diagnostics section and the lens reports window",
			Without: "no diagnostics section",
		},
		{
			ID: "memory", Kind: KindPackage, Package: "pi-memory", Version: "0.4.2",
			Title:   "Memory",
			Gives:   "the Memory window (long-term memory, scratchpad and daily logs, read-only) and a wait for the exit summary when you quit",
			Without: "no Memory window",
		},
		{
			ID: "sessions", Kind: KindPackage, Package: "@vanillagreen/pi-session-manager", Version: "2.0.4",
			Title:   "Live-session guard",
			Gives:   "a warning when plain Pi, outside creampi, already has a session open",
			Without: "creampi cannot see a session that plain Pi has open",
		},
		{
			ID: "langfuse", Kind: KindPackage, Package: "@langfuse/pi-observability-plugin", Version: "0.1.2",
			Title:   "Tracing",
			Gives:   "a Langfuse trace for every turn, which creampi can score, comment on and queue from the chat (ga, /annotate)",
			Without: "turns are not traced, so there is nothing to annotate",
		},
		{
			ID: "openspec", Kind: KindProgram, Program: "openspec", HowTo: "npm install -g @fission-ai/openspec",
			Title:   "OpenSpec",
			Gives:   "the OpenSpec window, the block above the prompt and the sidebar section for spec-driven changes",
			Without: "no OpenSpec panel",
		},
	}
}

// Find looks an add-on up by its ID or its package name, ignoring case.
func Find(name string) (Addon, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, a := range Catalog() {
		if strings.ToLower(a.ID) == want || (a.Package != "" && strings.ToLower(a.Package) == want) ||
			(a.Program != "" && strings.ToLower(a.Program) == want) {
			return a, true
		}
	}
	return Addon{}, false
}

// IDs lists the add-on IDs for a message.
func IDs() string {
	var ids []string
	for _, a := range Catalog() {
		ids = append(ids, a.ID)
	}
	return strings.Join(ids, ", ")
}

// Source is the string given to `pi install` for a package: pinned to the known-good version
// unless latest is set.
func (a Addon) Source(latest bool) string {
	if latest || a.Version == "" {
		return "npm:" + a.Package
	}
	return "npm:" + a.Package + "@" + a.Version
}

// State is what one profile (and the program search path) has of an add-on.
type State struct {
	Addon      Addon
	Present    bool   // usable now
	Configured bool   // a package listed in settings that is not installed on disk
	Where      string // "profile", "project" or "profile+project"; "" for a program
	Source     string // the settings entry or the program's path
	Version    string
}

// Inspect reports every add-on for the profile whose settings are set. lookPath finds programs.
func Inspect(set *settings.Set, lookPath func(string) (string, error)) []State {
	pkgs := packages.List(set)
	var out []State
	for _, a := range Catalog() {
		st := State{Addon: a}
		switch a.Kind {
		case KindProgram:
			if p, err := lookPath(a.Program); err == nil {
				st.Present, st.Source = true, p
			}
		default:
			for _, p := range pkgs {
				if !matches(a, p) {
					continue
				}
				st.Source, st.Version = p.Source, p.Version
				switch {
				case p.InUser && p.InProject:
					st.Where = "profile+project"
				case p.InProject:
					st.Where = "project"
				default:
					st.Where = "profile"
				}
				if p.Installed {
					st.Present = true
				} else {
					st.Configured = true
				}
				break
			}
		}
		out = append(out, st)
	}
	return out
}

func matches(a Addon, p packages.Pkg) bool {
	return p.Identity == "npm:"+a.Package || (p.Name != "" && p.Name == a.Package)
}

// Step is one thing the plan would do, or why it would do nothing.
type Step struct {
	Addon  Addon
	Source string // the argument for `pi install`; empty when Skip is set
	Skip   string // why nothing is done for this add-on
}

// Plan decides what installing the named add-ons would do for the profile. An unknown name is an
// error; an add-on that is already there, or is a program, is a skipped step.
func Plan(states []State, names []string, latest bool) ([]Step, error) {
	byID := map[string]State{}
	for _, s := range states {
		byID[s.Addon.ID] = s
	}
	var out []Step
	seen := map[string]bool{}
	for _, n := range names {
		a, ok := Find(n)
		if !ok {
			return nil, fmt.Errorf("no optional extension %q; choose from: %s", n, IDs())
		}
		if seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		st := byID[a.ID]
		switch {
		case a.Kind == KindProgram:
			out = append(out, Step{Addon: a, Skip: "a program, not a Pi package; install it yourself with: " + a.HowTo})
		case st.Present:
			out = append(out, Step{Addon: a, Skip: "already installed (" + st.Source + ")"})
		case st.Configured:
			out = append(out, Step{Addon: a, Skip: "already listed in settings (" + st.Source + ") but not installed; run `pi update --extensions` for this profile, or remove the entry"})
		default:
			out = append(out, Step{Addon: a, Source: a.Source(latest)})
		}
	}
	return out, nil
}

// Todo is the steps that would actually install something.
func Todo(steps []Step) []Step {
	var out []Step
	for _, s := range steps {
		if s.Skip == "" {
			out = append(out, s)
		}
	}
	return out
}
