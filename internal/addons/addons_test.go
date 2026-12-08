package addons

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func noPrograms(string) (string, error) { return "", errors.New("not found") }

// profile makes an agent folder with the given settings.json (skipped when empty) and returns it.
func profile(t *testing.T, settingsJSON string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if settingsJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settingsJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// installOnDisk pretends Pi has installed an npm package into the profile.
func installOnDisk(t *testing.T, agent, name, version string) {
	t.Helper()
	d := filepath.Join(agent, "npm", "node_modules", filepath.FromSlash(name))
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	pj := `{"name":"` + name + `","version":"` + version + `"}`
	if err := os.WriteFile(filepath.Join(d, "package.json"), []byte(pj), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stateOf(t *testing.T, states []State, id string) State {
	t.Helper()
	for _, s := range states {
		if s.Addon.ID == id {
			return s
		}
	}
	t.Fatalf("no state for %s", id)
	return State{}
}

func TestTheCatalogIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range Catalog() {
		if a.ID == "" || a.Title == "" || a.Gives == "" || a.Without == "" {
			t.Errorf("%+v is incomplete", a)
		}
		if seen[a.ID] {
			t.Errorf("duplicate id %s", a.ID)
		}
		seen[a.ID] = true
		switch a.Kind {
		case KindPackage:
			if a.Package == "" || a.Version == "" {
				t.Errorf("%s: a package needs a name and a known-good version", a.ID)
			}
		case KindProgram:
			if a.Program == "" || a.HowTo == "" {
				t.Errorf("%s: a program needs a command and a way to install it", a.ID)
			}
		default:
			t.Errorf("%s: unknown kind %q", a.ID, a.Kind)
		}
	}
}

func TestFindAcceptsTheIDThePackageNameAndAnyCase(t *testing.T) {
	for _, name := range []string{"subagents", "SubAgents", " pi-subagents ", "@vanillagreen/pi-session-manager", "sessions", "openspec"} {
		if _, ok := Find(name); !ok {
			t.Errorf("%q not found", name)
		}
	}
	if _, ok := Find("pi-nonsense"); ok {
		t.Error("found a package that is not in the catalog")
	}
}

func TestSourceIsPinnedUnlessLatestIsAsked(t *testing.T) {
	a, _ := Find("memory")
	if got := a.Source(false); got != "npm:pi-memory@"+a.Version {
		t.Errorf("pinned: %s", got)
	}
	if got := a.Source(true); got != "npm:pi-memory" {
		t.Errorf("latest: %s", got)
	}
}

func TestInspectSeesInstalledListedOnlyAndMissingPackagesAndPrograms(t *testing.T) {
	agent := profile(t, `{"packages":["npm:pi-subagents@0.60.0",{"source":"npm:pi-lens","skills":[]},"npm:pi-memory"]}`)
	installOnDisk(t, agent, "pi-subagents", "0.60.0")
	installOnDisk(t, agent, "pi-lens", "4.0.0")
	// pi-memory is listed but not on disk
	states := Inspect(settings.Load(agent, t.TempDir()), func(n string) (string, error) {
		if n == "openspec" {
			return "/usr/bin/openspec", nil
		}
		return "", errors.New("no")
	})
	if s := stateOf(t, states, "subagents"); !s.Present || s.Version != "0.60.0" || s.Where != "profile" {
		t.Errorf("subagents: %+v", s)
	}
	if s := stateOf(t, states, "lens"); !s.Present || s.Version != "4.0.0" {
		t.Errorf("an object entry counts: %+v", s)
	}
	if s := stateOf(t, states, "memory"); s.Present || !s.Configured {
		t.Errorf("memory is listed but missing: %+v", s)
	}
	if s := stateOf(t, states, "sessions"); s.Present || s.Configured {
		t.Errorf("sessions: %+v", s)
	}
	if s := stateOf(t, states, "openspec"); !s.Present || s.Source != "/usr/bin/openspec" {
		t.Errorf("openspec: %+v", s)
	}
}

func TestInspectRecognisesAPackageInstalledFromAnotherSource(t *testing.T) {
	agent := profile(t, "")
	local := filepath.Join(t.TempDir(), "my-fork")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "package.json"), []byte(`{"name":"pi-lens","version":"9.9.9"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"packages":["`+local+`"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := stateOf(t, Inspect(settings.Load(agent, t.TempDir()), noPrograms), "lens"); !s.Present || s.Version != "9.9.9" {
		t.Errorf("a local copy of pi-lens is pi-lens: %+v", s)
	}
}

func TestPlanSkipsWhatIsThereAndExplainsWhy(t *testing.T) {
	agent := profile(t, `{"packages":["npm:pi-subagents","npm:pi-memory"]}`)
	installOnDisk(t, agent, "pi-subagents", "0.73.1")
	states := Inspect(settings.Load(agent, t.TempDir()), noPrograms)
	steps, err := Plan(states, []string{"subagents", "memory", "lens", "openspec", "lens"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 4 {
		t.Fatalf("a repeated name is planned once: %+v", steps)
	}
	if !strings.Contains(steps[0].Skip, "already installed") {
		t.Errorf("subagents: %+v", steps[0])
	}
	if !strings.Contains(steps[1].Skip, "not installed") {
		t.Errorf("memory is listed but not on disk: %+v", steps[1])
	}
	if steps[2].Skip != "" || steps[2].Source != "npm:pi-lens@4.4.8" {
		t.Errorf("lens: %+v", steps[2])
	}
	if !strings.Contains(steps[3].Skip, "npm install -g @fission-ai/openspec") {
		t.Errorf("a program is never installed for you: %+v", steps[3])
	}
	if todo := Todo(steps); len(todo) != 1 || todo[0].Addon.ID != "lens" {
		t.Errorf("todo: %+v", todo)
	}
}

func TestPlanRejectsAnUnknownName(t *testing.T) {
	_, err := Plan(nil, []string{"subagents", "nope"}, false)
	if err == nil || !strings.Contains(err.Error(), `"nope"`) || !strings.Contains(err.Error(), "subagents") {
		t.Fatalf("the error should name the bad word and the choices: %v", err)
	}
}

// ---- Apply ----

var fixedNow = func() time.Time { return time.Date(2026, 11, 4, 10, 30, 0, 0, time.UTC) }

func step(t *testing.T, id string) Step {
	t.Helper()
	a, ok := Find(id)
	if !ok {
		t.Fatal(id)
	}
	return Step{Addon: a, Source: a.Source(false)}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// rewrite is a Runner that replaces settings.json with f(old), as `pi install` would.
func rewrite(agent string, f func(old string) string) Runner {
	return func(_ context.Context, _ string, _ io.Writer) error {
		p := SettingsFile(agent)
		b, _ := os.ReadFile(p)
		return os.WriteFile(p, []byte(f(string(b))), 0o644)
	}
}

func TestApplyAddsThePackageKeepsABackupAndTouchesNothingElse(t *testing.T) {
	const before = `{"theme":"dark","defaultModel":"x","packages":["npm:pi-notify",{"source":"npm:foo","skills":["-a"]}],"n":1.50}`
	agent := profile(t, before)
	var ran []string
	run := func(_ context.Context, src string, w io.Writer) error {
		ran = append(ran, src)
		return rewrite(agent, func(old string) string {
			return strings.Replace(old, `"npm:pi-notify",`, `"npm:pi-notify","`+src+`",`, 1)
		})(nil, src, w)
	}
	res, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "memory")})
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || ran[0] != "npm:pi-memory@0.4.2" {
		t.Fatalf("ran %v", ran)
	}
	if want := SettingsFile(agent) + ".creampi-backup-20261104T103000Z"; res.Backup != want {
		t.Fatalf("backup %q, want %q", res.Backup, want)
	}
	if read(t, res.Backup) != before {
		t.Fatal("the backup is not the original, byte for byte")
	}
	if got := read(t, SettingsFile(agent)); !strings.Contains(got, "npm:pi-memory@0.4.2") || !strings.Contains(got, `"theme":"dark"`) {
		t.Fatalf("settings: %s", got)
	}
	if st, _ := os.Stat(res.Backup); st.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", st.Mode().Perm())
	}
}

func TestApplyPutsTheSettingsBackWhenAnotherKeyWasChanged(t *testing.T) {
	const before = `{"theme":"dark","packages":["npm:pi-notify"]}`
	agent := profile(t, before)
	run := rewrite(agent, func(string) string {
		return `{"theme":"light","packages":["npm:pi-notify","npm:pi-lens@4.4.8"]}`
	})
	res, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "lens")})
	if err == nil || !strings.Contains(err.Error(), `"theme" was changed`) || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("expected a rollback error naming the key: %v", err)
	}
	if got := read(t, SettingsFile(agent)); got != before {
		t.Fatalf("settings were not restored: %s", got)
	}
	if len(res.Installed) != 0 {
		t.Errorf("nothing counts as installed after a rollback: %v", res.Installed)
	}
}

func TestApplyPutsTheSettingsBackWhenAnExistingPackageDisappearsOrChanges(t *testing.T) {
	for name, after := range map[string]string{
		"removed":  `{"packages":["npm:pi-lens@4.4.8"]}`,
		"filtered": `{"packages":[{"source":"npm:pi-notify","extensions":[]},"npm:pi-lens@4.4.8"]}`,
		"stranger": `{"packages":["npm:pi-notify","npm:pi-lens@4.4.8","npm:something-else"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			const before = `{"packages":["npm:pi-notify"]}`
			agent := profile(t, before)
			_, err := Apply(context.Background(), Options{AgentDir: agent, Run: rewrite(agent, func(string) string { return after }), Now: fixedNow}, []Step{step(t, "lens")})
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := read(t, SettingsFile(agent)); got != before {
				t.Fatalf("settings were not restored: %s", got)
			}
		})
	}
}

func TestApplyNeverTouchesSettingsThatAreNotValidJSON(t *testing.T) {
	const broken = `{"packages": [ "npm:pi-notify" `
	agent := profile(t, broken)
	called := false
	run := func(context.Context, string, io.Writer) error { called = true; return nil }
	_, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "lens")})
	if err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("%v", err)
	}
	if called {
		t.Error("pi install must not run against settings creampi cannot check")
	}
	if read(t, SettingsFile(agent)) != broken {
		t.Error("the broken file was modified")
	}
	if m, _ := filepath.Glob(SettingsFile(agent) + ".creampi-backup-*"); len(m) != 0 {
		t.Errorf("no backup is needed when nothing runs: %v", m)
	}
}

