package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Trust is Pi's project-trust decision for a folder.
type Trust struct {
	Trusted bool
	// Explicit is true when a saved decision (or the "always" default) applies.
	// Without one Pi would ask, and RPC mode cannot show that prompt.
	Explicit bool
	Source   string // the saved folder the decision came from, or "default"
}

// TrustFor reads <agentDir>/trust.json and returns the closest saved decision
// for dir or one of its parents (Pi's rule). With none, the global
// defaultProjectTrust setting decides: "always" trusts, anything else leaves
// the folder undecided.
func TrustFor(agentDir, dir string) Trust {
	want := canonical(dir)
	saved := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(agentDir, "trust.json")); err == nil {
		_ = json.Unmarshal(b, &saved)
	}
	best, bestLen := "", -1
	for p := range saved {
		cp := canonical(p)
		if under(want, cp) && len(cp) > bestLen {
			best, bestLen = p, len(cp)
		}
	}
	if bestLen >= 0 {
		return Trust{Trusted: saved[best], Explicit: true, Source: best}
	}
	var st struct {
		Default string `json:"defaultProjectTrust"`
	}
	if b, err := os.ReadFile(filepath.Join(agentDir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Default == "always" {
		return Trust{Trusted: true, Explicit: true, Source: "default"}
	}
	return Trust{}
}

// under reports whether child is parent or inside it.
func under(child, parent string) bool {
	if child == parent {
		return true
	}
	if !strings.HasSuffix(parent, string(filepath.Separator)) {
		parent += string(filepath.Separator)
	}
	return strings.HasPrefix(child, parent)
}
