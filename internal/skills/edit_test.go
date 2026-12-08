package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// apply runs a plan against the files and reloads, so the result is judged by
// reading the settings back, the way the Skills tab will.
func applyPlan(t *testing.T, tr *tree, set *settings.Set, s Skill, layer settings.Layer, want Want) (*settings.Set, Skill) {
	t.Helper()
	edits, err := Plan(set, Options{Home: tr.home, Cwd: tr.project, Set: set}, s, layer, want)
	if err != nil {
		t.Fatalf("plan %s %s: %v", layer, want, err)
	}
	if len(edits) > 0 {
		if err := set.Save(edits, settings.SaveOptions{}); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	set2 := settings.Load(tr.agent, tr.project)
	inv := Discover(Options{Home: tr.home, Cwd: tr.project, Set: set2})
	for _, x := range inv.Skills {
		if x.File == s.File {
			return set2, x
		}
	}
	t.Fatalf("%s vanished", s.Name)
	return nil, Skill{}
}

func find(t *testing.T, tr *tree, set *settings.Set, name string) Skill {
	t.Helper()
	for _, s := range Discover(Options{Home: tr.home, Cwd: tr.project, Set: set}).Skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no skill %s", name)
	return Skill{}
}

func says(set *settings.Set, tr *tree, s Skill, layer settings.Layer) Want {
	return LayerSays(set, Options{Home: tr.home, Cwd: tr.project, Set: set}, s, layer)
}

func TestPlainSkillUserScopeOffOnInherit(t *testing.T) {
	tr, set := newTree(t, `{"keep":1}`, ``)
	put(t, filepath.Join(tr.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "d"))
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "u1")

	set, s = applyPlan(t, tr, set, s, settings.User, Off)
	if s.Enabled || s.Source != "settings (user)" || says(set, tr, s, settings.User) != Off {
		t.Fatalf("off: %+v", s)
	}
	if got := readFile(t, filepath.Join(tr.agent, "settings.json")); !strings.Contains(got, `"-skills/u1/SKILL.md"`) || !strings.Contains(got, `"keep":1`) {
		t.Fatalf("file: %s", got)
	}
	set, s = applyPlan(t, tr, set, s, settings.User, On)
	if !s.Enabled || says(set, tr, s, settings.User) != On {
		t.Fatalf("on: %+v", s)
	}
	set, s = applyPlan(t, tr, set, s, settings.User, Inherit)
	if !s.Enabled || s.Source != "default" || says(set, tr, s, settings.User) != Inherit {
		t.Fatalf("inherit: %+v", s)
	}
	if got := readFile(t, filepath.Join(tr.agent, "settings.json")); strings.Contains(got, `"skills"`) {
		t.Fatalf("an empty skills list was left behind: %s", got)
	}
}

func TestProjectScopeOnOverridesUserOffAndNeverTouchesTheUserFile(t *testing.T) {
	tr, set := newTree(t, `{"skills":["-skills/u1/SKILL.md"]}`, ``)
	put(t, filepath.Join(tr.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "d"))
	set = settings.Load(tr.agent, tr.project)
	userBefore := readFile(t, filepath.Join(tr.agent, "settings.json"))
	s := find(t, tr, set, "u1")
	if s.Enabled {
		t.Fatal("setup: user entry should disable it")
	}
	set, s = applyPlan(t, tr, set, s, settings.Project, On)
	if !s.Enabled || s.Source != "settings (project)" {
		t.Fatalf("%+v", s)
	}
	if readFile(t, filepath.Join(tr.agent, "settings.json")) != userBefore {
		t.Fatal("the user file changed for a project edit")
	}
	if got := readFile(t, filepath.Join(tr.project, ".pi", "settings.json")); !strings.Contains(got, "+") || !strings.Contains(got, "u1/SKILL.md") {
		t.Fatalf("project file: %s", got)
	}
	_ = set
}

func TestPackageSkillUserScopeAcrossFilterShapes(t *testing.T) {
	cases := []struct {
		name, entry string
	}{
		{"string entry", `"npm:pk"`},
		{"object without filter", `{"source":"npm:pk"}`},
		{"empty list", `{"source":"npm:pk","skills":[]}`},
		{"plus only", `{"source":"npm:pk","skills":["+skills/s3/SKILL.md"]}`},
		{"minus", `{"source":"npm:pk","skills":["-skills/s3/SKILL.md"]}`},
		{"plain include", `{"source":"npm:pk","skills":["skills/s1/SKILL.md","skills/s2/SKILL.md"]}`},
		{"bang glob", `{"source":"npm:pk","skills":["!skills/s2*"]}`},
	}
	for _, c := range cases {
		for _, want := range []Want{On, Off} {
			tr, set := newTree(t, `{"packages":[`+c.entry+`,"npm:other"]}`, ``)
			tr.pkg(t, "pk", "s1", "s2", "s3")
			set = settings.Load(tr.agent, tr.project)
			s := find(t, tr, set, "s2")
			before := byName(Discover(Options{Home: tr.home, Cwd: tr.project, Set: set}))
			_, s2 := applyPlan(t, tr, set, s, settings.User, want)
			if s2.Enabled != (want == On) {
				t.Errorf("%s -> %s: enabled=%v", c.name, want, s2.Enabled)
			}
			// the other skills of the package keep their state
			set2 := settings.Load(tr.agent, tr.project)
			after := byName(Discover(Options{Home: tr.home, Cwd: tr.project, Set: set2}))
			for _, other := range []string{"s1", "s3"} {
				if before[other].Enabled != after[other].Enabled {
					t.Errorf("%s -> %s: %s changed from %v to %v", c.name, want, other, before[other].Enabled, after[other].Enabled)
				}
			}
			// the neighbouring package entry survived in place
			if !strings.Contains(readFile(t, filepath.Join(tr.agent, "settings.json")), `"npm:other"`) {
				t.Errorf("%s: the other package entry was lost", c.name)
			}
		}
	}
}

