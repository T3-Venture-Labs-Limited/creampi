package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

// profRig is a model running the first of three Pi profiles, whose skills tab can see the other two. A skill called
// shared lives in ~/.agents/skills, so every profile finds it; it is on in the first and third profiles and switched
// off by the second's settings.
type profRig struct {
	*setRig
	home    string
	dirs    map[string]string // profile name to agent folder
	shared  string            // the shared skill's SKILL.md
	project string
}

func skillOpts(home, cwd string, set *settings.Set) skills.Options {
	return skills.Options{Home: home, Cwd: cwd, Set: set}
}

func newProfRig(t *testing.T) *profRig {
	t.Helper()
	home := fixedTemp(t)
	p := &profRig{home: home, dirs: map[string]string{
		"default": filepath.Join(home, ".pi", "agent"),
		"pi-b":    filepath.Join(home, ".pi", "profile-b"),
		"pi-c":    filepath.Join(home, ".pi", "profile-c"),
	}}
	p.project = filepath.Join(home, "work")
	putFile(t, filepath.Join(p.project, ".git", "HEAD"), "ref: refs/heads/main\n")
	p.shared = filepath.Join(home, ".agents", "skills", "shared", "SKILL.md")
	putFile(t, p.shared, skillMD("shared", "a skill every profile finds"))
	for _, d := range p.dirs {
		putFile(t, filepath.Join(d, "settings.json"), "{}\n")
	}
	// the second profile's settings switch the shared skill off, written by the same planner and writer creampi uses
	setB := settings.Load(p.dirs["pi-b"], p.project)
	inv := skills.Discover(skillOpts(home, p.project, setB))
	var sh skills.Skill
	for _, s := range inv.Skills {
		if s.Name == "shared" {
			sh = s
		}
	}
	edits, err := skills.Plan(setB, skillOpts(home, p.project, setB), sh, settings.User, skills.Off)
	if err != nil {
		t.Fatal(err)
	}
	if err := setB.Save(edits, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	be := &fakeBackend{canReload: true}
	m := newModel(be)
	m.Resize(140, 45)
	m.agentDir, m.cwd, m.home = p.dirs["default"], p.project, home
	m.SetProfiles([]ProfileRef{{"default", p.dirs["default"]}, {"pi-b", p.dirs["pi-b"]}, {"pi-c", p.dirs["pi-c"]}})
	m.commands = nil
	p.setRig = &setRig{m: m, be: be, agent: p.dirs["default"], project: p.project}
	putFile(t, filepath.Join(p.project, ".pi", "settings.json"), "{}\n")
	putFile(t, filepath.Join(p.dirs["default"], "trust.json"), `{"`+p.project+`": true}`)
	return p
}

func (p *profRig) open(t *testing.T) {
	t.Helper()
	run(p.m, p.m.openSettings(setSkills))
	if !p.m.set.skillsReady {
		t.Fatal("the skills were not read")
	}
}

func (p *profRig) preview() string { return strings.Join(p.m.dialogs.Top().Preview, "\n") }

func (p *profRig) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(p.dirs[name], "settings.json"))
	return string(b)
}

// ---- 1.1 other profiles ----

func TestTheDetailsListEachProfileWithOnOffOn(t *testing.T) {
	p := newProfRig(t)
	p.open(t)
	p.selectSkill(t, "shared")
	if got := p.preview(); !strings.Contains(got, "profiles: default on · pi-b off · pi-c on") {
		t.Fatalf("on in the first, off in the second, on in the third:\n%s", got)
	}
}

