package main

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/app"
)

var thinkingLevels = map[string]bool{"off": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// resolveModel makes `--model grok-4.7` mean the right provider. Given only an id, Pi takes "the
// one with credentials", which is no help when two providers both have them (Grok from the
// subscription and from an API key). creampi asks Pi which providers offer the id and applies
// the same order as its model picker: the profile's subscriptions first, fallbacks last. A spec that names a
// provider (`xai/grok-4.7`), or any use of Pi's --provider, is left exactly as given, and so is
// anything creampi cannot resolve: Pi then does what it always did.
func resolveModel(piPath string, env []string, spec string, passthrough []string, pol config.ModelPolicy, signIns map[string]string) string {
	if spec == "" || strings.Contains(spec, "/") {
		return spec
	}
	for _, a := range passthrough {
		if a == "--provider" || strings.HasPrefix(a, "--provider=") {
			return spec
		}
	}
	id, level := spec, ""
	if i := strings.LastIndex(spec, ":"); i >= 0 && thinkingLevels[strings.ToLower(spec[i+1:])] {
		id, level = spec[:i], spec[i:]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, piPath, "--list-models", id)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return spec
	}
	var providers []string
	for _, ln := range strings.Split(string(out), "\n")[min(1, len(strings.Split(string(out), "\n"))):] { // the first line is the header
		f := strings.Fields(ln)
		if len(f) >= 2 && strings.EqualFold(f[1], id) {
			providers = append(providers, f[0])
		}
	}
	if len(providers) < 2 {
		return spec // none, or exactly one: nothing to decide
	}
	return app.PreferredProvider(pol, signIns, providers) + "/" + id + level
}
