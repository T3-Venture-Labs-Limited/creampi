// Package agentdir is about Pi's agent folder: which one is in use, and the name creampi files its data under. creampi has
// one setup, in Pi's usual folder (~/.pi/agent); PI_CODING_AGENT_DIR, Pi's own variable, points it at another.
package agentdir

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

// Find is the agent folder Pi will use.
func Find(home string, getenv func(string) string) string {
	d := getenv("PI_CODING_AGENT_DIR")
	switch {
	case d == "":
		return filepath.Join(home, ".pi", "agent")
	case d == "~":
		return home
	case strings.HasPrefix(d, "~/"):
		return filepath.Join(home, d[2:])
	}
	return d
}

// FolderKey is the key creampi files a profile's data under: the Key of its agent folder's base name,
// so it is the same however the profile was reached and whatever its launcher is called.
func FolderKey(agentDir, home string) string {
	if agentDir == "" {
		return Key("", "", home)
	}
	return Key(filepath.Base(agentDir), agentDir, home)
}

// Key names a profile in file names creampi keeps for it (its secrets). It is `default` for
// the default agent folder however it was reached (the picker, a launcher, PI_CODING_AGENT_DIR),
// and otherwise the profile's name cut to [A-Za-z0-9._-] followed by a short hash of the real agent
// folder, so two names for one folder, a name with a slash or `..`, and two names that differ only in
// case never share a file or leave the folder.
func Key(name, agentDir, home string) string {
	def := filepath.Join(home, ".pi", "agent")
	if agentDir == "" || sameDir(agentDir, def) {
		return "default"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), ".")
	if clean == "" || clean == "default" {
		clean = "profile"
	}
	real := agentDir
	if r, err := filepath.EvalSymlinks(agentDir); err == nil {
		real = r
	}
	sum := sha256.Sum256([]byte(filepath.Clean(real)))
	return clean + "-" + hex.EncodeToString(sum[:4])
}

func sameDir(a, b string) bool {
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	if ea == nil && eb == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Short shortens a path for a list: the home folder as ~.
func Short(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