func TestTurningItOnInAnotherProfileWritesOnlyThatProfilesSettingsAfterANamingPrompt(t *testing.T) {
	p := newProfRig(t)
	p.open(t)
	p.selectSkill(t, "shared")
	before := map[string]string{"default": p.read("default"), "pi-c": p.read("pi-c")}
	bBefore := p.read("pi-b")
	p.press("P")
	if p.m.picker != "setenum" {
		t.Fatalf("which profile? picker %q", p.m.picker)
	}
	out := screen(p.m)
	for _, want := range []string{"pi-b · off", "pi-c · on"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list of profiles lacks %q:\n%s", want, out)
		}
	}
	p.press("enter") // the first of the two others: pi-b
	if p.m.picker != "setsave" {
		t.Fatalf("the prompt: picker %q toast %q", p.m.picker, p.m.toast)
	}
	prompt := strings.Join(p.m.dialogs.Top().Preview, "\n") // what the dialog is given: a narrow window wraps it
	if !strings.Contains(prompt, filepath.Join(p.dirs["pi-b"], "settings.json")) || !strings.Contains(prompt, "next reload") {
		t.Fatalf("the prompt names the file and says a profile running elsewhere reloads:\n%s", prompt)
	}
	if p.read("pi-b") != bBefore {
		t.Fatal("written before Save")
	}
	p.press("down", "enter") // Save
	if p.read("pi-b") == bBefore {
		t.Fatal("the second profile's settings did not change")
	}
	if p.read("default") != before["default"] || p.read("pi-c") != before["pi-c"] {
		t.Error("another profile's settings changed")
	}
	if len(p.m.applying.pending) != 0 {
		t.Errorf("nothing is pending for the running profile: %v", p.m.applying.pending)
	}
	// and the skill is on there: read it back the way the tab does
	setB := settings.Load(p.dirs["pi-b"], p.project)
	for _, s := range skills.Discover(skillOpts(p.home, p.project, setB)).Skills {
		if s.Name == "shared" && !s.Effective() {
			t.Error("the skill is still off in the second profile")
		}
	}
}

func TestAProfileWhoseSettingsCannotBeReadIsListedAsUnreadableAndOffersNoChange(t *testing.T) {
	p := newProfRig(t)
	putFile(t, filepath.Join(p.dirs["pi-c"], "settings.json"), "{ not json")
	broken := p.read("pi-c")
	p.open(t)
	p.selectSkill(t, "shared")
	if got := p.preview(); !strings.Contains(got, "pi-c unreadable") {
		t.Fatalf("\n%s", got)
	}
	p.press("P")
	p.press("down", "down") // pi-c is the second of the two others
	p.press("enter")
	if p.m.picker == "setsave" || !strings.Contains(p.m.toast, "pi-c") || !strings.Contains(p.m.toast, "cannot be read") {
		t.Fatalf("picker %q toast %q", p.m.picker, p.m.toast)
	}
	if p.read("pi-c") != broken {
		t.Error("the unreadable file was touched")
	}
}

func TestOpeningTheSkillsTabRunsNoLauncher(t *testing.T) {
	p := newProfRig(t)
	bin := t.TempDir()
	marker := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "pi-evil"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	p.open(t)
	for i := 0; i < 5; i++ {
		p.press("j")
	}
	p.press("P", "esc")
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a launcher script was run")
	}
}

func TestWithOneProfileThereIsNothingAboutProfiles(t *testing.T) {
	p := newProfRig(t)
	p.m.SetProfiles([]ProfileRef{{"default", p.dirs["default"]}})
	p.open(t)
	p.selectSkill(t, "shared")
	if strings.Contains(p.preview(), "profiles:") {
		t.Errorf("no profiles line:\n%s", p.preview())
	}
	if strings.Contains(p.m.dialogs.Top().Help, "P profile") {
		t.Errorf("no key for it in the help: %q", p.m.dialogs.Top().Help)
	}
	p.press("P")
	if p.m.picker == "setenum" || !strings.Contains(p.m.toast, "no other Pi profile") {
		t.Errorf("picker %q toast %q", p.m.picker, p.m.toast)
	}
}

// ---- 1.2 copying ----

func tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			info, _ := d.Info()
			c, _ := os.ReadFile(path)
			b.WriteString(path + info.ModTime().String() + string(c))
		}
		return nil
	})
	return b.String()
}

