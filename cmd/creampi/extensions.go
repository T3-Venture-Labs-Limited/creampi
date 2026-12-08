package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// extCtx is everything `creampi extensions` looks at, so tests can supply their own.
type extCtx struct {
	Home        string
	Cwd         string
	Environ     []string
	Config      config.File
	In          io.Reader
	Out, Err    io.Writer
	Interactive bool
	LookPath    func(string) (string, error)
	Timeout     time.Duration // how long one install may take
}

func realExtCtx() extCtx {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	return extCtx{
		Home: home, Cwd: cwd, Environ: os.Environ(), Config: config.Load(config.Path()),
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		Interactive: term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()),
		LookPath:    exec.LookPath, Timeout: 10 * time.Minute,
	}
}

func runExtensions(args []string) error { return extensionsMain(realExtCtx(), args) }

const extensionsUsage = `usage: creampi extensions [list] [--profile NAME]
       creampi extensions info NAME
       creampi extensions install NAME... [--profile NAME] [--latest] [--dry-run] [--yes]

Optional extensions add features to creampi (a fleet window, diagnostics, a memory window...).
creampi works without them. "install" adds Pi packages to ONE profile through Pi's own
"pi install"; it keeps a backup of that profile's settings.json and puts it back if anything
other than the packages list would change. Use "all" for every Pi package in the list.`

func extensionsMain(c extCtx, args []string) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list", "ls":
		return c.list(args)
	case "info", "show":
		return c.info(args)
	case "install", "add":
		return c.install(args)
	case "help":
		fmt.Fprintln(c.Out, extensionsUsage)
		return nil
	}
	fmt.Fprintln(c.Err, extensionsUsage)
	return fmt.Errorf("unknown extensions command %q", sub)
}

func (c extCtx) flags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("creampi extensions "+name, flag.ContinueOnError)
	fs.SetOutput(c.Err)
	var prof string
	fs.StringVar(&prof, "profile", "", "the Pi `profile` to look at or change")
	return fs, &prof
}

// discoverProfiles finds the usable profiles.
func (c extCtx) discoverProfiles() []profile.Profile {
	all := discover(startRequest{Environ: c.Environ, Home: c.Home, Config: c.Config})
	var usable []profile.Profile
	for _, p := range all {
		if p.Unavailable == "" {
			usable = append(usable, p)
		}
	}
	return usable
}

// profilesToShow is the profile named by --profile, else the one this shell is already in
// (PI_CODING_AGENT_DIR), else every profile found.
func (c extCtx) profilesToShow(flagName string) ([]profile.Profile, error) {
	if flagName != "" || environGet(c.Environ, "PI_CODING_AGENT_DIR") != "" {
		p, err := c.target(flagName)
		if err != nil {
			return nil, err
		}
		return []profile.Profile{p}, nil
	}
	list := c.discoverProfiles()
	if len(list) == 0 {
		list = []profile.Profile{{Name: "default", AgentDir: filepath.Join(c.Home, ".pi", "agent"), Source: "default"}}
	}
	return list, nil
}

// target is the one profile a command acts on. Without --profile it must be unambiguous.
func (c extCtx) target(flagName string) (profile.Profile, error) {
	if flagName != "" {
		p, err := profile.Find(c.discoverProfiles(), flagName)
		if err != nil {
			// The default profile only exists once Pi has run; installing into it is how it starts to.
			if strings.EqualFold(strings.TrimSpace(flagName), "default") {
				return profile.Profile{Name: "default", AgentDir: filepath.Join(c.Home, ".pi", "agent"), Source: "default"}, nil
			}
			return profile.Profile{}, err
		}
		return p, nil
	}
	if dir := environGet(c.Environ, "PI_CODING_AGENT_DIR"); dir != "" {
		return profile.Profile{Name: filepath.Base(dir), AgentDir: dir, Source: "env"}, nil
	}
	list := c.discoverProfiles()
	switch len(list) {
	case 0:
		return profile.Profile{Name: "default", AgentDir: filepath.Join(c.Home, ".pi", "agent"), Source: "default"}, nil
	case 1:
		return list[0], nil
	}
	return profile.Profile{}, fmt.Errorf("you have %d Pi profiles (%s): say which one with --profile NAME", len(list), profile.Names(list))
}

