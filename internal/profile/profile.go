// Package profile finds the Pi profiles on a machine, works out the environment and
// starting folder each one gives Pi, and applies one before creampi starts. A profile is
// what a launcher script such as `pi-dev` sets up: an agent folder, more variables, and a
// folder to start in.
package profile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

// Profile is one way of running Pi.
type Profile struct {
	Name     string
	AgentDir string
	Env      map[string]string // what it sets beyond the environment creampi started with
	Dir      string            // the folder it usually starts in; empty = wherever creampi was started
	Source   string            // default, launcher, folder or config
	Launcher string            // the launcher script, for a launcher profile
	// Unavailable says why a profile cannot be started ("" when it can).
	Unavailable string
}

// Options say where to look. Every field has a usable zero value except Home.
type Options struct {
	Home     string
	Path     []string                       // PATH folders; empty reads $PATH
	Environ  []string                       // the environment creampi started with (KEY=VALUE); empty reads os.Environ
	Config   map[string]config.ProfileEntry // the profiles object of creampi's config
	Timeout  time.Duration                  // how long a launcher probe may take
	WorkDir  string                         // where the probe starts; empty is the current folder
	LookPath func(string) (string, error)
}

const probeTimeout = 3 * time.Second

var (
	// piByNameRe finds `pi` run by its name: a word on its own, after the start of a line, a space or a
	// shell separator (`exec pi`, `pi "$@"`, `command pi`, `VAR=x exec pi`). A path such as
	// `/usr/local/bin/pi` or `npx @scope/pi` does not match: the stand-in cannot catch those, and probing
	// one would start the real Pi.
	piByNameRe = regexp.MustCompile(`(?m)(^|[\s;&|(])pi(\s|;|\)|$)`)
	housekeeps = map[string]bool{"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true, "CREAMPI_PROBE_OUT": true}
)

func (o *Options) fill() {
	if o.Timeout <= 0 {
		o.Timeout = probeTimeout
	}
	if len(o.Environ) == 0 {
		o.Environ = os.Environ()
	}
	if len(o.Path) == 0 {
		for _, d := range filepath.SplitList(getenv(o.Environ, "PATH")) {
			if d != "" {
				o.Path = append(o.Path, d)
			}
		}
	}
	if o.WorkDir == "" {
		o.WorkDir, _ = os.Getwd()
	}
}

func getenv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}

func sameDir(a, b string) bool {
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	if ea == nil && eb == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Discover lists the profiles: the default first, then the rest by name.
func Discover(o Options) []Profile {
	o.fill()
	var out []Profile
	def := filepath.Join(o.Home, ".pi", "agent")
	if st, err := os.Stat(def); err == nil && st.IsDir() {
		out = append(out, Profile{Name: "default", AgentDir: def, Source: "default"})
	}
	var rest []Profile
	seen := map[string]bool{} // launcher file names already taken (first PATH entry wins)
	for _, dir := range o.Path {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			name := e.Name()
			if !strings.HasPrefix(name, "pi-") || seen[name] {
				continue
			}
			p := filepath.Join(dir, name)
			kind := launcherKind(p)
			if kind == notLauncher {
				continue
			}
			seen[name] = true
			rest = append(rest, probeLauncher(Profile{Name: name, Source: "launcher", Launcher: p}, kind, o))
		}
	}
	// folders under ~/.pi/profiles that no launcher set
	profDir := filepath.Join(o.Home, ".pi", "profiles")
	if ents, err := os.ReadDir(profDir); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(profDir, e.Name())
			if taken(rest, dir) {
				continue
			}
			rest = append(rest, Profile{Name: e.Name(), AgentDir: dir, Source: "folder", Env: map[string]string{"PI_CODING_AGENT_DIR": dir}})
		}
	}
	// config entries add to or replace discovered ones of the same name
	for name, ce := range o.Config {
		var pr Profile
		if ce.Launcher != "" {
			p := expandHome(ce.Launcher, o.Home)
			pr = Profile{Name: name, Source: "config", Launcher: p}
			if kind := launcherKind(p); kind == notLauncher {
				pr.Unavailable = "its launcher is not an executable script that sets PI_CODING_AGENT_DIR"
			} else {
				pr = probeLauncher(pr, kind, o)
			}
			rest = replaceOrAdd(rest, pr)
			continue
		}
		dir := expandHome(ce.AgentDir, o.Home)
		if dir == "" {
			continue
		}
		env := map[string]string{"PI_CODING_AGENT_DIR": dir}
		for k, v := range ce.Env {
			env[k] = expandHome(v, o.Home)
		}
		pr = Profile{Name: name, AgentDir: dir, Env: env, Dir: expandHome(ce.Dir, o.Home), Source: "config"}
		rest = replaceOrAdd(rest, pr)
	}
	sort.Slice(rest, func(i, j int) bool { return strings.ToLower(rest[i].Name) < strings.ToLower(rest[j].Name) })
	return append(out, rest...)
}

// replaceOrAdd puts a config profile in the list, replacing a discovered one of the same name.
func replaceOrAdd(list []Profile, pr Profile) []Profile {
	replaced := false
	for i := range list {
		if strings.EqualFold(list[i].Name, pr.Name) {
			list[i], replaced = pr, true
		}
	}
	if !replaced {
		list = append(list, pr)
	}
	return list
}

// notByName is why a launcher that does not start `pi` by name cannot be read.
const notByName = "it does not start `pi` by name (creampi reads a launcher by standing in for `pi` on PATH, so an " +
	"absolute path or npx cannot be read); add it with `creampi profiles add NAME --agent-dir DIR`"

