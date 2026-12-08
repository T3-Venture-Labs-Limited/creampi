package guide

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
)

func facts() Facts {
	return Facts{Version: "0.2.0", Commit: "abc1234", Addons: addons.Catalog()}
}

func TestTheSkillIsWrittenForThisBuildNamingItsVersionTrackerAndEveryOptionalExtension(t *testing.T) {
	text, err := Skill(facts())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# creampi 0.2.0 (abc1234)", "`" + DefaultTracker + "`"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, a := range addons.Catalog() {
		if !strings.Contains(text, "`"+a.ID+"`") {
			t.Errorf("the optional extension %s is not in the skill", a.ID)
		}
	}
	if !strings.Contains(strings.ReplaceAll(text, "\n", " "), "name: creampi") {
		t.Error("the skill is named creampi")
	}
	golden.RequireEqual(t, []byte(text))
}

func TestAnotherTrackerIsNamedInsteadOfTheOfficialOne(t *testing.T) {
	f := facts()
	f.Tracker = "someone/creampi-fork/"
	text, err := Skill(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "`someone/creampi-fork`") || strings.Contains(text, DefaultTracker) {
		t.Error("the tracker is a build setting with the official repository as its default")
	}
	if !strings.Contains(text, "https://github.com/someone/creampi-fork/issues/new") {
		t.Error("the link uses it too")
	}
}

func TestTheSkillStaysUnderEightKilobytes(t *testing.T) {
	text, err := Skill(facts())
	if err != nil || len(text) > MaxSize {
		t.Fatalf("%d bytes: %v", len(text), err)
	}
	t.Logf("%d bytes", len(text))
}

func TestTheSkillSaysWhatTheSpecRequires(t *testing.T) {
	text, _ := Skill(facts())
	flat := strings.Join(strings.Fields(text), " ")
	for name, want := range map[string]string{
		"cannot press keys":           "You cannot press creampi's keys",
		"updating packages":           "`/update`, then `/reload`",
		"outside changes need reload": "takes effect only after `/reload` or a restart",
		"creampi update":              "`git pull && ./scripts/install.sh`",
		"dry run first":               "show the user the result of `--dry-run` first",
		"install command":             "creampi extensions install NAME --profile PROFILE",
		"context":                     "`/context`: what fills the model's context",
		"health":                      "`/health`: what is broken or wasteful",
		"memory":                      "`/memory`: the memory files",
		"opening":                     "opens the file or link under the cursor",
		"jumps":                       "`]` `[` jump between prompts and answers",
		"outline":                     "`gO` opens an outline",
		"yes after agreement":         "run it again with `--yes`",
		"no bare pi update":           "Never run a bare `pi update`",
		"gh signed in":                "`gh auth status`",
		"skills places":               "~/.agents/skills/",
		"switch off":                  "`u` user, `p` project, `o` this session",
		"settings by hand":            "keep the file valid JSON and keep every key you do not change",
		"profiles":                    "creampi profiles add NAME",
		"credential":                  "`request_secret` tool",
		"never in the chat":           "never ask for one in the chat",
		"state folder":                "off limits",
		"shell tool":                  "with the `shell` tool, not `bash`",
		"pi's problem":                "If plain `pi` shows it too, it is Pi's",
		"whole draft":                 "Show the user the **whole draft**",
		"yes first":                   "only after the user says yes",
		"gh":                          "gh issue create --repo",
		"a link without gh":           "/issues/new?labels=bug&title=TITLE&body=BODY",
		"the user runs the log":       "ask the user to run `creampi doctor --report --log` themselves",
		"nothing private":             "No credentials, environment values, session or file contents",
		"report command":              "what `creampi doctor --report` prints",
		"profile only if known":       "(with `--profile PROFILE` only if you know it)",
		"looks for an existing issue": "search `" + DefaultTracker + "`'s issues, open and closed",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("%s: the skill lacks %q", name, want)
		}
	}
}

func TestTheDraftHeadingsAreTheBugTemplatesHeadings(t *testing.T) {
	b, err := os.ReadFile("../../.github/ISSUE_TEMPLATE/bug_report.md")
	if err != nil {
		t.Skip(err)
	}
	var in []string
	for _, m := range regexp.MustCompile(`(?m)^\*\*(.+?)\*\*`).FindAllStringSubmatch(string(b), -1) {
		in = append(in, m[1])
	}
	text, _ := Skill(facts())
	for _, h := range BugHeadings {
		found := false
		for _, t2 := range in {
			found = found || strings.HasPrefix(t2, h)
		}
		if !found {
			t.Errorf("the bug template has no heading for %q (it has %q)", h, in)
		}
		if !strings.Contains(text, "**"+h+"**") {
			t.Errorf("the skill's draft heading %q is missing", h)
		}
	}
}

func TestWriteMakesThePrivateFilesAndKeepsOneFolderPerVersion(t *testing.T) {
	data := t.TempDir()
	dir, err := Write(data, facts())
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(data, "skills", "0.2.0") {
		t.Errorf("dir %q", dir)
	}
	skill := filepath.Join(dir, "creampi", "SKILL.md")
	if st, err := os.Stat(skill); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file is 0600: %v %v", st, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "creampi")); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("the folder is 0700: %v %v", st, err)
	}
	// the skill path holds exactly one skill
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "creampi" {
		t.Errorf("%v", ents)
	}
	// another version keeps its own text, and writing again replaces this one's
	other := facts()
	other.Version = "0.3.0-dev"
	if d2, err := Write(data, other); err != nil || d2 == dir {
		t.Fatalf("%q %v", d2, err)
	}
	if err := os.WriteFile(skill, []byte("OLD-MARKER-XYZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(data, facts()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(skill); strings.Contains(string(b), "OLD-MARKER-XYZ") {
		t.Error("a start writes the text of the running build again")
	}
	if _, err := os.Stat(filepath.Join(data, "skills", "0.3.0-dev", "creampi", "SKILL.md")); err != nil {
		t.Errorf("the other build's skill is untouched: %v", err)
	}
	for _, v := range []string{"../escape", "a/b", ".hidden", ""} {
		if d := Dir(data, v); filepath.Dir(d) != filepath.Join(data, "skills") || strings.HasPrefix(filepath.Base(d), ".") {
			t.Errorf("version %q gives %q: one plain folder under skills", v, d)
		}
	}
}