func (c extCtx) states(p profile.Profile) []addons.State {
	return addons.Inspect(settings.Load(p.AgentDir, c.Cwd), c.LookPath)
}

func cell(s addons.State) string {
	switch {
	case s.Present && s.Version != "":
		return "yes " + s.Version
	case s.Present:
		return "yes"
	case s.Configured:
		return "listed, not installed"
	}
	return "-"
}

func (c extCtx) list(args []string) error {
	fs, prof := c.flags("list")
	if err := fs.Parse(args); err != nil {
		return err
	}
	profs, err := c.profilesToShow(*prof)
	if err != nil {
		return err
	}
	perProfile := make([][]addons.State, len(profs))
	for i, p := range profs {
		perProfile[i] = c.states(p)
	}
	cat := addons.Catalog()
	header := append([]string{"EXTENSION", "ADDS"}, names(profs)...)
	rows := [][]string{header}
	for j, a := range cat {
		row := []string{a.ID, a.Title}
		for i := range profs {
			row = append(row, cell(perProfile[i][j]))
		}
		rows = append(rows, row)
	}
	fmt.Fprintln(c.Out, "Optional extensions. creampi works without them; each one switches on a feature.")
	fmt.Fprintln(c.Out)
	printTable(c.Out, rows)
	fmt.Fprintln(c.Out)
	fmt.Fprintln(c.Out, "Details:  creampi extensions info NAME")
	if missing := missingPackages(cat, perProfile); len(missing) > 0 {
		flagPart := ""
		if len(profs) > 1 {
			flagPart = " --profile NAME"
		}
		fmt.Fprintf(c.Out, "Install:  creampi extensions install %s%s\n", strings.Join(missing, " "), flagPart)
	}
	return nil
}

// missingPackages lists the Pi packages missing from at least one profile.
func missingPackages(cat []addons.Addon, states [][]addons.State) []string {
	var out []string
	for j, a := range cat {
		if a.Kind != addons.KindPackage {
			continue
		}
		for i := range states {
			if !states[i][j].Present && !states[i][j].Configured {
				out = append(out, a.ID)
				break
			}
		}
	}
	return out
}

func names(list []profile.Profile) []string {
	var out []string
	for _, p := range list {
		out = append(out, p.Name)
	}
	return out
}

func printTable(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, v := range r {
			if n := len([]rune(v)); n > widths[i] {
				widths[i] = n
			}
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for i, v := range r {
			if i == len(r)-1 {
				b.WriteString(v)
			} else {
				b.WriteString(v + strings.Repeat(" ", widths[i]-len([]rune(v))+2))
			}
		}
		fmt.Fprintln(w, "  "+b.String())
	}
}

func (c extCtx) info(args []string) error {
	fs, prof := c.flags("info")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: creampi extensions info NAME (one of: %s)", addons.IDs())
	}
	a, ok := addons.Find(fs.Arg(0))
	if !ok {
		return fmt.Errorf("no optional extension %q; choose from: %s", fs.Arg(0), addons.IDs())
	}
	profs, err := c.profilesToShow(*prof)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Out, "%s  (%s)\n", a.ID, a.Title)
	fmt.Fprintf(c.Out, "  adds:      %s\n", a.Gives)
	fmt.Fprintf(c.Out, "  without:   %s\n", a.Without)
	if a.Kind == addons.KindPackage {
		fmt.Fprintf(c.Out, "  package:   %s (creampi installs %s)\n", a.Package, a.Source(false))
	} else {
		fmt.Fprintf(c.Out, "  program:   %s (a command on your PATH, not a Pi package)\n", a.Program)
		fmt.Fprintf(c.Out, "  install:   %s\n", a.HowTo)
	}
	for _, p := range profs {
		for _, s := range c.states(p) {
			if s.Addon.ID != a.ID {
				continue
			}
			line := cell(s)
			if s.Source != "" {
				line += "  [" + s.Source + "]"
			}
			if s.Where != "" && s.Where != "profile" {
				line += "  (" + s.Where + ")"
			}
			fmt.Fprintf(c.Out, "  %-10s %s\n", p.Name+":", line)
		}
	}
	return nil
}