// probeLauncher fills in a launcher profile from its probe, or says why it cannot be used. The profile
// keeps the name it was given (the script's, or the config entry's).
func probeLauncher(pr Profile, kind launcherClass, o Options) Profile {
	if kind == launcherUnreachable {
		pr.Unavailable = notByName
		return pr
	}
	env, wd, err := probe(pr.Launcher, o)
	if err != nil {
		pr.Unavailable = err.Error()
		return pr
	}
	pr.Env, pr.Dir, pr.AgentDir = env, wd, env["PI_CODING_AGENT_DIR"]
	return pr
}

func taken(list []Profile, dir string) bool {
	for _, p := range list {
		if p.AgentDir != "" && sameDir(p.AgentDir, dir) {
			return true
		}
	}
	return false
}

type launcherClass int

const (
	notLauncher launcherClass = iota
	launcherOK
	launcherUnreachable // mentions the agent folder but never starts `pi` by name
)

// launcherKind decides whether a file is a launcher: an executable text script under 64 KB
// that mentions PI_CODING_AGENT_DIR. One that also starts `pi` by name can be probed; whether it
// really works is the probe's answer, not this text check's.
func launcherKind(path string) launcherClass {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o111 == 0 || st.Size() > 64<<10 {
		return notLauncher
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.IndexByte(b, 0) >= 0 || !bytes.Contains(b, []byte("PI_CODING_AGENT_DIR")) {
		return notLauncher
	}
	if piByNameRe.Match(b) {
		return launcherOK
	}
	return launcherUnreachable
}

// probe runs a launcher against a stand-in `pi` that records its environment and folder and
// exits, so the real Pi is never started. The launcher gets no input and a time limit.
func probe(launcher string, o Options) (env map[string]string, dir string, err error) {
	tmp, err := os.MkdirTemp("", "creampi-probe-")
	if err != nil {
		return nil, "", errors.New("could not make a temporary folder")
	}
	defer os.RemoveAll(tmp)
	stubDir := filepath.Join(tmp, "bin")
	if err := os.Mkdir(stubDir, 0o700); err != nil {
		return nil, "", err
	}
	out := filepath.Join(tmp, "out")
	stub := "#!/bin/sh\npwd > \"$CREAMPI_PROBE_OUT.dir\"\nenv -0 > \"$CREAMPI_PROBE_OUT.env\"\n"
	if err := os.WriteFile(filepath.Join(stubDir, "pi"), []byte(stub), 0o700); err != nil {
		return nil, "", err
	}
	base := envMap(o.Environ)
	childEnv := append([]string(nil), o.Environ...)
	origPath := base["PATH"]
	childEnv = append(childEnv, "PATH="+stubDir+string(os.PathListSeparator)+origPath, "CREAMPI_PROBE_OUT="+out)

	ctx, cancel := context.WithTimeout(context.Background(), o.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, launcher) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd.Dir, cmd.Env = o.WorkDir, childEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond
	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, "", errors.New("it did not finish in time")
	}
	envBytes, e1 := os.ReadFile(out + ".env")
	dirBytes, e2 := os.ReadFile(out + ".dir")
	if e1 != nil || e2 != nil {
		if runErr != nil {
			return nil, "", fmt.Errorf("it failed before reaching pi (%v)", runErr)
		}
		return nil, "", errors.New(notByName)
	}
	env = map[string]string{}
	for _, kv := range strings.Split(string(envBytes), "\x00") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || housekeeps[k] {
			continue
		}
		if k == "PATH" { // our stand-in's folder is not the launcher's doing, wherever it ended up
			var keep []string
			for _, d := range filepath.SplitList(v) {
				if d != stubDir {
					keep = append(keep, d)
				}
			}
			v = strings.Join(keep, string(os.PathListSeparator))
		}
		if bv, had := base[k]; had && bv == v {
			continue
		}
		env[k] = v
	}
	if env["PI_CODING_AGENT_DIR"] == "" {
		return nil, "", errors.New("it does not set PI_CODING_AGENT_DIR")
	}
	wd := strings.TrimSpace(string(dirBytes))
	if wd != "" && !sameDir(wd, o.WorkDir) {
		dir = wd
	}
	return env, dir, nil
}

// Find matches a name against the profiles, ignoring case: first a profile's name, then the base name
// of its agent folder (so `work-pi` finds the launcher `pi-a` that sets ~/work-pi), then either one
// without a leading "pi-". The first step with any match decides; two matches in it are ambiguous.
func Find(list []Profile, name string) (Profile, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	short := func(s string) string { return strings.TrimPrefix(strings.ToLower(s), "pi-") }
	folder := func(p Profile) string {
		if p.AgentDir == "" {
			return ""
		}
		return filepath.Base(p.AgentDir)
	}
	steps := []func(Profile) bool{
		func(p Profile) bool { return strings.ToLower(p.Name) == want },
		func(p Profile) bool { return folder(p) != "" && strings.ToLower(folder(p)) == want },
		func(p Profile) bool {
			return short(p.Name) == short(want) || (folder(p) != "" && short(folder(p)) == short(want))
		},
	}
	for _, match := range steps {
		var hits []Profile
		for _, p := range list {
			if match(p) {
				hits = append(hits, p)
			}
		}
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		}
		var names []string
		for _, p := range hits {
			names = append(names, p.Name)
		}
		return Profile{}, fmt.Errorf("%q is ambiguous: %s", name, strings.Join(names, ", "))
	}
	return Profile{}, fmt.Errorf("no profile %q; profiles: %s", name, Names(list))
}

// Names lists profile names for a message.
func Names(list []Profile) string {
	var names []string
	for _, p := range list {
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		return "none found"
	}
	return strings.Join(names, ", ")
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
