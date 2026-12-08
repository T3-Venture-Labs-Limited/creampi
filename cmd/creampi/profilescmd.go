package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
)

const profilesUsage = `Usage:
  creampi profiles                         list every Pi profile creampi can start
  creampi profiles add NAME --agent-dir DIR [--dir DIR] [--env KEY=VALUE]... [--force]
  creampi profiles add NAME --launcher PATH [--force]
  creampi profiles remove NAME

A profile is a Pi agent folder (what PI_CODING_AGENT_DIR points at), plus what its launcher sets.
creampi finds ~/.pi/agent, pi-* launcher scripts on PATH and folders under ~/.pi/profiles itself.
Add anything else once: a setup you start through a shell alias (--agent-dir), or a launcher script
with another name or place (--launcher). Added profiles live in creampi's config file.
`

// profilesEnv is what the profiles command reads and writes; tests replace it.
type profilesEnv struct {
	Home, ConfigPath string
	Environ          []string
	Out, Err         io.Writer
}

func runProfiles(args []string) error {
	home, _ := os.UserHomeDir()
	return profilesCmd(args, profilesEnv{Home: home, ConfigPath: config.Path(), Environ: os.Environ(), Out: os.Stdout, Err: os.Stderr})
}

func profilesCmd(args []string, e profilesEnv) error {
	list := func(c config.File) []profile.Profile {
		return discover(startRequest{Environ: e.Environ, Home: e.Home, Config: c})
	}
	if len(args) == 0 || args[0] == "list" {
		printProfiles(e.Out, list(config.Load(e.ConfigPath)), e.Home)
		return nil
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(e.Out, profilesUsage)
		return nil
	case "add":
		return profilesAdd(args[1:], e, list)
	case "remove", "rm":
		return profilesRemove(args[1:], e, list)
	}
	fmt.Fprint(e.Err, profilesUsage)
	return fmt.Errorf("unknown profiles command %q", args[0])
}

type envFlags []string

func (f *envFlags) String() string { return strings.Join(*f, ",") }
func (f *envFlags) Set(v string) error {
	k, _, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("--env wants KEY=VALUE, not %q", v)
	}
	*f = append(*f, v)
	return nil
}

// nameAndFlags lets NAME come before or after the flags.
func nameAndFlags(fs *flag.FlagSet, args []string) (string, error) {
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return "", fmt.Errorf("unexpected %q", fs.Arg(0))
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("name the profile: creampi profiles add NAME ...")
	}
	return name, nil
}

func absUnder(home, p string) string {
	if p == "~" {
		p = home
	} else if strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, p[2:])
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func profilesAdd(args []string, e profilesEnv, list func(config.File) []profile.Profile) error {
	fs := flag.NewFlagSet("profiles add", flag.ContinueOnError)
	fs.SetOutput(e.Err)
	agentDir := fs.String("agent-dir", "", "the Pi agent folder (what PI_CODING_AGENT_DIR points at)")
	launcher := fs.String("launcher", "", "a script that sets the profile up and starts pi")
	dir := fs.String("dir", "", "the folder the profile usually starts in")
	force := fs.Bool("force", false, "replace a profile of the same name")
	var env envFlags
	fs.Var(&env, "env", "a variable the profile sets, KEY=VALUE (repeatable)")
	name, err := nameAndFlags(fs, args)
	if err != nil {
		return err
	}
	if strings.EqualFold(name, "default") {
		return errors.New(`"default" is the profile in ~/.pi/agent; choose another name`)
	}
	if (*agentDir == "") == (*launcher == "") {
		return errors.New("give either --agent-dir DIR or --launcher PATH")
	}
	var entry config.ProfileEntry
	if *launcher != "" {
		if *dir != "" || len(env) > 0 {
			return errors.New("--dir and --env come from the launcher itself; give them only with --agent-dir")
		}
		entry.Launcher = absUnder(e.Home, *launcher)
	} else {
		entry.AgentDir = absUnder(e.Home, *agentDir)
		if st, err := os.Stat(entry.AgentDir); err != nil || !st.IsDir() {
			return fmt.Errorf("the agent folder %s does not exist; nothing was saved", profile.Short(entry.AgentDir, e.Home))
		}
		if *dir != "" {
			entry.Dir = absUnder(e.Home, *dir)
		}
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			if entry.Env == nil {
				entry.Env = map[string]string{}
			}
			entry.Env[strings.TrimSpace(k)] = v
		}
	}

	cur := config.Load(e.ConfigPath)
	if !*force {
		for _, p := range list(cur) {
			if strings.EqualFold(p.Name, name) {
				return fmt.Errorf("a profile %q already exists (found as %s); use --force to replace it", p.Name, p.Source)
			}
		}
	}
	// check it the way creampi will read it, before anything is saved
	trial := cur
	trial.Profiles = map[string]config.ProfileEntry{}
	for k, v := range cur.Profiles {
		trial.Profiles[k] = v
	}
	trial.Profiles[name] = entry
	var got profile.Profile
	for _, p := range list(trial) {
		if p.Name == name {
			got = p
		}
	}
	if got.Name == "" {
		return errors.New("the profile could not be read; nothing was saved")
	}
	if got.Unavailable != "" {
		return fmt.Errorf("%s: %s; nothing was saved", name, got.Unavailable)
	}
	if err := config.SetProfile(e.ConfigPath, name, &entry); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "added to %s:\n\n", profile.Short(e.ConfigPath, e.Home))
	printProfiles(e.Out, []profile.Profile{got}, e.Home)
	fmt.Fprintf(e.Out, "\nstart it with: creampi --profile %s\n", name)
	return nil
}

func profilesRemove(args []string, e profilesEnv, list func(config.File) []profile.Profile) error {
	fs := flag.NewFlagSet("profiles remove", flag.ContinueOnError)
	fs.SetOutput(e.Err)
	name, err := nameAndFlags(fs, args)
	if err != nil {
		return err
	}
	cur := config.Load(e.ConfigPath)
	for k := range cur.Profiles {
		if strings.EqualFold(k, name) {
			if err := config.SetProfile(e.ConfigPath, k, nil); err != nil {
				return err
			}
			fmt.Fprintf(e.Out, "removed %s from %s\n", k, profile.Short(e.ConfigPath, e.Home))
			return nil
		}
	}
	for _, p := range list(cur) {
		if !strings.EqualFold(p.Name, name) {
			continue
		}
		switch {
		case p.Launcher != "":
			return fmt.Errorf("%s is not in creampi's config: the launcher %s makes it a profile; nothing was changed", p.Name, profile.Short(p.Launcher, e.Home))
		case p.Source == "default":
			return errors.New("the default profile (~/.pi/agent) cannot be removed; nothing was changed")
		default:
			return fmt.Errorf("%s is not in creampi's config: the folder %s makes it a profile; nothing was changed", p.Name, profile.Short(p.AgentDir, e.Home))
		}
	}
	return fmt.Errorf("no profile %q", name)
}
