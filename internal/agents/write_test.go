package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func TestValidateOverrideAcceptsWhatPiSubagentsAcceptsAndRefusesTheRest(t *testing.T) {
	ok := []struct {
		field string
		v     any
	}{
		{"model", "openai/gpt-5.6-luna"}, {"model", false}, {"thinking", "high"}, {"description", "x"}, {"fast", true},
		{"systemPromptMode", "append"}, {"inheritSkills", false}, {"defaultContext", "fork"}, {"defaultContext", false},
		{"acceptanceRole", "writer"}, {"disabled", true}, {"tools", []string{"read", "bash"}}, {"tools", "inherit"}, {"tools", false},
		{"tools", []string{}}, {"excludeTools", []string{"bash"}}, {"skills", false}, {"extensions", []string{}}, {"allowedAgents", []string{"scout"}},
		{"allowNestedSubagents", true}, {"output", "ctx.md"}, {"outputMode", "file-only"}, {"systemPrompt", "You are x."},
	}
	for _, c := range ok {
		if err := ValidateOverride("0.73.1", c.field, c.v); err != nil {
			t.Errorf("%s=%v refused: %v", c.field, c.v, err)
		}
	}
	bad := []struct {
		field string
		v     any
		want  string
	}{
		{"model", 5, "non-empty string"}, {"model", "  ", "non-empty string"}, {"description", false, "non-empty string"},
		{"fast", "yes", "true or false"}, {"systemPromptMode", "prepend", `"append" or "replace"`}, {"defaultContext", "clone", "fresh"},
		{"acceptanceRole", "reader", "read-only"}, {"outputMode", false, "inline"}, {"tools", 3, "list"}, {"tools", []string{"read", " "}, "empty item"},
		{"skills", "a,b", "list"}, {"async", true, "agent file"}, {"timeoutMs", 5, "agent file"}, {"memory", "x", "agent file"},
		{"toolBudget", map[string]any{}, "settings.json"}, {"advertise", true, "agent file"},
	}
	for _, c := range bad {
		err := ValidateOverride("0.73.1", c.field, c.v)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s=%v: %v, want it to say %q", c.field, c.v, err, c.want)
		}
	}
	if err := ValidateOverride("0.79.0", "advertise", true); err != nil {
		t.Errorf("advertise is an override from 0.79.0: %v", err)
	}
}

