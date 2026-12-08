package skills

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// extPkg makes a package with extensions a.ts, b.ts, c.ts and skills s1, s2.
func extPkg(t *testing.T, tr *tree) (exts, skls []Item) {
	t.Helper()
	dir := filepath.Join(tr.agent, "npm", "node_modules", "pk")
	put(t, filepath.Join(dir, "package.json"), `{"name":"pk","version":"2.0.0","pi":{"extensions":["./extensions"],"skills":["./skills"]}}`)
	for _, n := range []string{"a", "b", "c"} {
		put(t, filepath.Join(dir, "extensions", n+".ts"), "export default function () {}\n")
		exts = append(exts, Item{File: filepath.Join(dir, "extensions", n+".ts"), Base: dir})
	}
	for _, n := range []string{"s1", "s2"} {
		put(t, filepath.Join(dir, "skills", n, "SKILL.md"), skillMD(n, "d"))
		skls = append(skls, Item{File: filepath.Join(dir, "skills", n, "SKILL.md"), Base: dir})
	}
	return
}

func states(set *settings.Set, kind string, items []Item) string {
	m := itemStates(set, "npm:pk", kind, items)
	var b strings.Builder
	for _, i := range items {
		if m[i.File] {
			b.WriteString("1")
		} else {
			b.WriteString("0")
		}
	}
	return b.String()
}

func savePlan(t *testing.T, tr *tree, set *settings.Set, edits []settings.Edit, err error) *settings.Set {
	t.Helper()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(edits) > 0 {
		if err := set.Save(edits, settings.SaveOptions{}); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	return settings.Load(tr.agent, tr.project)
}

func TestWholePackageExtensionsOffAndOnAtUserScope(t *testing.T) {
	tr, set := newTree(t, `{"packages":["npm:pk","npm:other"]}`, ``)
	exts, _ := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	e, err := PlanPackageAll(set, "npm:pk", "extensions", exts, settings.User, false)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "000" {
		t.Fatalf("after off: %s", got)
	}
	f := readFile(t, filepath.Join(tr.agent, "settings.json"))
	if !strings.Contains(f, `"extensions":[]`) || !strings.Contains(f, `"npm:other"`) {
		t.Fatalf("file: %s", f)
	}
	e, err = PlanPackageAll(set, "npm:pk", "extensions", exts, settings.User, true)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "111" {
		t.Fatalf("after on: %s", got)
	}
	if f = readFile(t, filepath.Join(tr.agent, "settings.json")); strings.Contains(f, `"extensions"`) {
		t.Fatalf("filter left behind: %s", f)
	}
}

func TestOneExtensionEntryAtUserScope(t *testing.T) {
	tr, set := newTree(t, `{"packages":["npm:pk"]}`, ``)
	exts, _ := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	e, err := PlanPackageItem(set, "npm:pk", "extensions", exts[1], exts, settings.User, Off)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "101" {
		t.Fatalf("%s", got)
	}
	e, err = PlanPackageItem(set, "npm:pk", "extensions", exts[1], exts, settings.User, On)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "111" {
		t.Fatalf("%s", got)
	}
}

// the pi-intercom case from the spec
func TestProjectSkillChangeKeepsTheUsersExtensionsOff(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","extensions":[]}]}`, ``)
	exts, skls := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	e, err := PlanPackageItem(set, "npm:pk", "skills", skls[0], skls, settings.Project, Off)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "000" {
		t.Fatalf("the extensions came back: %s", got)
	}
	if got := states(set, "skills", skls); got != "01" {
		t.Fatalf("skills: %s", got)
	}
	if u := readFile(t, filepath.Join(tr.agent, "settings.json")); !strings.Contains(u, `"extensions":[]`) {
		t.Fatalf("user file: %s", u)
	}
	if p := readFile(t, filepath.Join(tr.project, ".pi", "settings.json")); !strings.Contains(p, "autoload") || strings.Contains(p, `"extensions"`) {
		t.Fatalf("project file: %s", p)
	}
}

func TestProjectWholePackageOffAndOnIsADelta(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","extensions":["extensions/a.ts"]}]}`, ``)
	exts, _ := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	userBefore := readFile(t, filepath.Join(tr.agent, "settings.json"))
	e, err := PlanPackageAll(set, "npm:pk", "extensions", exts, settings.Project, false)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "000" {
		t.Fatalf("off: %s", got)
	}
	e, err = PlanPackageAll(set, "npm:pk", "extensions", exts, settings.Project, true)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "111" {
		t.Fatalf("on: %s", got)
	}
	if readFile(t, filepath.Join(tr.agent, "settings.json")) != userBefore {
		t.Fatal("the user file changed")
	}
}

func TestProjectReplacingEntryIsEditedInPlace(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","extensions":["extensions/a.ts"]}]}`, `{"packages":[{"source":"npm:pk","extensions":["extensions/b.ts"]}]}`)
	exts, _ := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	if got := states(set, "extensions", exts); got != "010" {
		t.Fatalf("setup: %s", got)
	}
	e, err := PlanPackageItem(set, "npm:pk", "extensions", exts[2], exts, settings.Project, On)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "011" {
		t.Fatalf("%s", got)
	}
}

func TestProjectOnlyPackageCannotBeEditedAtUserScope(t *testing.T) {
	tr, set := newTree(t, ``, `{"packages":["npm:pk"]}`)
	exts, _ := extPkg(t, tr)
	set = settings.Load(tr.agent, tr.project)
	if _, err := PlanPackageAll(set, "npm:pk", "extensions", exts, settings.User, false); err == nil {
		t.Fatal("expected a refusal")
	}
	e, err := PlanPackageAll(set, "npm:pk", "extensions", exts, settings.Project, false)
	set = savePlan(t, tr, set, e, err)
	if got := states(set, "extensions", exts); got != "000" {
		t.Fatalf("%s", got)
	}
}
