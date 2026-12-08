package skills

import (
	"path/filepath"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// The tree and the expectations are what Pi 1.3.0 did with the same files, measured against a real Pi:
// the names in want are exactly the skills its get_commands reported.
func TestUnderAgentsSkillsAFolderWithoutSkillMdLoadsEveryMarkdownFileWithADescription(t *testing.T) {
	tr, set := newTree(t, "", "")
	s := filepath.Join(tr.home, ".agents", "skills")
	put(t, filepath.Join(s, "a-skill", "SKILL.md"), skillMD("a-skill", "A"))
	put(t, filepath.Join(s, "a-skill", "other.md"), skillMD("a-sibling", "not loaded: its folder is a skill"))
	put(t, filepath.Join(s, "a-skill", "refs", "n.md"), skillMD("a-nested", "not loaded"))
	put(t, filepath.Join(s, "b-dir", "b.md"), skillMD("b-root", "B"))
	put(t, filepath.Join(s, "c-dir", "sub", "c.md"), skillMD("c-nested", "C"))
	put(t, filepath.Join(s, "c-dir", "sub", "deeper", "d.md"), skillMD("c-deeper", "C deeper"))
	put(t, filepath.Join(s, "d.md"), skillMD("d-rootfile", "not loaded: loose files in the root are ignored here"))
	put(t, filepath.Join(s, "e-dir", "e.md"), "---\nname: e-nodesc\n---\nx\n")
	put(t, filepath.Join(s, "f-dir", "f-file.md"), "---\ndescription: F no name\n---\nx\n")
	put(t, filepath.Join(s, "g-dir", "inner", "SKILL.md"), skillMD("g-inner", "G"))
	put(t, filepath.Join(s, "g-dir", "sib.md"), skillMD("g-sib", "G sibling"))
	put(t, filepath.Join(s, "h-dir", "SKILL.md.disabled"), skillMD("h-disabled", "H"))
	put(t, filepath.Join(s, "h-dir", "references", "r.md"), skillMD("h-ref", "H ref"))
	put(t, filepath.Join(s, "i-dir", "README.md"), "plain readme\n")
	put(t, filepath.Join(s, "j-dir", "SKILL.template.md"), skillMD("j-template", "J"))
	put(t, filepath.Join(s, "j-dir", "SKILL.md.disabled"), "")
	put(t, filepath.Join(s, "k-dir", "node_modules", "x", "y.md"), skillMD("k-modules", "never"))

	got := map[string]bool{}
	for _, sk := range tr.discover(set).Skills {
		got[sk.Name] = true
	}
	want := []string{"a-skill", "b-root", "c-deeper", "c-nested", "f-dir", "g-inner", "g-sib", "h-ref", "j-template"}
	for _, n := range want {
		if !got[n] {
			t.Errorf("%s is loaded by Pi and missing here", n)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want exactly %v", got, want)
	}
}

func TestUnderAnAgentFoldersSkillsOnlyLooseRootFilesAreStandalone(t *testing.T) {
	tr, set := newTree(t, "", "")
	s := filepath.Join(tr.agent, "skills")
	put(t, filepath.Join(s, "a-skill", "SKILL.md"), skillMD("a-skill", "A"))
	put(t, filepath.Join(s, "d.md"), skillMD("d-rootfile", "D"))
	put(t, filepath.Join(s, "b-dir", "b.md"), skillMD("b-root", "not loaded here"))
	put(t, filepath.Join(s, "c-dir", "sub", "c.md"), skillMD("c-nested", "not loaded here"))
	put(t, filepath.Join(s, "g-dir", "inner", "SKILL.md"), skillMD("g-inner", "G"))
	got := map[string]bool{}
	for _, sk := range tr.discover(set).Skills {
		got[sk.Name] = true
	}
	for _, n := range []string{"a-skill", "d-rootfile", "g-inner"} {
		if !got[n] {
			t.Errorf("%s missing", n)
		}
	}
	if got["b-root"] || got["c-nested"] || len(got) != 3 {
		t.Errorf("%v", got)
	}
}

func TestADisabledSkillsReferenceFilesAreListedBecausePiLoadsThemAsSkills(t *testing.T) {
	tr, set := newTree(t, "", "")
	s := filepath.Join(tr.home, ".agents", "skills", "langfuse")
	put(t, filepath.Join(s, "SKILL.md.disabled"), skillMD("langfuse", "the parent, switched off by renaming"))
	for _, n := range []string{"ci-cd", "cli", "error-analysis"} {
		put(t, filepath.Join(s, "references", n+".md"), skillMD("langfuse-"+n, "reference "+n))
	}
	inv := tr.discover(set)
	by := byName(inv)
	if _, ok := by["langfuse"]; ok {
		t.Error("the renamed parent is not a skill")
	}
	for _, n := range []string{"langfuse-ci-cd", "langfuse-cli", "langfuse-error-analysis"} {
		sk, ok := by[n]
		if !ok || sk.Origin.Kind != "agents-user" || !sk.Enabled {
			t.Errorf("%s: %+v", n, sk)
		}
	}
}

func TestASkillPiHasLoadedThatTheScanMissedIsListedAndNotLostFromTheWindow(t *testing.T) {
	tr, set := newTree(t, "", "")
	put(t, filepath.Join(tr.agent, "skills", "known", "SKILL.md"), skillMD("known", "K"))
	inv := tr.discover(set)
	odd := filepath.Join(tr.home, "somewhere", "unusual", "thing.md")
	put(t, odd, skillMD("thing", "T"))
	cmds := []pi.Command{
		skillCmd("skill:known", filepath.Join(tr.agent, "skills", "known", "SKILL.md")),
		skillCmd("skill:thing", odd),
		{Name: "review", Source: "prompt"},
	}
	inv.MarkLoaded(cmds, true)
	by := byName(inv)
	th, ok := by["thing"]
	if !ok {
		t.Fatal("a skill Pi loaded is not in the list")
	}
	if !th.Loaded || !th.Effective() || th.Origin.Kind != "pi" || th.Origin.Label() != "loaded by Pi" || th.File != odd {
		t.Errorf("%+v", th)
	}
	if by["known"].Disagree || len(inv.Skills) != 2 {
		t.Errorf("a skill the scan found is not duplicated: %d skills, known=%+v", len(inv.Skills), by["known"])
	}
	// Pi's list unknown: nothing is invented
	inv2 := tr.discover(set)
	inv2.MarkLoaded(cmds, false)
	if len(inv2.Skills) != 1 {
		t.Errorf("without Pi's list nothing is added: %d", len(inv2.Skills))
	}
}

func skillCmd(name, path string) pi.Command {
	c := pi.Command{Name: name, Source: "skill"}
	c.SourceInfo.Path = path
	return c
}