func (c extCtx) install(args []string) error {
	fs, prof := c.flags("install")
	var latest, dry, yes bool
	fs.BoolVar(&latest, "latest", false, "install the newest version instead of the one creampi is known to work with")
	fs.BoolVar(&dry, "dry-run", false, "show what would happen and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask before installing")
	fs.BoolVar(&yes, "y", false, "same as --yes")
	// flags may come after the names: creampi extensions install lens --profile work
	var names []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		names = append(names, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	names = dedupe(expandAll(names))
	if len(names) == 0 {
		return fmt.Errorf("say what to install: creampi extensions install NAME... (one of: %s, or all)", addons.IDs())
	}
	p, err := c.target(*prof)
	if err != nil {
		return err
	}
	steps, err := addons.Plan(c.states(p), names, latest)
	if err != nil {
		return err
	}
	todo := addons.Todo(steps)

	fmt.Fprintf(c.Out, "Profile: %s  (%s)\n", p.Name, profile.Short(p.AgentDir, c.Home))
	for _, s := range steps {
		if s.Skip != "" {
			fmt.Fprintf(c.Out, "  skip     %-10s %s\n", s.Addon.ID, s.Skip)
		} else {
			fmt.Fprintf(c.Out, "  install  %-10s pi install %s\n", s.Addon.ID, s.Source)
		}
	}
	if len(todo) == 0 {
		fmt.Fprintln(c.Out, "Nothing to install.")
		return nil
	}
	fmt.Fprintf(c.Out, "Only %s changes. A backup of it is kept beside it, and it is put back if anything\n"+
		"other than the packages list would change. Other profiles are not touched.\n",
		profile.Short(addons.SettingsFile(p.AgentDir), c.Home))
	if !latest {
		fmt.Fprintln(c.Out, "Versions are pinned to the ones creampi is known to work with (use --latest for the newest).")
	}
	if dry {
		fmt.Fprintln(c.Out, "Dry run: nothing was changed.")
		return nil
	}
	if !yes {
		if !c.Interactive {
			return errors.New("not a terminal, so I cannot ask: add --yes to install, or --dry-run to only look")
		}
		fmt.Fprint(c.Out, "Install now? [y/N] ")
		line, _ := bufio.NewReader(c.In).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(c.Out, "Cancelled. Nothing was changed.")
			return nil
		}
	}
	bin, err := c.LookPath("pi")
	if err != nil {
		return errors.New("Pi is not on your PATH, so there is nothing to install into; install Pi first")
	}
	env := p.Environ(c.Environ)
	res, err := addons.Apply(context.Background(), addons.Options{
		AgentDir: p.AgentDir, Out: c.Out, Run: c.piInstaller(bin, env, p.AgentDir),
	}, steps)
	if err != nil {
		if res.Backup != "" {
			fmt.Fprintf(c.Err, "Backup of the settings from before: %s\n", res.Backup)
		}
		return err
	}
	fmt.Fprintf(c.Out, "Installed %d of %d. Restart creampi, or run /reload in a running session, to load them.\n", len(res.Installed), len(todo))
	if res.Backup != "" {
		fmt.Fprintf(c.Out, "Settings backup: %s\n", res.Backup)
	}
	fmt.Fprintf(c.Out, "To undo one: pi remove <source>  (with PI_CODING_AGENT_DIR=%s), or Settings > Packages in creampi.\n", p.AgentDir)
	return nil
}

// piInstaller runs `pi install <source>` in the profile's environment, from its own agent folder so
// no project settings are read.
func (c extCtx) piInstaller(bin string, env []string, agentDir string) addons.Runner {
	return func(ctx context.Context, source string, w io.Writer) error {
		if c.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, c.Timeout)
			defer cancel()
		}
		// the default profile does not exist until Pi has run once; installing is how it starts to
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			return err
		}
		run, err := packages.Start(bin, env, agentDir, packages.Op{Verb: "install", Source: source})
		if err != nil {
			return err
		}
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-ctx.Done():
				run.Stop()
			case <-done:
			}
		}()
		for line := range run.Lines {
			fmt.Fprintln(w, "    "+line)
		}
		if _, err := run.Result(); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("timed out: %w", ctx.Err())
			}
			return err
		}
		return nil
	}
}

func expandAll(in []string) []string {
	var out []string
	for _, n := range in {
		if strings.EqualFold(n, "all") {
			for _, a := range addons.Catalog() {
				if a.Kind == addons.KindPackage {
					out = append(out, a.ID)
				}
			}
			continue
		}
		out = append(out, n)
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range in {
		k := strings.ToLower(n)
		if !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	return out
}
