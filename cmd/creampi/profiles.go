package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
)

// startRequest is everything that decides which profile creampi runs under.
type startRequest struct {
	Flag        string   // --profile
	Here        bool     // --here
	Environ     []string // the environment creampi was started with
	Home        string
	StateDir    string
	Interactive bool // input and output are terminals
	Config      config.File
	// Pick shows the list and returns the choice; ok is false when the user cancelled.
	Pick func(list []profile.Profile, last string) (chosen profile.Profile, ok bool, err error)
}

// startChoice is the profile to run, the folder to start in ("" = the current one) and
// anything to tell the user once the screen is up.
type startChoice struct {
	Profile profile.Profile
	Dir     string
	Notices []string
	// Cancelled is true when the user left the list without choosing.
	Cancelled bool
	// Found are the usable profiles discovery found when creampi started (none when it did not run: a profile
	// chosen by PI_CODING_AGENT_DIR is not probed). They are only read from here on: nothing runs a launcher again.
	Found []profile.Profile
}

func environGet(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func discover(r startRequest) []profile.Profile {
	return profile.Discover(profile.Options{Home: r.Home, Environ: r.Environ, Config: r.Config.Profiles})
}

// chooseProfile applies the order of authority (design D5): --profile, then
// PI_CODING_AGENT_DIR in the environment (the profile is already chosen: nothing is
// probed), then the list when it can be answered, else the default profile.
func chooseProfile(r startRequest) (startChoice, error) {
	var out startChoice
	finish := func(p profile.Profile) (startChoice, error) {
		out.Profile = p
		dir, note := p.StartDir(r.Here, r.Environ)
		out.Dir = dir
		if note != "" {
			out.Notices = append(out.Notices, note)
		}
		return out, nil
	}
	switch {
	case r.Flag != "":
		list := discover(r)
		out.Found = usableProfiles(list)
		p, err := profile.Find(list, r.Flag)
		if err != nil {
			return out, err
		}
		if p.Unavailable != "" {
			return out, fmt.Errorf("profile %s cannot be started: %s", p.Name, p.Unavailable)
		}
		return finish(p)
	case environGet(r.Environ, "PI_CODING_AGENT_DIR") != "":
		dir := environGet(r.Environ, "PI_CODING_AGENT_DIR")
		return finish(profile.Profile{Name: filepath.Base(dir), AgentDir: dir, Source: "env"})
	}
	list := discover(r)
	usable := usableProfiles(list)
	out.Found = usable
	switch {
	case len(usable) == 0:
		def := filepath.Join(r.Home, ".pi", "agent")
		return finish(profile.Profile{Name: "default", AgentDir: def, Source: "default"})
	case len(usable) == 1 || !r.Interactive || r.Pick == nil:
		return finish(usable[0])
	}
	chosen, ok, err := r.Pick(usable, profile.LastUsed(r.StateDir))
	if err != nil {
		return out, err
	}
	if !ok {
		out.Cancelled = true
		return out, nil
	}
	return finish(chosen)
}

// usableProfiles are the profiles that can be started.
func usableProfiles(list []profile.Profile) []profile.Profile {
	var out []profile.Profile
	for _, p := range list {
		if p.Unavailable == "" {
			out = append(out, p)
		}
	}
	return out
}

// applyProfile makes the process run as the profile: its variables, then the folder.
func applyProfile(c startChoice) error {
	for _, kv := range c.Profile.Environ(nil) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	if c.Dir != "" {
		return os.Chdir(c.Dir)
	}
	return nil
}

// printProfiles is `creampi profiles`.
func printProfiles(w io.Writer, list []profile.Profile, home string) {
	if len(list) == 0 {
		fmt.Fprintln(w, "no Pi profiles found")
		return
	}
	for _, p := range list {
		fmt.Fprintf(w, "%s\n", p.Name)
		if p.Unavailable != "" {
			fmt.Fprintf(w, "  unavailable   %s\n", p.Unavailable)
		} else {
			fmt.Fprintf(w, "  agent folder  %s\n", profile.Short(p.AgentDir, home))
			if p.Dir != "" {
				fmt.Fprintf(w, "  starts in     %s\n", profile.Short(p.Dir, home))
			}
		}
		src := p.Source
		if p.Launcher != "" {
			src += " " + profile.Short(p.Launcher, home)
		}
		fmt.Fprintf(w, "  found as      %s\n", src)
		if p.Unavailable == "" && len(p.Env) > 1 {
			fmt.Fprintf(w, "  sets          %s\n", envNames(p))
		}
	}
}

func envNames(p profile.Profile) string {
	var names []string
	for k := range p.Env {
		if k != "PI_CODING_AGENT_DIR" {
			names = append(names, k)
		}
	}
	sortStrings(names)
	return strings.Join(names, ", ")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

var errProfileCancelled = errors.New("no profile chosen")

func homeDir() (string, error) { return os.UserHomeDir() }