func TestCopyingASkillFromOneProfileToTheProjectLeavesTheSourceAlone(t *testing.T) {
	p := newProfRig(t)
	only := filepath.Join(p.dirs["pi-b"], "skills", "only-b", "SKILL.md")
	putFile(t, only, skillMD("only-b", "only in the second profile"))
	putFile(t, filepath.Join(filepath.Dir(only), "refs", "a.md"), "reference")
	// the running profile does not find it, so run the tab from the second profile's point of view
	p.m.agentDir = p.dirs["pi-b"]
	p.m.SetProfiles([]ProfileRef{{"default", p.dirs["default"]}, {"pi-b", p.dirs["pi-b"]}})
	p.open(t)
	p.selectSkill(t, "only-b")
	before := tree(t, filepath.Dir(only))
	p.press("C")
	out := screen(p.m)
	if !strings.Contains(out, "this project") || strings.Contains(out, "profile pi-b") {
		t.Fatalf("the destinations: another profile, the project and the shared folder; not where it is:\n%s", out)
	}
	for i := 0; i < 8; i++ { // choose "this project"
		if strings.Contains(strings.Join(p.m.dialogs.Top().Preview, "\n"), "") && p.m.dialogs.Top().Items[p.m.dialogs.Top().Selectable()[p.m.dialogs.Top().Cursor]].Label == "this project" {
			break
		}
		p.press("down")
	}
	p.press("enter")
	if p.m.picker != "skillcopy" {
		t.Fatalf("the question: picker %q toast %q", p.m.picker, p.m.toast)
	}
	q := strings.Join(p.m.dialogs.Top().Preview, "\n")
	for _, want := range []string{"from  ", "only-b", "to    ", filepath.Join(p.project, ".pi", "skills", "only-b"), "becomes part of the repository"} {
		if !strings.Contains(q, want) && !strings.Contains(q, strings.ReplaceAll(want, p.home, "~")) {
			t.Errorf("the question lacks %q:\n%s", want, q)
		}
	}
	if _, err := os.Stat(filepath.Join(p.project, ".pi", "skills", "only-b")); err == nil {
		t.Fatal("copied before the confirmation")
	}
	p.press("down", "enter") // Copy
	if b, err := os.ReadFile(filepath.Join(p.project, ".pi", "skills", "only-b", "SKILL.md")); err != nil || !strings.Contains(string(b), "only in the second profile") {
		t.Fatalf("the copy: %q %v (toast %q)", b, err, p.m.toast)
	}
	if _, err := os.Stat(filepath.Join(p.project, ".pi", "skills", "only-b", "refs", "a.md")); err != nil {
		t.Errorf("the whole folder is copied: %v", err)
	}
	if tree(t, filepath.Dir(only)) != before {
		t.Error("the source changed")
	}
	if !strings.Contains(p.m.toast, "copied only-b") {
		t.Errorf("toast %q", p.m.toast)
	}
}

func TestCopyingToAPlaceThatAlreadyHasTheSkillCopiesNothing(t *testing.T) {
	p := newProfRig(t)
	src := filepath.Join(p.dirs["default"], "skills", "dup", "SKILL.md")
	putFile(t, src, skillMD("dup", "mine"))
	existing := filepath.Join(p.project, ".pi", "skills", "dup", "SKILL.md")
	putFile(t, existing, "THE PROJECTS OWN")
	p.open(t)
	p.selectSkill(t, "dup")
	p.press("C")
	for i := 0; i < 8 && p.m.picker == "setenum"; i++ {
		if p.m.dialogs.Top().Items[p.m.dialogs.Top().Selectable()[p.m.dialogs.Top().Cursor]].Label == "this project" {
			p.press("enter")
			break
		}
		p.press("down")
	}
	if p.m.picker == "skillcopy" || !strings.Contains(p.m.toast, "already has a skill of that name") {
		t.Fatalf("picker %q toast %q", p.m.picker, p.m.toast)
	}
	if b, _ := os.ReadFile(existing); string(b) != "THE PROJECTS OWN" {
		t.Error("the existing skill was overwritten")
	}
}

func TestASingleFileSkillIsNotCopiedAsAFolder(t *testing.T) {
	s := skills.Skill{Name: "loose", File: "/x/loose.md"}
	if _, ok := skillFolder(s); ok {
		t.Error("only a folder with a SKILL.md is a copyable skill")
	}
}

// ---- 1.3 groups ----

