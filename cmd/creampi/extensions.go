package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/agentdir"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pack"
)

// extCtx is everything `creampi extensions` looks at, so tests can supply their own.
type extCtx struct {
	Home, Cwd, AgentDir, ConfigPath string
	Store                           pack.Store
	Tracing                         bool
	Out                             io.Writer
}

func runExtensions(args []string) error {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	agent := agentdir.Find(home, os.Getenv)
	return extensionsMain(extCtx{Home: home, Cwd: cwd, AgentDir: agent, ConfigPath: config.Path(),
		Store: pack.DefaultStore(home, os.Getenv), Tracing: tracingOn(agent), Out: os.Stdout}, args)
}

const extensionsUsage = `usage: creampi extensions                  what creampi comes with, and what is on
       creampi extensions on NAME...       switch an extension on
       creampi extensions off NAME...      switch one off
       creampi extensions add PATH         load an extension of your own as well
       creampi extensions remove PATH      stop loading it
       creampi extensions use creampi|pi   creampi's own set (the default), or the Pi on your PATH with
                                           the extensions of its own settings

Changes are kept in creampi's config.json and count from the next start. Pi's settings are not touched.`

func extensionsMain(c extCtx, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list", "ls":
		c.list()
		return nil
	case "on", "off":
		return c.toggle(sub == "on", args)
	case "add", "remove", "rm":
		return c.extra(sub == "add", args)
	case "use":
		return c.use(args)
	case "help", "-h", "--help":
		fmt.Fprintln(c.Out, extensionsUsage)
		return nil
	case "install", "info":
		return fmt.Errorf("creampi now comes with its extensions, so there is nothing to install: `creampi extensions` lists them")
	}
	return fmt.Errorf("unknown extensions command %q\n%s", sub, extensionsUsage)
}

func (c extCtx) load() config.ExtensionsConfig { return config.Load(c.ConfigPath).Extensions }

func (c extCtx) save(e config.ExtensionsConfig, said string) error {
	if err := config.SetExtensions(c.ConfigPath, e); err != nil {
		return err
	}
	fmt.Fprintln(c.Out, said+" It counts from the next start of creampi.")
	return nil
}

func (c extCtx) list() {
	e := c.load()
	if !e.Own() {
		fmt.Fprintln(c.Out, "creampi uses the Pi on your PATH and the extensions of its own settings.")
		fmt.Fprintln(c.Out, "`creampi extensions use creampi` goes back to the set below.")
		fmt.Fprintln(c.Out)
	}
	ch := pack.Choice{On: e.On, Off: e.Off}
	rows := [][]string{{"NAME", "", "VERSION", "WHAT IT ADDS"}}
	for _, it := range pack.Items() {
		state := "off"
		switch {
		case ch.Active(it, c.Tracing):
			state = "on"
		case it.ID == "tracing" && ch.Active(it, true):
			state = "waits"
		}
		v := it.Version()
		if v == "" {
			v = "creampi's"
		}
		gives := it.Gives
		if it.Needs != "" {
			gives += " (needs " + it.Needs + ")"
		}
		rows = append(rows, []string{it.ID, state, v, gives})
	}
	printTable(c.Out, rows)
	for _, p := range e.Extra {
		fmt.Fprintf(c.Out, "  yours: %s\n", p)
	}
	fmt.Fprintln(c.Out)
	fmt.Fprintf(c.Out, "They run on Pi %s, which creampi brings too. Plain pi and its settings are not touched.\n", pack.PiVersion)
	fmt.Fprintln(c.Out, "Change it:  creampi extensions on|off NAME · add|remove PATH · use creampi|pi")
}

func without(l []string, id string) []string {
	return slices.DeleteFunc(slices.Clone(l), func(x string) bool { return strings.EqualFold(x, id) })
}

func (c extCtx) toggle(on bool, names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("say which: %s", pack.IDs())
	}
	e := c.load()
	var done []string
	for _, n := range names {
		it, ok := pack.Find(n)
		if !ok {
			return fmt.Errorf("creampi has no extension %q; it has: %s", n, pack.IDs())
		}
		e.On, e.Off = without(e.On, it.ID), without(e.Off, it.ID)
		switch { // only what differs from the default is written down
		case on && !it.Default:
			e.On = append(e.On, it.ID)
		case !on && it.Default:
			e.Off = append(e.Off, it.ID)
		}
		done = append(done, it.ID)
	}
	word := map[bool]string{true: "on", false: "off"}[on]
	return c.save(e, strings.Join(done, ", ")+": "+word+".")
}

func (c extCtx) extra(add bool, paths []string) error {
	if len(paths) != 1 {
		return errors.New("give the path of one extension: a file or a package folder")
	}
	p := paths[0]
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "~/") {
		p = filepath.Join(c.Cwd, p)
	}
	full := p
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		full = filepath.Join(c.Home, rest)
	}
	short := agentdir.Short(filepath.Clean(full), c.Home)
	e := c.load()
	had := len(e.Extra)
	e.Extra = slices.DeleteFunc(slices.Clone(e.Extra), func(x string) bool { return x == p || x == short || x == full })
	if !add {
		if len(e.Extra) == had {
			return fmt.Errorf("%s is not in the list", short)
		}
		return c.save(e, short+" is not loaded any more.")
	}
	if _, err := os.Stat(full); err != nil {
		return fmt.Errorf("%s does not exist", short)
	}
	e.Extra = append(e.Extra, short)
	return c.save(e, short+" is loaded too.")
}

func (c extCtx) use(args []string) error {
	if len(args) != 1 || (args[0] != "pi" && args[0] != "creampi") {
		return errors.New("usage: creampi extensions use creampi|pi")
	}
	e := c.load()
	e.Source = ""
	said := "creampi runs with its own Pi and its own set of extensions."
	if args[0] == "pi" {
		e.Source, said = "pi", "creampi uses the Pi on your PATH and the extensions of its settings."
	}
	return c.save(e, said)
}

func printTable(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, v := range r {
			widths[i] = max(widths[i], len([]rune(v)))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for i, v := range r {
			b.WriteString(v)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-len([]rune(v))+2))
			}
		}
		fmt.Fprintln(w, "  "+b.String())
	}
}
