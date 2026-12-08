package profile

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Environ is base with the profile's variables laid over it (a variable the profile sets
// replaces the same one in base). The result is a full KEY=VALUE list.
func (p Profile) Environ(base []string) []string {
	env := map[string]string{}
	var order []string
	for _, kv := range base {
		if k, v, ok := strings.Cut(kv, "="); ok {
			if _, seen := env[k]; !seen {
				order = append(order, k)
			}
			env[k] = v
		}
	}
	keys := make([]string, 0, len(p.Env)+1)
	for k := range p.Env {
		keys = append(keys, k)
	}
	if _, ok := p.Env["PI_CODING_AGENT_DIR"]; !ok && p.AgentDir != "" {
		keys = append(keys, "PI_CODING_AGENT_DIR")
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := p.Env[k]
		if k == "PI_CODING_AGENT_DIR" && v == "" {
			v = p.AgentDir
		}
		if _, seen := env[k]; !seen {
			order = append(order, k)
		}
		env[k] = v
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+env[k])
	}
	return out
}

// StartDir is the folder to start in: the profile's usual one, as its launcher goes there,
// unless here is set or PI_IDE_HERE is in the environment, which keep the current folder.
// An empty dir means "stay where creampi was started". notice says why a usual folder that
// no longer exists was not used.
func (p Profile) StartDir(here bool, environ []string) (dir, notice string) {
	if here || p.Dir == "" || getenv(environ, "PI_IDE_HERE") != "" {
		return "", ""
	}
	if st, err := os.Stat(p.Dir); err != nil || !st.IsDir() {
		return "", "the folder profile " + p.Name + " usually starts in (" + p.Dir + ") does not exist, so this session starts in the current folder"
	}
	return p.Dir, ""
}

const lastFile = "last-profile"

// LastUsed is the name of the profile started last, or "".
func LastUsed(stateDir string) string {
	b, err := os.ReadFile(filepath.Join(stateDir, lastFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveLast remembers a profile name. A failure is ignored: it only decides the cursor.
func SaveLast(stateDir, name string) {
	if os.MkdirAll(stateDir, 0o700) != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(stateDir, lastFile), []byte(name+"\n"), 0o600)
}

// Short shortens a path for a list: the home folder as ~.
func Short(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
