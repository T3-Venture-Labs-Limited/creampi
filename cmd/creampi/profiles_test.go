package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// machine is a fixture home with the default profile and launcher profiles shaped like a typical set of launcher scripts.
type machine struct {
	home, bin, marker string
	env               []string
}

func put(t *testing.T, p, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	m := &machine{home: filepath.Join(root, "home"), bin: filepath.Join(root, "bin"), marker: filepath.Join(root, "LAUNCHER_RAN")}
	for _, d := range []string{".pi/agent", ".pi/profiles/pi-dev", ".pi/profiles/pi-writing", "writing", "work"} {
		_ = os.MkdirAll(filepath.Join(m.home, d), 0o755)
	}
	mk := func(name, cd, extra string) {
		cdLine := ""
		if cd != "" {
			cdLine = "[ -n \"${PI_IDE_HERE:-}\" ] || cd \"" + cd + "\"\n"
		}
		put(t, filepath.Join(m.bin, name), "#!/bin/sh\ntouch "+m.marker+"\n"+cdLine+
			"export PI_CODING_AGENT_DIR=\"$HOME/.pi/profiles/"+name+"\"\nexport PI_MEMORY_DIR=\"$PI_CODING_AGENT_DIR/memory\"\n"+extra+"exec pi \"$@\"\n", 0o755)
	}
	mk("pi-dev", "$HOME", "")
	mk("pi-writing", "$HOME/writing", "export PI_MEMORY_EXIT_SUMMARY=off\n")
	put(t, filepath.Join(root, "realbin", "pi"), "#!/bin/sh\nexit 9\n", 0o755)
	m.env = []string{"HOME=" + m.home, "PATH=" + filepath.Join(root, "realbin") + ":" + m.bin + ":/usr/bin:/bin", "TERM=xterm"}
	return m
}

func (m *machine) req(flagName string) startRequest {
	return startRequest{Flag: flagName, Environ: m.env, Home: m.home, StateDir: filepath.Join(m.home, "state"), Config: config.File{}}
}

func (m *machine) launcherRan() bool { _, err := os.Stat(m.marker); return err == nil }

