package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/guide"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

func skillMD(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\nbody\n"
}

// skillsRig has a user skill, a project skill and a two-skill package, with Pi
// reporting the ones that should be on as loaded.
func skillsRig(t *testing.T, user, project string) *setRig {
	t.Helper()
	r := newSetRig(t, true, user, project)
	r.m.home = t.TempDir()
	putFile(t, filepath.Join(r.project, ".git", "HEAD"), "ref: refs/heads/main\n") // Pi's walk up for .agents/skills stops at the repo root
	putFile(t, filepath.Join(r.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "a user skill that does a thing"))
	putFile(t, filepath.Join(r.project, ".pi", "skills", "p1", "SKILL.md"), skillMD("p1", "a project skill"))
	pk := filepath.Join(r.agent, "npm", "node_modules", "pk")
	putFile(t, filepath.Join(pk, "package.json"), `{"name":"pk","version":"1.0.0","pi":{"skills":["./skills"]}}`)
	for _, n := range []string{"s1", "s2"} {
		putFile(t, filepath.Join(pk, "skills", n, "SKILL.md"), skillMD(n, "package skill "+n))
	}
	r.m.commands = nil
	r.m.set.set = nil
	return r
}

// loaded tells the model which skills Pi reports as loaded.
func (r *setRig) loaded(paths ...string) {
	r.m.commands = nil
	for _, p := range paths {
		c := pi.Command{Name: "skill:x", Source: "skill"}
		c.SourceInfo.Path = p
		r.m.commands = append(r.m.commands, c)
	}
}

func (r *setRig) openSkills(t *testing.T) {
	t.Helper()
	run(r.m, r.m.openSettings(setSkills))
	if !r.m.set.skillsReady {
		t.Fatal("the skill list was not read")
	}
}

func (r *setRig) selectSkill(t *testing.T, name string) {
	t.Helper()
	for i, s := range r.m.set.skillRows {
		if s.Name == name {
			r.m.dialogs.Top().Cursor = i
			r.m.refreshSettings()
			return
		}
	}
	t.Fatalf("no skill %s", name)
}

func (r *setRig) allLoaded() {
	r.loaded(
		filepath.Join(r.agent, "skills", "u1", "SKILL.md"),
		filepath.Join(r.project, ".pi", "skills", "p1", "SKILL.md"),
		filepath.Join(r.agent, "npm", "node_modules", "pk", "skills", "s1", "SKILL.md"),
		filepath.Join(r.agent, "npm", "node_modules", "pk", "skills", "s2", "SKILL.md"),
	)
}

