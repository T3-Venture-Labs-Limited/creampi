package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

// rig is a fixture machine: a home with the default profile and three launcher profiles,
// a PATH holding their launchers, and a sentinel `pi` that records if anything runs it.
type rig struct {
	t      *testing.T
	home   string
	bin    string // launchers live here
	real   string // holds the sentinel pi
	marker string // exists only if the real pi ran
	opts   Options
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// launcher is shaped like a typical set of launcher scripts: a cd unless PI_IDE_HERE, exports derived from the agent
// folder, and exec pi.
func launcher(name, cd string, extra string) string {
	cdLine := ""
	if cd != "" {
		cdLine = `[ -n "${PI_IDE_HERE:-}" ] || cd "` + cd + `"` + "\n"
	}
	return "#!/bin/sh\nset -e\n" + cdLine +
		`export PI_CODING_AGENT_DIR="$HOME/.pi/profiles/` + name + `"` + "\n" +
		`export PI_MEMORY_DIR="$PI_CODING_AGENT_DIR/memory"` + "\n" +
		`export QMD_CONFIG_DIR="$PI_CODING_AGENT_DIR/qmd"` + "\n" +
		`export INDEX_PATH="$PI_CODING_AGENT_DIR/qmd/index.sqlite"` + "\n" + extra +
		`exec pi "$@"` + "\n"
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, home: filepath.Join(root, "home"), bin: filepath.Join(root, "bin"), real: filepath.Join(root, "realbin")}
	r.marker = filepath.Join(root, "REAL_PI_RAN")
	for _, d := range []string{".pi/agent", ".pi/profiles/pi-dev", ".pi/profiles/pi-ops", ".pi/profiles/pi-writing", "work", "writing"} {
		if err := os.MkdirAll(filepath.Join(r.home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(r.bin, "pi-dev"), launcher("pi-dev", "$HOME", ""), 0o755)
	write(t, filepath.Join(r.bin, "pi-ops"), launcher("pi-ops", "$HOME/work", ""), 0o755)
	write(t, filepath.Join(r.bin, "pi-writing"), launcher("pi-writing", "$HOME/writing", "export PI_MEMORY_EXIT_SUMMARY=off\n"), 0o755)
	write(t, filepath.Join(r.real, "pi"), "#!/bin/sh\ntouch "+r.marker+"\n", 0o755)
	r.opts = Options{
		Home: r.home, Path: []string{r.bin},
		Environ: []string{"HOME=" + r.home, "PATH=" + r.real + ":/usr/bin:/bin", "TERM=xterm"},
		WorkDir: filepath.Join(r.home, "work"),
	}
	return r
}

func (r *rig) neverRanTheRealPi() {
	r.t.Helper()
	if _, err := os.Stat(r.marker); err == nil {
		r.t.Fatal("the real pi was started by a probe")
	}
}

func byName(list []Profile, name string) (Profile, bool) {
	for _, p := range list {
		if p.Name == name {
			return p, true
		}
	}
	return Profile{}, false
}

func TestFourProfilesAreFoundOnceEachAndNoLauncherStartsTheRealPi(t *testing.T) {
	r := newRig(t)
	got := Discover(r.opts)
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "default,pi-dev,pi-ops,pi-writing" {
		t.Fatalf("profiles: %v", names)
	}
	if d := got[0]; d.Source != "default" || d.AgentDir != filepath.Join(r.home, ".pi", "agent") || len(d.Env) != 0 {
		t.Fatalf("default: %+v", d)
	}
	for _, p := range got[1:] {
		if p.Source != "launcher" || p.Unavailable != "" || p.Launcher == "" || p.AgentDir != filepath.Join(r.home, ".pi", "profiles", p.Name) {
			t.Errorf("%+v", p)
		}
	}
	r.neverRanTheRealPi()
}

func TestAFileThatIsNotALauncherIsNeitherRunNorListed(t *testing.T) {
	r := newRig(t)
	ran := filepath.Join(r.home, "HELPER_RAN")
	write(t, filepath.Join(r.bin, "pi-lens-helper"), "#!/bin/sh\ntouch "+ran+"\necho hi\n", 0o755)
	write(t, filepath.Join(r.bin, "pi-notes.txt"), "PI_CODING_AGENT_DIR=x\nexec pi\n", 0o644)  // not executable
	write(t, filepath.Join(r.bin, "pi-binary"), "PI_CODING_AGENT_DIR\x00\x01exec pi\n", 0o755) // not text
	write(t, filepath.Join(r.bin, "other-dev"), launcher("x", "", ""), 0o755)                  // not named pi-*
	if _, ok := byName(Discover(r.opts), "pi-lens-helper"); ok {
		t.Fatal("a script that never sets the agent folder was listed")
	}
	for _, n := range []string{"pi-notes.txt", "pi-binary", "other-dev"} {
		if _, ok := byName(Discover(r.opts), n); ok {
			t.Errorf("%s was listed", n)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the helper script was run")
	}
}

func TestAFolderWithoutALauncherIsListedWithOnlyItsAgentFolder(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(filepath.Join(r.home, ".pi", "profiles", "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	s, ok := byName(Discover(r.opts), "scratch")
	dir := filepath.Join(r.home, ".pi", "profiles", "scratch")
	if !ok || s.Source != "folder" || s.AgentDir != dir || len(s.Env) != 1 || s.Env["PI_CODING_AGENT_DIR"] != dir {
		t.Fatalf("%+v", s)
	}
	// the three launcher profiles are not listed a second time as folders
	n := 0
	for _, p := range Discover(r.opts) {
		if p.Name == "pi-dev" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("pi-dev listed %d times", n)
	}
}

func TestAConfigProfileIsListedAndOverridesADiscoveredName(t *testing.T) {
	r := newRig(t)
	r.opts.Config = map[string]config.ProfileEntry{
		"dev":    {AgentDir: "~/dev-pi", Env: map[string]string{"PI_MEMORY_DIR": "~/dev-pi/mem"}, Dir: "~/work"},
		"pi-dev": {AgentDir: "/elsewhere/dev"},
	}
	got := Discover(r.opts)
	dev, ok := byName(got, "dev")
	if !ok || dev.Source != "config" || dev.AgentDir != filepath.Join(r.home, "dev-pi") || dev.Env["PI_MEMORY_DIR"] != filepath.Join(r.home, "dev-pi", "mem") ||
		dev.Dir != filepath.Join(r.home, "work") || dev.Env["PI_CODING_AGENT_DIR"] != dev.AgentDir {
		t.Fatalf("dev: %+v", dev)
	}
	if g, _ := byName(got, "pi-dev"); g.Source != "config" || g.AgentDir != "/elsewhere/dev" {
		t.Fatalf("the config entry wins over the discovered one: %+v", g)
	}
}

func TestALauncherOnTwoPathFoldersIsOneProfileAndTheFirstWins(t *testing.T) {
	r := newRig(t)
	second := filepath.Join(filepath.Dir(r.bin), "bin2")
	write(t, filepath.Join(second, "pi-dev"), launcher("pi-dev", "", "export FROM=second\n"), 0o755)
	r.opts.Path = []string{r.bin, second}
	n := 0
	for _, p := range Discover(r.opts) {
		if p.Name == "pi-dev" {
			n++
			if p.Env["FROM"] != "" {
				t.Fatal("the later PATH folder won")
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d", n)
	}
}

// ---- the probe (task 1.2) ----

func TestTheProbeCapturesWhatALauncherSetsAndNotShellHousekeeping(t *testing.T) {
	r := newRig(t)
	c, _ := byName(Discover(r.opts), "pi-writing")
	want := map[string]string{
		"PI_CODING_AGENT_DIR":    filepath.Join(r.home, ".pi", "profiles", "pi-writing"),
		"PI_MEMORY_DIR":          filepath.Join(r.home, ".pi", "profiles", "pi-writing", "memory"),
		"QMD_CONFIG_DIR":         filepath.Join(r.home, ".pi", "profiles", "pi-writing", "qmd"),
		"INDEX_PATH":             filepath.Join(r.home, ".pi", "profiles", "pi-writing", "qmd", "index.sqlite"),
		"PI_MEMORY_EXIT_SUMMARY": "off",
	}
	for k, v := range want {
		if c.Env[k] != v {
			t.Errorf("%s = %q, want %q", k, c.Env[k], v)
		}
	}
	for _, k := range []string{"PWD", "OLDPWD", "SHLVL", "_", "CREAMPI_PROBE_OUT", "HOME", "TERM"} {
		if _, ok := c.Env[k]; ok {
			t.Errorf("%s must not be reported: the launcher did not change it", k)
		}
	}
	if p := c.Env["PATH"]; p != "" {
		t.Errorf("PATH unchanged by the launcher but reported as %q (our stand-in's folder leaked)", p)
	}
	r.neverRanTheRealPi()
}

func TestAChangedPathIsReportedWithoutTheStandInsFolder(t *testing.T) {
	r := newRig(t)
	write(t, filepath.Join(r.bin, "pi-dev"), launcher("pi-dev", "", `export PATH="/opt/tools:$PATH"`+"\n"), 0o755)
	g, _ := byName(Discover(r.opts), "pi-dev")
	if got := g.Env["PATH"]; got != "/opt/tools:"+r.real+":/usr/bin:/bin" {
		t.Fatalf("PATH %q", got)
	}
}

func TestTheStartingFolderIsTheOneTheLauncherMovesToAndEmptyWhenItDoesNot(t *testing.T) {
	r := newRig(t)
	got := Discover(r.opts)
	dev, _ := byName(got, "pi-dev")
	writing, _ := byName(got, "pi-writing")
	ops, _ := byName(got, "pi-ops")
	if dev.Dir != r.home || writing.Dir != filepath.Join(r.home, "writing") {
		t.Fatalf("dev %q writing %q", dev.Dir, writing.Dir)
	}
	if ops.Dir != "" { // pi-ops goes to $HOME/work, which is where the probe started: it did not move
		t.Fatalf("a launcher that stays where creampi was started has no folder: %q", ops.Dir)
	}
	// PI_IDE_HERE in the environment stops the launchers moving at all
	r.opts.Environ = append(r.opts.Environ, "PI_IDE_HERE=1")
	for _, p := range Discover(r.opts) {
		if p.Source == "launcher" && p.Dir != "" {
			t.Errorf("%s moved despite PI_IDE_HERE: %q", p.Name, p.Dir)
		}
	}
}

func TestALauncherThatRunsPiByAbsolutePathIsNotRunAndSaysWhy(t *testing.T) {
	r := newRig(t)
	ran := filepath.Join(r.home, "ABS_RAN")
	write(t, filepath.Join(r.bin, "pi-abs"), "#!/bin/sh\ntouch "+ran+"\nexport PI_CODING_AGENT_DIR=\"$HOME/.pi/profiles/pi-abs\"\nexec /usr/local/bin/pi \"$@\"\n", 0o755)
	p, ok := byName(Discover(r.opts), "pi-abs")
	if !ok || !strings.Contains(p.Unavailable, "by name") || !strings.Contains(p.Unavailable, "creampi profiles add") || p.AgentDir != "" {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a launcher creampi cannot stand in for was run")
	}
}

// However a launcher starts pi by name, the probe reads it.
func TestEveryWayOfStartingPiByNameIsProbed(t *testing.T) {
	r := newRig(t)
	set := `export PI_CODING_AGENT_DIR="$HOME/work-pi"` + "\n"
	for name, body := range map[string]string{
		"pi-exec":    set + `exec pi "$@"`,
		"pi-inline":  `PI_CODING_AGENT_DIR="$HOME/work-pi" exec pi "$@"`,
		"pi-noexec":  set + `pi "$@"`,
		"pi-command": set + `command pi "$@"`,
		"pi-oneline": set + `cd "$HOME"; pi`,
	} {
		write(t, filepath.Join(r.bin, name), "#!/bin/sh\n"+body+"\n", 0o755)
	}
	got := Discover(r.opts)
	for _, name := range []string{"pi-exec", "pi-inline", "pi-noexec", "pi-command", "pi-oneline"} {
		p, ok := byName(got, name)
		if !ok || p.Unavailable != "" || p.AgentDir != filepath.Join(r.home, "work-pi") {
			t.Errorf("%s: %+v", name, p)
		}
	}
	r.neverRanTheRealPi()
}

func TestALauncherThroughNpxIsNotRunAndSaysWhy(t *testing.T) {
	r := newRig(t)
	ran := filepath.Join(r.home, "NPX_RAN")
	write(t, filepath.Join(r.bin, "pi-npx"), "#!/bin/sh\ntouch "+ran+"\nexport PI_CODING_AGENT_DIR=\"$HOME/x\"\nexec npx @earendil-works/pi \"$@\"\n", 0o755)
	p, ok := byName(Discover(r.opts), "pi-npx")
	if !ok || !strings.Contains(p.Unavailable, "creampi profiles add") {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("an npx launcher was run")
	}
}

func TestALauncherIsNamedAfterItsScriptAndItsFolderIsNotListedTwice(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(filepath.Join(r.home, ".pi", "profiles", "work-pi"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(r.bin, "pi-a"), "#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/.pi/profiles/work-pi\"\nexec pi\n", 0o755)
	got := Discover(r.opts)
	p, ok := byName(got, "pi-a")
	if !ok || p.AgentDir != filepath.Join(r.home, ".pi", "profiles", "work-pi") {
		t.Fatalf("%+v", p)
	}
	if _, twice := byName(got, "work-pi"); twice {
		t.Fatal("the folder pi-a sets is listed a second time")
	}
	viaEnv := Key(filepath.Base(p.AgentDir), p.AgentDir, r.home)
	if Key(filepath.Base(p.AgentDir), filepath.Join(r.home, ".pi", "profiles", "work-pi"), r.home) != viaEnv {
		t.Fatal("the key depends on how the profile was reached")
	}
}

func TestAConfigProfileCanBeALauncherOfAnyName(t *testing.T) {
	r := newRig(t)
	script := filepath.Join(r.home, "bin", "workpi")
	write(t, script, "#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/work-pi\"\nexport WORK=1\nexec pi\n", 0o755)
	write(t, filepath.Join(r.home, "bin", "notalauncher"), "#!/bin/sh\necho hi\n", 0o755)
	r.opts.Config = map[string]config.ProfileEntry{
		"work": {Launcher: "~/bin/workpi"},
		"bad":  {Launcher: "~/bin/notalauncher"},
	}
	got := Discover(r.opts)
	p, ok := byName(got, "work")
	if !ok || p.Source != "config" || p.Unavailable != "" || p.AgentDir != filepath.Join(r.home, "work-pi") || p.Env["WORK"] != "1" {
		t.Fatalf("%+v", p)
	}
	if b, ok := byName(got, "bad"); !ok || b.Unavailable == "" {
		t.Fatalf("a config launcher that is not one must be unavailable: %+v", b)
	}
	r.neverRanTheRealPi()
}

func TestALauncherThatDoesNotFinishIsStoppedAndOneThatFailsOrSetsNothingIsUnavailable(t *testing.T) {
	r := newRig(t)
	r.opts.Timeout = 400 * time.Millisecond
	write(t, filepath.Join(r.bin, "pi-slow"), "#!/bin/sh\nexport PI_CODING_AGENT_DIR=x\nsleep 30\nexec pi\n", 0o755)
	write(t, filepath.Join(r.bin, "pi-fails"), "#!/bin/sh\n: PI_CODING_AGENT_DIR\nexit 3\nexec pi\n", 0o755)
	write(t, filepath.Join(r.bin, "pi-nodir"), "#!/bin/sh\nunset PI_CODING_AGENT_DIR # PI_CODING_AGENT_DIR\nexec pi\n", 0o755)
	start := time.Now()
	got := Discover(r.opts)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s: the slow launcher was not stopped", d)
	}
	for name, why := range map[string]string{"pi-slow": "did not finish in time", "pi-fails": "failed before reaching pi", "pi-nodir": "does not set PI_CODING_AGENT_DIR"} {
		p, ok := byName(got, name)
		if !ok || !strings.Contains(p.Unavailable, why) {
			t.Errorf("%s: %+v, want %q", name, p, why)
		}
	}
	r.neverRanTheRealPi()
}

// ---- matching a name (task 1.3) ----

func TestFindMatchesExactlyThenWithoutThePiPrefixIgnoringCase(t *testing.T) {
	list := []Profile{{Name: "default"}, {Name: "pi-dev"}, {Name: "pi-ops"}, {Name: "lab"}, {Name: "pi-x"}, {Name: "x"}}
	for _, tc := range []struct{ in, want string }{
		{"pi-dev", "pi-dev"}, {"dev", "pi-dev"}, {"PI-DEV", "pi-dev"}, {"Dev", "pi-dev"}, {"lab", "lab"}, {"pi-lab", "lab"},
		{"x", "x"}, // an exact name beats the short form of another
		{"pi-x", "pi-x"},
		{"default", "default"},
	} {
		got, err := Find(list, tc.in)
		if err != nil || got.Name != tc.want {
			t.Errorf("Find(%q) = %q, %v; want %q", tc.in, got.Name, err, tc.want)
		}
	}
	if _, err := Find(list, "nope"); err == nil || !strings.Contains(err.Error(), `no profile "nope"`) || !strings.Contains(err.Error(), "pi-dev") {
		t.Errorf("unknown: %v", err)
	}
	amb := []Profile{{Name: "pi-a-x"}, {Name: "a-x"}}
	if p, err := Find(amb, "a-x"); err != nil || p.Name != "a-x" {
		t.Errorf("exact wins: %v %v", p, err)
	}
	// an exact name, whatever its case, is taken before the short form is considered
	if p, err := Find([]Profile{{Name: "pi-z"}, {Name: "Z"}}, "z"); err != nil || p.Name != "Z" {
		t.Errorf("exact, case-insensitive: %v %v", p, err)
	}
	// the agent folder's name finds a launcher named otherwise
	byFolder := []Profile{{Name: "pi-a", AgentDir: "/h/work-pi"}, {Name: "pi-b", AgentDir: "/h/client"}}
	for in, want := range map[string]string{"work-pi": "pi-a", "pi-a": "pi-a", "a": "pi-a", "client": "pi-b", "pi-client": "pi-b"} {
		if p, err := Find(byFolder, in); err != nil || p.Name != want {
			t.Errorf("Find(%q) = %q, %v; want %q", in, p.Name, err, want)
		}
	}
	// a name beats another profile's folder
	if p, err := Find([]Profile{{Name: "x", AgentDir: "/h/y"}, {Name: "y", AgentDir: "/h/z"}}, "y"); err != nil || p.Name != "y" {
		t.Errorf("name before folder: %v %v", p, err)
	}
	// two profiles that both reduce to the same short name are ambiguous
	if _, err := Find([]Profile{{Name: "pi-q"}, {Name: "PI-q"}}, "q"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("two candidates must be reported as ambiguous: %v", err)
	}
}

func TestKeyIsDefaultForTheDefaultFolderHoweverItWasReached(t *testing.T) {
	home := t.TempDir()
	def := filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(def, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "alias")
	if err := os.Symlink(def, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, dir string }{{"default", def}, {"agent", def}, {"anything", link}, {"", ""}} {
		if got := Key(c.name, c.dir, home); got != "default" {
			t.Errorf("Key(%q, %q) = %q", c.name, c.dir, got)
		}
	}
}

func TestKeyIsSafeInAFileNameAndTellsFoldersApart(t *testing.T) {
	home := t.TempDir()
	a, b := filepath.Join(home, "a"), filepath.Join(home, "b")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]string{}
	for _, c := range []struct{ name, dir string }{
		{"Work", a}, {"work", b}, // differ only in case: two folders, two keys
		{"../x", a}, {"a/b", a}, {"..", a}, {"", a}, {"default", a}, {"pi dev", a},
	} {
		k := Key(c.name, c.dir, home)
		if strings.ContainsAny(k, `/\`) || strings.HasPrefix(k, ".") || k == "default" {
			t.Errorf("Key(%q) = %q is not a safe file name", c.name, k)
		}
		if prev, dup := seen[k]; dup && prev != c.dir { // one folder may be reached under several names; two folders never share a key
			t.Errorf("Key(%q, %q) = %q was already given to the folder %s", c.name, c.dir, k, prev)
		}
		seen[k] = c.dir
	}
	if Key("Work", a, home) != Key("Work", a, home) {
		t.Error("the key is not stable")
	}
}