func TestPackageSkillInheritRemovesOurEntryOnly(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","extensions":[],"skills":["-skills/s2/SKILL.md","-skills/s3/SKILL.md"]}]}`, ``)
	tr.pkg(t, "pk", "s1", "s2", "s3")
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "s2")
	set, s = applyPlan(t, tr, set, s, settings.User, Inherit)
	if !s.Enabled {
		t.Fatalf("%+v", s)
	}
	got := readFile(t, filepath.Join(tr.agent, "settings.json"))
	if !strings.Contains(got, `-skills/s3/SKILL.md`) || strings.Contains(got, `-skills/s2/SKILL.md`) || !strings.Contains(got, `"extensions"`) {
		t.Fatalf("file: %s", got)
	}
	_ = set
}

// the pi-intercom case: the user's entry disables the extensions; a project
// change to a skill must not re-enable them
func TestProjectDeltaForAPackageSkillKeepsTheUsersExtensionsOff(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","extensions":[],"skills":[]}]}`, ``)
	tr.pkg(t, "pk", "s1", "s2")
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "s1")
	if s.Enabled {
		t.Fatal("setup")
	}
	userBefore := readFile(t, filepath.Join(tr.agent, "settings.json"))
	set, s = applyPlan(t, tr, set, s, settings.Project, On)
	if !s.Enabled || s.Source != "package filter (project)" {
		t.Fatalf("%+v", s)
	}
	if readFile(t, filepath.Join(tr.agent, "settings.json")) != userBefore {
		t.Fatal("the user file changed")
	}
	proj := readFile(t, filepath.Join(tr.project, ".pi", "settings.json"))
	if !strings.Contains(proj, `"autoload": false`) && !strings.Contains(proj, `"autoload":false`) {
		t.Fatalf("project entry is not a delta: %s", proj)
	}
	ext, ok := set.EffectivePackages()[0].Filter("extensions")
	if !ok || len(ext) != 0 {
		t.Fatalf("the user's extensions filter was lost: %v %v", ext, ok)
	}
	// s2 stays off (the user's [] still applies to everything not named)
	if find(t, tr, set, "s2").Enabled {
		t.Fatal("the delta turned on a skill it did not name")
	}
}

func TestPlanRefusesWhatItCannotSayExactly(t *testing.T) {
	tr, set := newTree(t, ``, ``)
	put(t, filepath.Join(tr.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "d"))
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "u1")
	if _, err := Plan(set, Options{Home: tr.home, Cwd: tr.project, Set: set}, s, settings.Session, Off); err == nil {
		t.Fatal("session scope is not a file")
	}
	untrusted := &tree{agent: t.TempDir(), project: t.TempDir(), home: t.TempDir()}
	set2 := settings.Load(untrusted.agent, untrusted.project)
	if _, err := Plan(set2, Options{Home: untrusted.home, Cwd: untrusted.project, Set: set2}, s, settings.Project, Off); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("%v", err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Found by the real-Pi check (task 3.3): turning off the only plainly included
// skill rewrote the filter from "only this one" to "everything except it", which
// silently turned the package's other skills on.
func TestTurningOffTheLastPlainIncludeKeepsTheOtherSkillsOff(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","skills":["skills/s3/SKILL.md"]}]}`, ``)
	tr.pkg(t, "pk", "s1", "s2", "s3")
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "s3")
	_, s3 := applyPlan(t, tr, set, s, settings.User, Off)
	if s3.Enabled {
		t.Fatal("s3 should be off")
	}
	set2 := settings.Load(tr.agent, tr.project)
	m := byName(Discover(Options{Home: tr.home, Cwd: tr.project, Set: set2}))
	if m["s1"].Enabled || m["s2"].Enabled {
		t.Fatalf("other skills switched on: s1=%v s2=%v; file: %s", m["s1"].Enabled, m["s2"].Enabled, readFile(t, filepath.Join(tr.agent, "settings.json")))
	}
	if got := readFile(t, filepath.Join(tr.agent, "settings.json")); !strings.Contains(got, `"skills":[]`) {
		t.Fatalf("expected an empty (none) list, got %s", got)
	}
}

func TestPlanRefusesAnEditThatWouldSwitchAnotherSkill(t *testing.T) {
	// a broad glob turns s1 and s2 off; asking to turn ONE on at user scope with a
	// "+path" is fine, but a plan that would flip a neighbour must be refused
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","skills":["!skills/*"]}]}`, ``)
	tr.pkg(t, "pk", "s1", "s2")
	set = settings.Load(tr.agent, tr.project)
	s := find(t, tr, set, "s1")
	_, s1 := applyPlan(t, tr, set, s, settings.User, On)
	if !s1.Enabled {
		t.Fatal("s1 should be on")
	}
	if find(t, tr, settings.Load(tr.agent, tr.project), "s2").Enabled {
		t.Fatal("s2 must stay off")
	}
}