func TestSkillsTabListsEverySkillWithOriginStateAndCost(t *testing.T) {
	r := skillsRig(t, `{"packages":[{"source":"npm:pk","skills":["-skills/s2/SKILL.md"]}]}`, ``)
	r.loaded(
		filepath.Join(r.agent, "skills", "u1", "SKILL.md"),
		filepath.Join(r.project, ".pi", "skills", "p1", "SKILL.md"),
		filepath.Join(r.agent, "npm", "node_modules", "pk", "skills", "s1", "SKILL.md"),
	)
	r.openSkills(t)
	var rows []string
	for _, it := range r.m.dialogs.Top().Items {
		rows = append(rows, it.Label+" | "+it.Hint)
	}
	text := strings.Join(rows, "\n")
	for _, want := range []string{"✓ u1 | default", "✓ p1", "✓ s1", "× s2 | package filter (user)", "tok"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	r.selectSkill(t, "s2")
	pv := strings.Join(r.m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "package pk") || !strings.Contains(pv, "user: off") || !strings.Contains(pv, "project: inherits") {
		t.Fatalf("preview:\n%s", pv)
	}
}

func TestSkillsTabGolden(t *testing.T) {
	r := skillsRig(t, `{"packages":[{"source":"npm:pk","skills":["-skills/s2/SKILL.md"]}]}`, ``)
	r.loaded(filepath.Join(r.agent, "skills", "u1", "SKILL.md"), filepath.Join(r.agent, "npm", "node_modules", "pk", "skills", "s1", "SKILL.md"))
	r.openSkills(t)
	r.selectSkill(t, "s2")
	txt := r.dialogText(t)
	txt = strings.ReplaceAll(txt, r.agent, "<agent>")
	txt = regexp.MustCompile(`≈\d+ tok`).ReplaceAllString(txt, "≈N tok") // the estimate counts the path, which varies
	txt = regexp.MustCompile(`package pk · .*`).ReplaceAllString(txt, "package pk · <path>")
	txt = strings.ReplaceAll(txt, r.project, "<project>")
	var lines []string
	for _, ln := range strings.Split(txt, "\n") {
		if t2, ok := strings.CutSuffix(ln, "│"); ok && strings.HasPrefix(ln, "│") {
			ln = strings.TrimRight(t2, " ") + " │"
		}
		lines = append(lines, ln)
	}
	golden.RequireEqual(t, []byte(maskPathLines(strings.Join(lines, "\n"))))
}

func TestToggleAtUserScopeWritesTheUserFilterAfterPreview(t *testing.T) {
	r := skillsRig(t, `{"keep":true}`, ``)
	r.allLoaded()
	r.openSkills(t)
	r.selectSkill(t, "u1")
	r.press("enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "skills") {
		t.Fatalf("no preview, picker %q", r.m.picker)
	}
	if strings.Contains(r.userFile(t), "u1") {
		t.Fatal("written before Save")
	}
	r.press("down", "enter")
	got := r.userFile(t)
	if !strings.Contains(got, `-skills/u1/SKILL.md`) || !strings.Contains(got, `"keep":true`) {
		t.Fatalf("file: %s", got)
	}
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "skill u1 off (user)") {
		t.Fatalf("pending %v", r.m.applying.pending)
	}
	if !strings.Contains(screen(r.m), "pending") {
		t.Fatal("no pending footer")
	}
}

func TestToggleAtProjectScopeWritesOnlyTheProjectFile(t *testing.T) {
	r := skillsRig(t, `{"skills":["-skills/u1/SKILL.md"]}`, ``)
	r.loaded()                                                    // u1 is off, so Pi does not load it
	r.m.commands = []pi.Command{{Name: "x", Source: "extension"}} // a non-empty list: Pi's state is known
	r.openSkills(t)
	userBefore := r.userFile(t)
	r.selectSkill(t, "u1")
	r.press("p") // project scope: turn it on there
	r.press("down", "enter")
	if r.userFile(t) != userBefore {
		t.Fatalf("the user file changed: %s", r.userFile(t))
	}
	proj := readStr(t, filepath.Join(r.project, ".pi", "settings.json"))
	if !strings.Contains(proj, "+") || !strings.Contains(proj, "u1/SKILL.md") {
		t.Fatalf("project file: %s", proj)
	}
}

func TestProjectScopeIsRefusedWhenUntrusted(t *testing.T) {
	r := skillsRig(t, ``, ``)
	r.agent = r.m.agentDir
	_ = r
	u := newSetRig(t, false, "", "")
	u.m.home = t.TempDir()
	putFile(t, filepath.Join(u.project, ".git", "HEAD"), "ref: refs/heads/main\n")
	putFile(t, filepath.Join(u.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "d"))
	u.m.commands = []pi.Command{{Name: "x", Source: "extension"}}
	run(u.m, u.m.openSettings(setSkills))
	u.selectSkill(t, "u1")
	u.press("p")
	if u.m.picker == "setsave" || !strings.Contains(u.m.toast, "trusted") {
		t.Fatalf("picker %q toast %q", u.m.picker, u.m.toast)
	}
}

func TestResetRemovesOurEntryAtTheChosenScope(t *testing.T) {
	r := skillsRig(t, `{"skills":["-skills/u1/SKILL.md","-skills/other/SKILL.md"]}`, ``)
	r.m.commands = []pi.Command{{Name: "x", Source: "extension"}}
	r.openSkills(t)
	r.selectSkill(t, "u1")
	r.press("r", "down", "enter")
	got := r.userFile(t)
	if strings.Contains(got, "u1") || !strings.Contains(got, "other") {
		t.Fatalf("file: %s", got)
	}
}

