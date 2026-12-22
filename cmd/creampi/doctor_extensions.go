package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pack"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// extensionFindings says which Pi and which extensions creampi will run with.
func extensionFindings(cfg config.File, st pack.Store, agentDir string, lookPath func(string) (string, error)) []doctor.Finding {
	var out []doctor.Finding
	add := func(l doctor.Level, name, text string) {
		out = append(out, doctor.Finding{Level: l, Name: name, Text: text})
	}
	if !cfg.Extensions.Own() {
		add(doctor.OK, "extensions", "those of Pi's own settings, on the Pi on your PATH (extensions.source is \"pi\"; `creampi extensions use creampi` goes back)")
		out = append(out, replacedUIFindings(agentDir, cfg.Extensions.KeepUI)...)
	} else {
		if st.Ready() {
			add(doctor.OK, "creampi's Pi", pack.PiVersion+" and its extensions are installed")
		} else {
			add(doctor.OK, "creampi's Pi", pack.PiVersion+" and its extensions are not downloaded yet: the first start does it, or `creampi install`")
		}
		c, traced := extChoice(cfg), tracingOn(agentDir)
		var on, off []string
		for _, it := range pack.Items() {
			switch {
			case c.Active(it, traced):
				on = append(on, it.ID)
			case it.ID == "tracing" && c.Active(it, true):
				off = append(off, "tracing (no Langfuse keys)")
			default:
				off = append(off, it.ID)
			}
		}
		add(doctor.OK, "extensions", "on: "+strings.Join(on, ", ")+" · off: "+orNone(off)+" (`creampi extensions` explains and switches them)")
		home, _ := os.UserHomeDir()
		if miss := st.Launch(c, false, agentDir, "", home).Missing; len(miss) > 0 {
			add(doctor.Warn, "extensions", "not found, so not loaded: "+strings.Join(miss, ", ")+" (extensions.extra in config.json)")
		}
	}
	if _, err := lookPath("openspec"); err == nil {
		add(doctor.OK, "openspec", "found: the OpenSpec window works")
	} else {
		add(doctor.OK, "openspec", "optional, not found: no OpenSpec window. Install: npm install -g @fission-ai/openspec")
	}
	return out
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

func extChoice(cfg config.File) pack.Choice {
	return pack.Choice{On: cfg.Extensions.On, Off: cfg.Extensions.Off, Extra: cfg.Extensions.Extra}
}

// tracingOn says whether Langfuse keys exist, in the environment or in langfuse.json: without them the plugin does nothing.
func tracingOn(agentDir string, more ...func(string) string) bool {
	getenv := func(k string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		for _, f := range more {
			if v := f(k); v != "" {
				return v
			}
		}
		return ""
	}
	_, err := langfuse.Keys(getenv, func() ([]byte, error) { return os.ReadFile(filepath.Join(agentDir, "langfuse.json")) })
	return err == nil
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