func has(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

func TestProfileFlagStartsThatProfileWithEveryVariableItsLauncherSetsAndItsFolder(t *testing.T) {
	m := newMachine(t)
	c, err := chooseProfile(m.req("writing")) // the short name of pi-writing
	if err != nil {
		t.Fatal(err)
	}
	pdir := filepath.Join(m.home, ".pi", "profiles", "pi-writing")
	env := c.Profile.Environ(m.env)
	for _, kv := range []string{"PI_CODING_AGENT_DIR=" + pdir, "PI_MEMORY_DIR=" + pdir + "/memory", "PI_MEMORY_EXIT_SUMMARY=off", "HOME=" + m.home} {
		if !has(env, kv) {
			t.Errorf("missing %s in %v", kv, env)
		}
	}
	if c.Profile.Name != "pi-writing" || c.Dir != filepath.Join(m.home, "writing") {
		t.Fatalf("%+v", c)
	}
}

func TestAnEnvironmentAgentFolderIsTheProfileAndNothingIsProbed(t *testing.T) {
	m := newMachine(t)
	r := m.req("")
	r.Environ = append(r.Environ, "PI_CODING_AGENT_DIR=/scratch/agent")
	r.Interactive = true
	r.Pick = func([]profile.Profile, string) (profile.Profile, bool, error) {
		t.Fatal("no list when the environment chose")
		return profile.Profile{}, false, nil
	}
	c, err := chooseProfile(r)
	if err != nil || c.Profile.AgentDir != "/scratch/agent" || c.Profile.Source != "env" || c.Dir != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if m.launcherRan() {
		t.Fatal("a launcher was probed although the environment already chose the profile")
	}
}

func TestProfileFlagBeatsTheEnvironment(t *testing.T) {
	m := newMachine(t)
	r := m.req("dev")
	r.Environ = append(r.Environ, "PI_CODING_AGENT_DIR=/scratch/agent")
	c, err := chooseProfile(r)
	if err != nil || c.Profile.Name != "pi-dev" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestHereAndPiIdeHereKeepTheCurrentFolder(t *testing.T) {
	m := newMachine(t)
	r := m.req("writing")
	r.Here = true
	if c, _ := chooseProfile(r); c.Dir != "" {
		t.Fatalf("--here: %q", c.Dir)
	}
	r = m.req("writing")
	r.Environ = append(r.Environ, "PI_IDE_HERE=1")
	if c, _ := chooseProfile(r); c.Dir != "" {
		t.Fatalf("PI_IDE_HERE: %q", c.Dir)
	}
}

func TestAMissingUsualFolderFallsBackWithANotice(t *testing.T) {
	m := newMachine(t)
	if err := os.RemoveAll(filepath.Join(m.home, "writing")); err != nil {
		t.Fatal(err)
	}
	// a launcher cannot cd into a folder that is gone, so describe the profile in the config file
	r := m.req("old")
	r.Config = config.File{Profiles: map[string]config.ProfileEntry{"old": {AgentDir: filepath.Join(m.home, ".pi", "agent"), Dir: filepath.Join(m.home, "writing")}}}
	c, err := chooseProfile(r)
	if err != nil || c.Dir != "" || len(c.Notices) != 1 || !strings.Contains(c.Notices[0], "does not exist") {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestAnUnknownProfileNameListsTheNamesThatExistAndStartsNothing(t *testing.T) {
	m := newMachine(t)
	_, err := chooseProfile(m.req("nope"))
	if err == nil || !strings.Contains(err.Error(), `no profile "nope"`) || !strings.Contains(err.Error(), "pi-dev") || !strings.Contains(err.Error(), "default") {
		t.Fatalf("%v", err)
	}
}

func TestTheListIsOnlyShownForAnInteractiveStartWithMoreThanOneProfile(t *testing.T) {
	m := newMachine(t)
	shown := 0
	pick := func(list []profile.Profile, last string) (profile.Profile, bool, error) {
		shown++
		for _, p := range list {
			if p.Name == "pi-dev" {
				return p, true, nil
			}
		}
		return list[0], true, nil
	}
	r := m.req("")
	r.Interactive, r.Pick = true, pick
	if c, err := chooseProfile(r); err != nil || shown != 1 || c.Profile.Name != "pi-dev" {
		t.Fatalf("interactive: %+v %v shown %d", c, err, shown)
	}
	r.Interactive = false // output piped
	if c, _ := chooseProfile(r); shown != 1 || c.Profile.Name != "default" {
		t.Fatalf("not a terminal: the default profile, no list: %+v shown %d", c.Profile, shown)
	}
	r = m.req("dev")
	r.Interactive, r.Pick = true, pick
	chooseProfile(r)
	if shown != 1 {
		t.Fatal("--profile skips the list")
	}
	// only one profile on the machine
	solo := t.TempDir()
	_ = os.MkdirAll(filepath.Join(solo, ".pi", "agent"), 0o755)
	r = startRequest{Environ: []string{"HOME=" + solo, "PATH=/usr/bin:/bin"}, Home: solo, Interactive: true, Pick: pick}
	if c, _ := chooseProfile(r); shown != 1 || c.Profile.Name != "default" {
		t.Fatalf("one profile: no list: %+v", c.Profile)
	}
}

func TestLeavingTheListChoosesNothing(t *testing.T) {
	m := newMachine(t)
	r := m.req("")
	r.Interactive = true
	r.Pick = func([]profile.Profile, string) (profile.Profile, bool, error) { return profile.Profile{}, false, nil }
	c, err := chooseProfile(r)
	if err != nil || !c.Cancelled {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestApplyingAProfileSetsTheProcessEnvironmentAndFolder(t *testing.T) {
	m := newMachine(t)
	c, err := chooseProfile(m.req("writing"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"PI_CODING_AGENT_DIR", "PI_MEMORY_DIR", "PI_MEMORY_EXIT_SUMMARY"} {
		t.Setenv(k, "before") // so the test restores them
	}
	t.Chdir(m.home)
	if err := applyProfile(c); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PI_MEMORY_EXIT_SUMMARY") != "off" || os.Getenv("PI_CODING_AGENT_DIR") != filepath.Join(m.home, ".pi", "profiles", "pi-writing") {
		t.Fatalf("env: %s %s", os.Getenv("PI_MEMORY_EXIT_SUMMARY"), os.Getenv("PI_CODING_AGENT_DIR"))
	}
	if wd, _ := os.Getwd(); wd != filepath.Join(m.home, "writing") {
		t.Fatalf("folder %s", wd)
	}
}

func TestCreampiProfilesPrintsEveryProfileWithItsFoldersAndVariables(t *testing.T) {
	m := newMachine(t)
	var out bytes.Buffer
	printProfiles(&out, discover(m.req("")), m.home)
	got := out.String()
	for _, want := range []string{"default\n", "pi-writing\n", "pi-dev\n", "agent folder  ~/.pi/profiles/pi-writing", "starts in     ~/writing", "found as      launcher ", "sets          PI_MEMORY_DIR, PI_MEMORY_EXIT_SUMMARY"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestDoctorProfileChecksThatProfilesAgentFolder(t *testing.T) {
	m := newMachine(t)
	t.Setenv("HOME", m.home)
	t.Setenv("PATH", m.env[1][len("PATH="):])
	t.Setenv("PI_CODING_AGENT_DIR", "") // doctor --profile must not need it
	os.Unsetenv("PI_CODING_AGENT_DIR")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(m.home, "cfg"))
	t.Setenv("PI_MEMORY_DIR", "x")
	t.Chdir(m.home)
	if name, err := applyDoctorProfile([]string{"--profile", "dev"}); err != nil || name != "pi-dev" {
		t.Fatalf("name %q err %v", name, err)
	}
	want := filepath.Join(m.home, ".pi", "profiles", "pi-dev")
	if got := os.Getenv("PI_CODING_AGENT_DIR"); got != want {
		t.Fatalf("doctor would look at %q, want %q", got, want)
	}
	if _, err := applyDoctorProfile([]string{"--profile", "nope"}); err == nil || !strings.Contains(err.Error(), `no profile "nope"`) {
		t.Fatalf("an unknown profile stops doctor: %v", err)
	}
	if _, err := applyDoctorProfile(nil); err != nil {
		t.Fatal(err)
	}
}

func TestSecretsAreFiledUnderTheAgentFolderAndAnOlderFileIsStillFound(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	dir := filepath.Join(home, "work-pi")
	newPath := secretsPath(state, "pi-a", dir, home)
	if newPath != secrets.Path(state, profile.FolderKey(dir, home)) {
		t.Fatalf("new profiles file under the folder key: %s", newPath)
	}
	if secretsPath(state, "work-pi", dir, home) != newPath {
		t.Fatal("two routes to one folder give two files")
	}
	old := secrets.Path(state, profile.Key("dev", dir, home))
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := secretsPath(state, "dev", dir, home); got != old {
		t.Fatalf("an existing file under the old name is kept: %s", got)
	}
	if err := os.WriteFile(newPath, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := secretsPath(state, "dev", dir, home); got != newPath {
		t.Fatalf("once the folder-keyed file exists it wins: %s", got)
	}
}

func TestTheProfilesFoundAtStartArePassedOnForTheSkillsTab(t *testing.T) {
	m := newMachine(t)
	// the list path and the --profile path both discover, so both hand on what they found
	for name, req := range map[string]startRequest{"list": m.req(""), "flag": m.req("dev")} {
		c, err := chooseProfile(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		names := map[string]string{}
		for _, p := range c.Found {
			names[p.Name] = p.AgentDir
		}
		for _, want := range []string{"default", "pi-dev", "pi-writing"} {
			if names[want] == "" {
				t.Errorf("%s: %s is not among the profiles found: %v", name, want, names)
			}
		}
	}
	// a profile chosen by the environment is not probed, so nothing is found and no launcher runs
	m2 := newMachine(t)
	req := m2.req("")
	req.Environ = append(req.Environ, "PI_CODING_AGENT_DIR="+filepath.Join(m2.home, ".pi", "agent"))
	c, err := chooseProfile(req)
	if err != nil || len(c.Found) != 0 || m2.launcherRan() {
		t.Errorf("found %v err %v launcher ran %v", c.Found, err, m2.launcherRan())
	}
}