func TestAnOverrideIsWrittenUnderTheAgentsNameEvenWithADotAndTheRestOfTheFileIsUntouched(t *testing.T) {
	r := newRig(t, "{\n  \"packages\": [%PKGS%],\n  \"theme\": \"dark\"\n}\n", ``, "0.73.1")
	set := r.set()
	e1, err := OverrideEdit("0.73.1", settings.User, "code-analysis.scout", "model", "openai/gpt-5.6-luna")
	if err != nil {
		t.Fatal(err)
	}
	e2, _ := OverrideEdit("0.73.1", settings.User, "reviewer", "tools", []string{"read", "grep"})
	if err := set.Save([]settings.Edit{e1, e2}, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json"))
	got := string(b)
	for _, want := range []string{`"code-analysis.scout":{"model":"openai/gpt-5.6-luna"}`, `"reviewer":{"tools":["read","grep"]}`, `"theme": "dark"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"code-analysis":`) {
		t.Errorf("the dot split the name:\n%s", got)
	}
	// what was written reads back through the same layer, and a bad value never reaches the file
	if m := fieldOf(Effective(Agent{Name: "code-analysis.scout"}, LoadOverrides(r.set(), "code-analysis.scout"), "0.73.1"), "model"); m.Value != "openai/gpt-5.6-luna" || m.Source != FromUser {
		t.Errorf("read back %+v", m)
	}
	if _, err := OverrideEdit("0.73.1", settings.User, "reviewer", "model", 7); err == nil {
		t.Error("a wrong type must be refused before an edit exists")
	}
}

func TestClearingOneFieldAndResettingAnAgentRemoveOnlyWhatTheyShould(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"a/b","tools":["read"]},"scout":{"model":"c/d"}}}}`, ``, "0.73.1")
	set := r.set()
	if err := set.Save([]settings.Edit{ClearOverrideEdit(settings.User, "reviewer", "model")}, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(r.agent, "settings.json"))
	if strings.Contains(string(b), `"model":"a/b"`) || !strings.Contains(string(b), `"tools":["read"]`) || !strings.Contains(string(b), `"model":"c/d"`) {
		t.Fatalf("one field:\n%s", b)
	}
	if err := set.Save([]settings.Edit{ResetEdit(settings.User, "reviewer")}, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(r.agent, "settings.json"))
	if strings.Contains(string(b), "reviewer") || !strings.Contains(string(b), `"scout":{"model":"c/d"}`) {
		t.Fatalf("reset:\n%s", b)
	}
}

// ---- frontmatter edits, exact bytes ----

const sample = "---\n# who this is\nname: scout\ndescription: Fast recon\ntools:\n  - read\n  - grep\nexcludeTools: bash\nmodel: claude-haiku-4-5\nmemory:\n  scope: project\n  path: scout\n---\n\nYou are scout.\n  Keep it short.\n"

func TestSettingOneKeyChangesOnlyThatLine(t *testing.T) {
	got, err := EditFrontmatter(sample, []FMEdit{{Key: "model", Text: "openai/gpt-5.6-luna"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(sample, "model: claude-haiku-4-5", "model: openai/gpt-5.6-luna", 1); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestAddingAKeyGoesBeforeTheClosingRuleAndLeavesBodyAndCommentsAlone(t *testing.T) {
	got, err := EditFrontmatter(sample, []FMEdit{{Key: "async", Text: "true"}})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(sample, "  path: scout\n---\n", "  path: scout\nasync: true\n---\n", 1)
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestAListKeepsItsStyleAndAnEmptyListIsAnExplicitNone(t *testing.T) {
	got, _ := EditFrontmatter(sample, []FMEdit{{Key: "tools", List: []string{"read", "find", "mcp:github/search"}}})
	if want := strings.Replace(sample, "  - read\n  - grep\n", "  - read\n  - find\n  - mcp:github/search\n", 1); got != want {
		t.Fatalf("block list stays a block list:\n%q", got)
	}
	got, _ = EditFrontmatter(sample, []FMEdit{{Key: "excludeTools", List: []string{"bash", "write"}}})
	if want := strings.Replace(sample, "excludeTools: bash\n", "excludeTools: bash, write\n", 1); got != want {
		t.Fatalf("a comma list stays a comma list:\n%q", got)
	}
	got, _ = EditFrontmatter(sample, []FMEdit{{Key: "tools", List: []string{}}})
	if want := strings.Replace(sample, "tools:\n  - read\n  - grep\n", "tools:\n", 1); got != want {
		t.Fatalf("an empty list writes the key empty:\n%q", got)
	}
	if l, ok := ParseDoc(got).List("tools"); !ok || len(l) != 0 {
		t.Fatalf("and it reads back as an empty list: %v %v", l, ok)
	}
}

func TestDeletingAKeyRemovesItsWholeBlockAndNothingElse(t *testing.T) {
	got, _ := EditFrontmatter(sample, []FMEdit{{Key: "memory", Delete: true}, {Key: "tools", Delete: true}, {Key: "nonexistent", Delete: true}})
	want := "---\n# who this is\nname: scout\ndescription: Fast recon\nexcludeTools: bash\nmodel: claude-haiku-4-5\n---\n\nYou are scout.\n  Keep it short.\n"
	if got != want {
		t.Fatalf("got:\n%q", got)
	}
}

func TestValuesThatNeedQuotesAreQuotedAndCRLFFilesStayCRLF(t *testing.T) {
	got, _ := EditFrontmatter(sample, []FMEdit{{Key: "description", Text: "Recon: fast # really"}})
	if !strings.Contains(got, `description: "Recon: fast # really"`) {
		t.Fatalf("%q", got)
	}
	if v, _ := ParseDoc(got).Scalar("description"); v != "Recon: fast # really" {
		t.Fatalf("it reads back: %q", v)
	}
	crlf := strings.ReplaceAll(sample, "\n", "\r\n")
	got, _ = EditFrontmatter(crlf, []FMEdit{{Key: "model", Text: "x/y"}})
	if want := strings.Replace(crlf, "model: claude-haiku-4-5", "model: x/y", 1); got != want || strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("CRLF:\n%q", got)
	}
	if _, err := EditFrontmatter("no frontmatter here\n", []FMEdit{{Key: "x", Text: "y"}}); err == nil {
		t.Fatal("a file without a frontmatter block cannot be edited")
	}
}

func TestEditingSeveralKeysInOneGoKeepsPositionsRight(t *testing.T) {
	got, _ := EditFrontmatter(sample, []FMEdit{
		{Key: "tools", Delete: true}, {Key: "model", Text: "a/b"}, {Key: "timeoutMs", Text: "900000"}, {Key: "memory", Delete: true},
	})
	d := ParseDoc(got)
	if v, _ := d.Scalar("model"); v != "a/b" {
		t.Errorf("model %q", v)
	}
	if v, _ := d.Scalar("timeoutMs"); v != "900000" {
		t.Errorf("timeoutMs %q", v)
	}
	if _, ok := d.Find("tools"); ok {
		t.Error("tools should be gone")
	}
	if d.Body != "You are scout.\n  Keep it short." {
		t.Errorf("body %q", d.Body)
	}
}

// ---- the file itself ----

func TestWriteAgentFileRefusesAFileThatChangedAndKeepsItsMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.md")
	if err := os.WriteFile(p, []byte("one"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := WriteAgentFile(p, "one", "two"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "two" {
		t.Fatalf("%q", b)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", st.Mode())
	}
	if err := os.WriteFile(p, []byte("changed elsewhere"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := WriteAgentFile(p, "two", "three"); !errors.Is(err, ErrChangedOnDisk) {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "changed elsewhere" {
		t.Fatalf("a refused write must not touch the file: %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".creampi-*.tmp")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	// through a symlink, the target is what changes
	target := filepath.Join(dir, "real.md")
	link := filepath.Join(dir, "link.md")
	_ = os.WriteFile(target, []byte("t1"), 0o600)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteAgentFile(link, "t1", "t2"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a file")
	}
	if b, _ := os.ReadFile(target); string(b) != "t2" {
		t.Fatalf("%q", b)
	}
}

func TestEjectCopiesTheBuiltinByteForByteAndNeverOverwrites(t *testing.T) {
	r := newRig(t, baseSettings, `{}`, "0.73.1")
	res := r.discover()
	a, _ := find(res, "scout")
	d := DirsFor(r.set())
	dest, err := Eject(a, settings.User, d)
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := os.ReadFile(a.File)
	got, _ := os.ReadFile(dest)
	if string(orig) != string(got) || dest != filepath.Join(r.agent, "agents", "scout.md") {
		t.Fatalf("dest %s", dest)
	}
	if _, err := Eject(a, settings.User, d); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("a second eject must refuse: %v", err)
	}
	if again, _ := find(r.discover(), "scout"); again.Source != "user" || len(again.Shadowed) == 0 {
		t.Fatalf("the ejected copy now wins: %+v", again)
	}
	pd, err := Eject(a, settings.Project, d)
	if err != nil || pd != filepath.Join(r.project, ".pi", "agents", "scout.md") {
		t.Fatalf("project: %s %v", pd, err)
	}
	u, _ := find(r.discover(), "scout")
	if _, err := Eject(u, settings.User, d); err == nil {
		t.Fatal("an agent that is already your own file is not ejected")
	}
	if err := os.Remove(filepath.Join(r.agent, "trust.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Eject(a, settings.Project, DirsFor(r.set())); err == nil || !strings.Contains(err.Error(), "trusted") {
		t.Fatalf("an untrusted project is refused: %v", err)
	}
}

func TestCreateWritesANewAgentFileAndRefusesBadNamesAndExistingFiles(t *testing.T) {
	r := newRig(t, baseSettings, `{}`, "0.73.1")
	d := DirsFor(r.set())
	p, err := Create(NewAgent{Name: "Security-Review", Description: "Reads diffs: for holes", Model: "openai/gpt-5.6-luna", Tools: []string{"read", "grep"}, Prompt: "You review code for security holes.\n"}, settings.User, d)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := "---\nname: security-review\ndescription: \"Reads diffs: for holes\"\nmodel: openai/gpt-5.6-luna\ntools: read, grep\n---\nYou review code for security holes.\n"
	if string(b) != want || filepath.Base(p) != "security-review.md" {
		t.Fatalf("%s:\n%q", p, b)
	}
	if a, ok := find(r.discover(), "security-review"); !ok || a.Source != "user" || a.Description != "Reads diffs: for holes" {
		t.Fatalf("it is discovered: %+v", a)
	}
	for _, bad := range []NewAgent{{Name: "../evil", Description: "x"}, {Name: "has space", Description: "x"}, {Name: "ok", Description: " "}, {Name: "", Description: "x"}} {
		if _, err := Create(bad, settings.User, d); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if _, err := Create(NewAgent{Name: "security-review", Description: "again"}, settings.User, d); err == nil {
		t.Fatal("an existing file is never overwritten")
	}
}

func TestDeleteRemovesOnlyUserAndProjectAgentFilesInsideTheAgentFolders(t *testing.T) {
	r := newRig(t, baseSettings, `{}`, "0.73.1")
	d := DirsFor(r.set())
	p, _ := Create(NewAgent{Name: "temp", Description: "x"}, settings.User, d)
	a, _ := find(r.discover(), "temp")
	if err := Delete(a, d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("not deleted")
	}
	scout, _ := find(r.discover(), "scout")
	if err := Delete(scout, d); err == nil {
		t.Fatal("a builtin agent cannot be deleted")
	}
	outside := filepath.Join(r.home, "elsewhere.md")
	_ = os.WriteFile(outside, []byte("x"), 0o600)
	if err := Delete(Agent{Name: "x", Source: "user", File: outside}, d); err == nil {
		t.Fatal("a file outside the agent folders must be refused even if it claims to be a user agent")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("it was deleted anyway")
	}
}