func TestSessionOffNeedsNoApplyAndWritesNoSettings(t *testing.T) {
	r := skillsRig(t, `{}`, ``)
	r.be.canOverride = true
	r.be.file = "/s/one.jsonl"
	r.m.SetStateDir(t.TempDir())
	r.allLoaded()
	r.openSkills(t)
	r.selectSkill(t, "u1")
	before := r.userFile(t)
	r.press("o")
	u1 := filepath.Join(r.agent, "skills", "u1", "SKILL.md")
	if !r.m.skillOff(u1) || len(r.be.overrideCalls) != 1 {
		t.Fatalf("off=%v calls %v", r.m.skillOff(u1), r.be.overrideCalls)
	}
	if r.userFile(t) != before || len(r.m.applying.pending) != 0 {
		t.Fatalf("a session switch wrote a file or needs Apply: pending %v", r.m.applying.pending)
	}
	if !strings.Contains(strings.Join(r.m.dialogs.Top().Preview, "\n"), "session: off") {
		t.Fatalf("preview %v", r.m.dialogs.Top().Preview)
	}
	r.press("o")
	if r.m.skillOff(u1) {
		t.Fatal("did not switch back on")
	}
}

func TestSessionOffRefusesASkillPiDidNotLoad(t *testing.T) {
	r := skillsRig(t, `{"skills":["-skills/u1/SKILL.md"]}`, ``)
	r.be.canOverride = true
	r.m.SetStateDir(t.TempDir())
	r.m.commands = []pi.Command{{Name: "x", Source: "extension"}}
	r.openSkills(t)
	r.selectSkill(t, "u1")
	r.press("o")
	if !strings.Contains(r.m.toast, "loaded skill") || len(r.be.overrideCalls) != 0 {
		t.Fatalf("toast %q calls %v", r.m.toast, r.be.overrideCalls)
	}
}

func TestDisagreementWithPiIsShownWithAQuestionMark(t *testing.T) {
	r := skillsRig(t, `{}`, ``)
	r.m.commands = []pi.Command{{Name: "x", Source: "extension"}} // Pi loaded nothing, although nothing disables u1
	r.openSkills(t)
	r.selectSkill(t, "u1")
	var hint string
	for _, it := range r.m.dialogs.Top().Items {
		if strings.Contains(it.Label, "u1") {
			hint = it.Label + " | " + it.Hint
		}
	}
	if !strings.Contains(hint, "? u1") || !strings.Contains(hint, "| ?") {
		t.Fatalf("%s", hint)
	}
	if !strings.Contains(strings.Join(r.m.dialogs.Top().Preview, "\n"), "Pi says not loaded") {
		t.Fatalf("preview %v", r.m.dialogs.Top().Preview)
	}
}

func TestApplyRereadsTheSkillList(t *testing.T) {
	r := skillsRig(t, `{}`, ``)
	r.allLoaded()
	r.openSkills(t)
	putFile(t, filepath.Join(r.agent, "skills", "newcomer", "SKILL.md"), skillMD("newcomer", "added while open"))
	r.m.addPending("x", settings.ApplyReload)
	r.be.canReload = true
	run(r.m, r.m.applyStart())
	found := false
	for _, s := range r.m.set.skills.Skills {
		if s.Name == "newcomer" {
			found = true
		}
	}
	if !found {
		t.Fatal("Apply did not re-read the skills")
	}
}

func TestCollidingNamesAreMarkedAndExplained(t *testing.T) {
	r := skillsRig(t, `{}`, ``)
	// a project skill with the user skill's name: Pi keeps the first one it finds
	putFile(t, filepath.Join(r.project, ".pi", "skills", "u1dup", "SKILL.md"), skillMD("u1", "same name, other folder"))
	r.m.commands = []pi.Command{{Name: "x", Source: "extension"}}
	r.openSkills(t)
	marked, other := 0, 0
	for i, s := range r.m.set.skillRows {
		if s.Name != "u1" {
			continue
		}
		r.selectSkill(t, "u1")
		r.m.dialogs.Top().Cursor = i
		r.m.refreshSettings()
		pv := strings.Join(r.m.dialogs.Top().Preview, "\n")
		if strings.Contains(selectableLabel(r.m.dialogs.Top().Items, i), "⇄") && strings.Contains(pv, "same name as") && strings.Contains(pv, "Pi keeps the first") {
			marked++
		} else {
			other++
		}
	}
	if marked == 0 {
		t.Fatalf("no colliding skill was marked ⇄ with an explanation (%d unmarked)", other)
	}
}