// groupRig has a package of nine skills, trusted project, project scope.
func groupRig(t *testing.T) *setRig {
	t.Helper()
	r := newSetRig(t, true, `{"packages":["npm:pk9"]}`, ``)
	r.m.home = fixedTemp(t)
	putFile(t, filepath.Join(r.project, ".git", "HEAD"), "ref: refs/heads/main\n")
	pk := filepath.Join(r.agent, "npm", "node_modules", "pk9")
	putFile(t, filepath.Join(pk, "package.json"), `{"name":"pk9","version":"1.0.0","pi":{"skills":["./skills"]}}`)
	for i := 1; i <= 9; i++ {
		n := fmt.Sprintf("pkg-skill-%d", i)
		putFile(t, filepath.Join(pk, "skills", n, "SKILL.md"), skillMD(n, "a skill of the package"))
	}
	putFile(t, filepath.Join(r.agent, "skills", "solo", "SKILL.md"), skillMD("solo", "not in the package"))
	r.m.commands, r.m.set.set = nil, nil
	r.m.set.scope = settings.Project
	return r
}

func TestNineSkillsOfOnePackageGoOffForTheProjectTogether(t *testing.T) {
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.m.set.scope = settings.Project
	r.selectSkill(t, "pkg-skill-3")
	_, cmd := r.m.Update(keyPress("m"))
	run(r.m, cmd)
	if r.m.picker != "setsave" {
		t.Fatalf("picker %q toast %q", r.m.picker, r.m.toast)
	}
	prompt := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(prompt, "9 skills will be turned off for the project") {
		t.Fatalf("the prompt says how many will change:\n%s", prompt)
	}
	if b, _ := os.ReadFile(filepath.Join(r.project, ".pi", "settings.json")); strings.Contains(string(b), "pkg-skill") {
		t.Fatal("written before Save")
	}
	r.press("down", "enter")
	set := settings.Load(r.agent, r.project)
	off := 0
	for _, s := range skills.Discover(skillOpts(r.m.home, r.project, set)).Skills {
		if strings.HasPrefix(s.Name, "pkg-skill-") && !s.Enabled {
			off++
		}
		if s.Name == "solo" && !s.Enabled {
			t.Error("a skill outside the package was switched")
		}
	}
	if off != 9 {
		t.Fatalf("%d of the nine are off", off)
	}
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "9 skills off (project)") {
		t.Errorf("pending %+v", r.m.applying.pending)
	}
}

func TestEverySkillTheSearchShowsChangesAndNoOther(t *testing.T) {
	r := newSetRig(t, true, `{}`, ``)
	r.m.home = fixedTemp(t)
	putFile(t, filepath.Join(r.project, ".git", "HEAD"), "ref: refs/heads/main\n")
	for i := 1; i <= 6; i++ {
		n := fmt.Sprintf("openspec-%d", i)
		putFile(t, filepath.Join(r.agent, "skills", n, "SKILL.md"), skillMD(n, "an openspec skill"))
	}
	for _, n := range []string{"alpha", "beta", "gamma", "delta", "omega"} {
		putFile(t, filepath.Join(r.agent, "skills", n, "SKILL.md"), skillMD(n, "something else"))
	}
	r.m.commands, r.m.set.set = nil, nil
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "openspec-2")
	searchText(r.m, "openspec")
	r.m.dialogs.Top().Searching = false
	if shown := r.m.shownSkills(); len(shown) != 6 {
		t.Fatalf("the search shows %d skills", len(shown))
	}
	r.selectSkill(t, "openspec-1")
	_, cmd := r.m.Update(keyPress("M"))
	run(r.m, cmd)
	if r.m.picker != "setsave" || !strings.Contains(strings.Join(r.m.dialogs.Top().Preview, "\n"), "6 skills will be turned off for the user") {
		t.Fatalf("picker %q toast %q\n%s", r.m.picker, r.m.toast, screen(r.m))
	}
	r.press("down", "enter")
	set := settings.Load(r.agent, r.project)
	for _, s := range skills.Discover(skillOpts(r.m.home, r.project, set)).Skills {
		isSpec := strings.HasPrefix(s.Name, "openspec-")
		if isSpec == s.Enabled {
			t.Errorf("%s: enabled %v", s.Name, s.Enabled)
		}
	}
}

func TestMWithoutASearchAsksForOneFirst(t *testing.T) {
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "solo")
	_, cmd := r.m.Update(keyPress("M"))
	run(r.m, cmd)
	if r.m.picker == "setsave" || !strings.Contains(r.m.toast, "type a search first") {
		t.Fatalf("picker %q toast %q", r.m.picker, r.m.toast)
	}
}