func TestApplyHandlesAProfileWithNoSettingsFileYet(t *testing.T) {
	agent := profile(t, "")
	res, err := Apply(context.Background(), Options{AgentDir: agent, Now: fixedNow,
		Run: rewrite(agent, func(string) string { return `{"packages":["npm:pi-lens@4.4.8"]}` })}, []Step{step(t, "lens")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Backup != "" {
		t.Errorf("there was nothing to back up: %q", res.Backup)
	}
	// and a bad install into a fresh profile leaves it as it was: without a settings file
	agent2 := profile(t, "")
	_, err = Apply(context.Background(), Options{AgentDir: agent2, Now: fixedNow,
		Run: rewrite(agent2, func(string) string { return `{"theme":"x","packages":["npm:pi-lens@4.4.8"]}` })}, []Step{step(t, "lens")})
	if err == nil {
		t.Fatal("expected a rollback")
	}
	if _, serr := os.Stat(SettingsFile(agent2)); serr == nil {
		t.Error("the settings file that did not exist before should be gone again")
	}
}

func TestApplyReportsAFailedInstallAndLeavesCleanSettingsAlone(t *testing.T) {
	const before = `{"packages":["npm:pi-notify"]}`
	agent := profile(t, before)
	run := func(context.Context, string, io.Writer) error { return errors.New("npm exploded") }
	_, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "lens")})
	if err == nil || !strings.Contains(err.Error(), "npm exploded") {
		t.Fatalf("%v", err)
	}
	if read(t, SettingsFile(agent)) != before {
		t.Error("settings changed")
	}
}