// Found in the live run: right after saving a skill change the row showed "?",
// although the difference is simply that Apply has not run yet.
func TestASavedSkillChangeWaitingForApplyIsNotShownAsADisagreement(t *testing.T) {
	r := skillsRig(t, `{}`, ``)
	r.allLoaded()
	r.openSkills(t)
	r.selectSkill(t, "u1")
	r.press("enter", "down", "enter") // turn u1 off at user scope; Pi still has it loaded
	var row string
	for _, it := range r.m.dialogs.Top().Items {
		if strings.Contains(it.Label, "u1") {
			row = it.Label + " | " + it.Hint
		}
	}
	if !strings.Contains(row, "… u1") || !strings.Contains(row, "changes at Apply") || strings.Contains(row, "?") {
		t.Fatalf("%s", row)
	}
}

// selectableLabel is the label of the i-th row that can be highlighted (headers do not count).
func selectableLabel(items []dialog.Item, i int) string {
	n := 0
	for _, it := range items {
		if it.Header {
			continue
		}
		if n == i {
			return it.Label
		}
		n++
	}
	return ""
}

func TestExtensionRowsAreGroupedByWhereTheyComeFrom(t *testing.T) {
	r := skillsRig(t, `{"packages":["npm:pk"]}`, ``)
	r.allLoaded()
	r.openSkills(t)
	var heads []string
	for _, it := range r.m.dialogs.Top().Items {
		if it.Header {
			heads = append(heads, it.Label)
		}
	}
	got := strings.Join(heads, "|")
	for _, want := range []string{"user skills (1)", "project skills (1)", "package pk (2)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing group %q in %s", want, got)
		}
	}
}

// Pi's settings do not govern a skill an extension supplies, so the user and project switches cannot act on creampi's
// own skill: the keys say so and write nothing. The session switch still works.
func TestCreampisOwnSkillIgnoresTheSettingsKeysAndPointsToTheSwitch(t *testing.T) {
	r := skillsRig(t, ``, ``)
	own := filepath.Join(guide.DataDir(r.m.home), "skills", "0.2.0", "creampi", "SKILL.md")
	putFile(t, own, skillMD("creampi", "Use when the user asks about creampi"))
	c := pi.Command{Name: "skill:creampi", Source: "skill", Description: "Use when the user asks about creampi"}
	c.SourceInfo.Path = own
	r.allLoaded()
	r.m.commands = append(r.m.commands, c)
	r.openSkills(t)
	r.selectSkill(t, "creampi")
	settingsAt := func() string { b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json")); return string(b) }
	before := settingsAt()
	for _, k := range []string{"u", "p", "enter", "r"} {
		cmd, handled := r.m.skillsKey(k)
		if !handled {
			t.Errorf("%s is not handled", k)
		}
		r.drainCmd(cmd)
		if !strings.Contains(r.m.toast, "Agent guide") {
			t.Errorf("%s: the toast says %q", k, r.m.toast)
		}
		r.m.toast = ""
	}
	if after := settingsAt(); after != before {
		t.Errorf("a settings file changed:\n%s\n->\n%s", before, after)
	}
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, "Agent guide in Appearance") || strings.Contains(pv, "project: inherits") {
		t.Errorf("the details say what governs the skill, not the scopes that do not:\n%s", pv)
	}
	if guide.Own(guide.DataDir(r.m.home), filepath.Join(r.agent, "skills", "u1", "SKILL.md")) {
		t.Error("another skill is not creampi's own")
	}
}