func TestTheGroupKeysClashWithNothingInTheSkillsTab(t *testing.T) {
	// the keys the Skills window takes before a tab sees them, and the tab's own keys: m and M are in neither
	taken := map[string]string{"]": "scroll", "[": "scroll", "s": "scope", "a": "apply", "j": "move", "k": "move", "g": "first", "G": "last", "h": "tab", "l": "tab", "/": "search",
		"enter": "toggle", "space": "toggle", "u": "user scope", "p": "project scope", "r": "reset", "o": "session", "P": "profile", "C": "copy", "U": "update"}
	for _, k := range []string{"m", "M"} {
		if what, clash := taken[k]; clash {
			t.Errorf("%s clashes with %s", k, what)
		}
	}
	// `a` still applies in the Skills tab, as the footer after a save tells the user
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.m.addPending("something", settings.ApplyReload)
	r.selectSkill(t, "solo")
	r.press("a")
	if !r.m.applying.running && !r.m.applying.waiting && len(r.m.applying.pending) != 0 && r.be.reloads == 0 {
		t.Errorf("a no longer applies in the Skills tab")
	}
}

// ---- 1.4 where a skill is updated from ----

func TestAPackageSkillSaysItsPackageAndInstalledToNewestAndUpdatesIt(t *testing.T) {
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.m.reloadPackages()
	for i := range r.m.pkg.list {
		if r.m.pkg.list[i].Identity != "" {
			r.m.upd.res = map[string]packages.Status{r.m.pkg.list[i].Identity: {Kind: "npm", Latest: "1.3.0", Newer: true}}
		}
	}
	r.m.refreshSettings()
	r.selectSkill(t, "pkg-skill-4")
	pv := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "updated from: package") || !strings.Contains(pv, "→ 1.3.0") {
		t.Fatalf("the details:\n%s", pv)
	}
	ops := fakeRun(t, r, "echo updating\nexit 0\n")
	_, cmd := r.m.Update(keyPress("U"))
	r.drain(t, cmd)
	if len(*ops) != 1 || (*ops)[0] != "pi update npm:pk9" {
		t.Fatalf("U updates that package only: %v", *ops)
	}
}

func TestALooseFolderIsNotTrackedAndUSaysThereIsNothingToUpdateFrom(t *testing.T) {
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "solo")
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, "updated from: not tracked") {
		t.Fatalf("\n%s", pv)
	}
	ops := fakeRun(t, r, "echo x\nexit 0\n")
	_, cmd := r.m.Update(keyPress("U"))
	run(r.m, cmd)
	if len(*ops) != 0 || !strings.Contains(r.m.toast, "no update source") {
		t.Errorf("ops %v toast %q", *ops, r.m.toast)
	}
}

func TestUStillLeavesUMeaningUserScope(t *testing.T) {
	r := groupRig(t)
	run(r.m, r.m.openSettings(setSkills))
	r.m.set.scope = settings.User
	r.selectSkill(t, "solo")
	ops := fakeRun(t, r, "echo x\nexit 0\n")
	r.press("u")
	if r.m.picker != "setsave" || len(*ops) != 0 {
		t.Fatalf("lower-case u switches the skill at the user scope and updates nothing: picker %q ops %v", r.m.picker, *ops)
	}
	if !strings.Contains(screen(r.m), "skills") {
		t.Errorf("the user filter is what is previewed:\n%s", screen(r.m))
	}
}

// gitCheckout makes a skill folder that is a git clone of a local bare repository, with one more commit upstream.
func gitCheckout(t *testing.T, r *setRig) (checkout, upstream string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	upstream = filepath.Join(base, "upstream")
	g := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.email=a@b.c", "-c", "user.name=t", "-c", "init.defaultBranch=main"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(upstream, 0o755); err != nil {
		t.Fatal(err)
	}
	g(upstream, "init", "-q")
	putFile(t, filepath.Join(upstream, "skills", "from-git", "SKILL.md"), skillMD("from-git", "version one"))
	g(upstream, "add", ".")
	g(upstream, "commit", "-q", "-m", "one")
	checkout = filepath.Join(r.m.home, ".agents", "skills", "packrepo")
	g(base, "clone", "-q", upstream, checkout)
	putFile(t, filepath.Join(upstream, "skills", "from-git", "SKILL.md"), skillMD("from-git", "version TWO"))
	g(upstream, "add", ".")
	g(upstream, "commit", "-q", "-m", "two")
	return checkout, upstream
}