func TestApplyStopsAtTheFirstBadStepAndKeepsTheGoodOnes(t *testing.T) {
	const before = `{"packages":[]}`
	agent := profile(t, before)
	n := 0
	run := func(_ context.Context, src string, _ io.Writer) error {
		n++
		p := SettingsFile(agent)
		if n == 1 {
			return os.WriteFile(p, []byte(`{"packages":["`+src+`"]}`), 0o644)
		}
		return os.WriteFile(p, []byte(`{"theme":"oops","packages":["npm:pi-lens@4.4.8","`+src+`"]}`), 0o644)
	}
	res, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "lens"), step(t, "memory")})
	if err == nil {
		t.Fatal("expected the second install to be rejected")
	}
	if len(res.Installed) != 1 || res.Installed[0] != "npm:pi-lens@4.4.8" {
		t.Errorf("installed: %v", res.Installed)
	}
	// the rollback restores the settings from before the whole command, which is the safe state
	if read(t, SettingsFile(agent)) != before {
		t.Error("settings were not restored to the original")
	}
}

func TestApplyKeepsTheFileMode(t *testing.T) {
	agent := profile(t, `{"packages":[]}`)
	p := SettingsFile(agent)
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	run := rewrite(agent, func(string) string { return `{"x":1,"packages":["npm:pi-lens@4.4.8"]}` })
	if _, err := Apply(context.Background(), Options{AgentDir: agent, Run: run, Now: fixedNow}, []Step{step(t, "lens")}); err == nil {
		t.Fatal("expected a rollback")
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Errorf("mode after restore %v, want 0640", st.Mode().Perm())
	}
}

func TestApplyWithNothingToDoDoesNothing(t *testing.T) {
	agent := profile(t, `{"packages":[]}`)
	res, err := Apply(context.Background(), Options{AgentDir: agent, Now: fixedNow},
		[]Step{{Addon: Catalog()[0], Skip: "already installed"}})
	if err != nil || res.Backup != "" || len(res.Installed) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if m, _ := filepath.Glob(SettingsFile(agent) + ".creampi-backup-*"); len(m) != 0 {
		t.Errorf("a no-op must not leave backups: %v", m)
	}
}
