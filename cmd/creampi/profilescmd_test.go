package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

type profilesRig struct {
	home, cfg, bin string
	out, err       bytes.Buffer
}

func newProfilesRig(t *testing.T) *profilesRig {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	r := &profilesRig{home: filepath.Join(root, "home"), bin: filepath.Join(root, "bin")}
	r.cfg = filepath.Join(root, "config", "creampi", "config.json")
	for _, d := range []string{r.home + "/.pi/agent", r.home + "/work-pi", r.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *profilesRig) run(args ...string) error {
	r.out.Reset()
	r.err.Reset()
	return profilesCmd(args, profilesEnv{Home: r.home, ConfigPath: r.cfg, Out: &r.out, Err: &r.err,
		Environ: []string{"HOME=" + r.home, "PATH=" + r.bin + ":/usr/bin:/bin"}})
}

func TestProfilesAddAnAgentFolderFromAShellAlias(t *testing.T) {
	r := newProfilesRig(t)
	// a config file with a key of its own and one this build does not know: both must survive
	if err := os.MkdirAll(filepath.Dir(r.cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cfg, []byte(`{"theme":"omarchy","futureKey":{"x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.run("add", "work", "--agent-dir", "~/work-pi", "--env", "WORK_MODE=1", "--dir", "~"); err != nil {
		t.Fatal(err, r.err.String())
	}
	if !strings.Contains(r.out.String(), "work") || !strings.Contains(r.out.String(), "creampi --profile work") {
		t.Fatalf("output: %s", r.out.String())
	}
	var doc map[string]any
	b, _ := os.ReadFile(r.cfg)
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["theme"] != "omarchy" || doc["futureKey"] == nil {
		t.Fatalf("other keys lost: %s", b)
	}
	e := config.Load(r.cfg).Profiles["work"]
	if e.AgentDir != filepath.Join(r.home, "work-pi") || e.Env["WORK_MODE"] != "1" || e.Dir != r.home {
		t.Fatalf("entry %+v", e)
	}
	if err := r.run(); err != nil || !strings.Contains(r.out.String(), "work\n  agent folder  ~/work-pi") {
		t.Fatalf("list: %v %s", err, r.out.String())
	}
	if st, _ := os.Stat(r.cfg); st.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", st.Mode().Perm())
	}
}

func TestProfilesAddALauncherWithAnotherName(t *testing.T) {
	r := newProfilesRig(t)
	script := filepath.Join(r.home, "bin", "client-pi")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/work-pi\"\nexport CLIENT=acme\nexec pi \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.run("add", "client", "--launcher", "~/bin/client-pi"); err != nil {
		t.Fatal(err, r.err.String())
	}
	if !strings.Contains(r.out.String(), "sets          CLIENT") {
		t.Fatalf("output: %s", r.out.String())
	}
	if e := config.Load(r.cfg).Profiles["client"]; e.Launcher != script || e.AgentDir != "" {
		t.Fatalf("entry %+v", e)
	}
}

func TestProfilesAddRefusesWhatWouldNotWork(t *testing.T) {
	r := newProfilesRig(t)
	if err := os.WriteFile(filepath.Join(r.bin, "pi-work"), []byte("#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/work-pi\"\nexec pi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(r.home, "abs-pi")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexport PI_CODING_AGENT_DIR=x\nexec /opt/pi/pi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "x", "--agent-dir", "~/missing"}, "does not exist"},
		{[]string{"add", "x"}, "either --agent-dir"},
		{[]string{"add", "x", "--agent-dir", "~/work-pi", "--launcher", bad}, "either --agent-dir"},
		{[]string{"add", "x", "--launcher", bad}, "by name"},
		{[]string{"add", "default", "--agent-dir", "~/work-pi"}, `"default"`},
		{[]string{"add", "pi-work", "--agent-dir", "~/work-pi"}, "already exists"},
		{[]string{"add", "--agent-dir", "~/work-pi"}, "name the profile"},
	} {
		err := r.run(c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	if _, err := os.Stat(r.cfg); err == nil {
		t.Fatal("a refused add wrote the config file")
	}
	if err := r.run("add", "pi-work", "--agent-dir", "~/work-pi", "--force"); err != nil {
		t.Fatalf("--force: %v", err)
	}
}

func TestProfilesRemove(t *testing.T) {
	r := newProfilesRig(t)
	if err := os.WriteFile(filepath.Join(r.bin, "pi-work"), []byte("#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/work-pi\"\nexec pi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.run("add", "Alias", "--agent-dir", "~/work-pi"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(r.cfg)
	err := r.run("remove", "pi-work")
	if err == nil || !strings.Contains(err.Error(), "launcher") || !strings.Contains(err.Error(), "bin/pi-work") {
		t.Fatalf("a launcher profile: %v", err)
	}
	if after, _ := os.ReadFile(r.cfg); !bytes.Equal(before, after) {
		t.Fatal("removing a launcher profile changed the config file")
	}
	if err := r.run("remove", "alias"); err != nil || !strings.Contains(r.out.String(), "removed Alias") {
		t.Fatalf("%v %s", err, r.out.String())
	}
	if _, ok := config.Load(r.cfg).Profiles["Alias"]; ok {
		t.Fatal("still in the config")
	}
	if err := r.run("remove", "nope"); err == nil || !strings.Contains(err.Error(), `no profile "nope"`) {
		t.Fatalf("unknown: %v", err)
	}
}