func TestASkillInAGitCheckoutIsUpdatedWithPullFfOnlyAfterAConfirmation(t *testing.T) {
	r := newSetRig(t, true, `{}`, ``)
	r.m.home = fixedTemp(t)
	checkout, _ := gitCheckout(t, r)
	r.m.commands, r.m.set.set = nil, nil
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "from-git")
	pv := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "updated from: git checkout") {
		t.Fatalf("\n%s", pv)
	}
	r.press("U")
	if r.m.picker != "skillgit" {
		t.Fatalf("a confirmation first: picker %q toast %q", r.m.picker, r.m.toast)
	}
	q := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(q, "git -C") || !strings.Contains(q, "pull --ff-only") || !strings.Contains(q, "password") {
		t.Errorf("the question shows the command and says it cannot ask for a password:\n%s", q)
	}
	if b, _ := os.ReadFile(filepath.Join(checkout, "skills", "from-git", "SKILL.md")); strings.Contains(string(b), "TWO") {
		t.Fatal("updated before the confirmation")
	}
	r.press("down")
	_, cmd := r.m.Update(keyPress("enter"))
	r.drain(t, cmd)
	if b, _ := os.ReadFile(filepath.Join(checkout, "skills", "from-git", "SKILL.md")); !strings.Contains(string(b), "version TWO") {
		t.Fatalf("the checkout was not brought up to date: %q", b)
	}
	if len(r.m.applying.pending) != 1 {
		t.Errorf("Apply is offered: %+v", r.m.applying.pending)
	}
}

func TestACheckoutWhoseServerAsksForAPasswordFailsWithAMessageInsteadOfWaiting(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	r := newSetRig(t, true, `{}`, ``)
	r.m.home = fixedTemp(t)
	dir := filepath.Join(r.m.home, ".agents", "skills", "private-pack")
	putFile(t, filepath.Join(dir, "skills", "secret-skill", "SKILL.md"), skillMD("secret-skill", "x"))
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", srv.URL + "/repo.git"}, {"-c", "user.email=a@b.c", "-c", "user.name=t", "add", "."}, {"-c", "user.email=a@b.c", "-c", "user.name=t", "commit", "-q", "-m", "x"}, {"branch", "-M", "main"}, {"branch", "--set-upstream-to=origin/main"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		_ = c.Run()
	}
	r.m.commands, r.m.set.set = nil, nil
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "secret-skill")
	r.press("U", "down")
	_, cmd := r.m.Update(keyPress("enter"))
	done := make(chan struct{})
	go func() { r.drain(t, cmd); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the update waited for a password")
	}
	if !strings.HasPrefix(r.m.pkg.status, "failed") {
		t.Errorf("status %q", r.m.pkg.status)
	}
	log := strings.Join(r.m.pkg.log, "\n")
	if !strings.Contains(strings.ToLower(log), "terminal prompts disabled") && !strings.Contains(strings.ToLower(log), "authentication") && !strings.Contains(strings.ToLower(log), "could not read") {
		t.Errorf("git's own message is in the log:\n%s", log)
	}
}

func TestARepositoryAroundTheWholeSkillsFolderDoesNotMakeEachSkillACheckout(t *testing.T) {
	r := newSetRig(t, true, `{}`, ``)
	r.m.home = fixedTemp(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	putFile(t, filepath.Join(r.m.home, ".agents", "skills", "plain", "SKILL.md"), skillMD("plain", "x"))
	_ = exec.Command("git", "-C", filepath.Join(r.m.home, ".agents"), "init", "-q").Run() // a dotfiles repository around everything
	r.m.commands, r.m.set.set = nil, nil
	run(r.m, r.m.openSettings(setSkills))
	r.selectSkill(t, "plain")
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, "updated from: not tracked") {
		t.Errorf("a repository above the skills folder is not the skill's checkout:\n%s", pv)
	}
}

var _ = errors.New
var _ = skillsSortedByName
