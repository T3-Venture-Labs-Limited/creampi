package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func agentMD(name, desc string, extra ...string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n" + strings.Join(extra, "") + "---\nYou are " + name + ".\n"
}

type rig struct {
	t                        *testing.T
	home, agent, project, pk string
}

// newRig installs pi-subagents (builtin reviewer and scout), a second package with its own
// agent folder, and a user and project agent folder.
func newRig(t *testing.T, userSettings, projectSettings string, version string) *rig {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	r := &rig{t: t, home: filepath.Join(root, "home"), agent: filepath.Join(root, "home", ".pi", "agent"), project: filepath.Join(root, "work", "proj")}
	r.pk = filepath.Join(r.agent, "npm", "node_modules", "pi-subagents")
	put(t, filepath.Join(r.pk, "package.json"), `{"name":"pi-subagents","version":"`+version+`"}`)
	put(t, filepath.Join(r.pk, "agents", "reviewer.md"), agentMD("reviewer", "builtin reviewer", "model: claude-haiku-4-5\n", "tools: read, grep\n"))
	put(t, filepath.Join(r.pk, "agents", "scout.md"), agentMD("scout", "builtin scout"))
	put(t, filepath.Join(r.pk, "agents", "review.chain.md"), "---\nname: review\n---\nsteps\n")
	other := filepath.Join(r.agent, "npm", "node_modules", "extra-agents")
	put(t, filepath.Join(other, "package.json"), `{"name":"extra-agents","version":"1.0.0","pi-subagents":{"agents":["./defs"]}}`)
	put(t, filepath.Join(other, "defs", "planner.md"), agentMD("scout", "package scout", "package: code-analysis\n"))
	put(t, filepath.Join(r.agent, "settings.json"), strings.Replace(userSettings, "%PKGS%", `"npm:pi-subagents","npm:extra-agents"`, 1))
	if projectSettings != "" {
		put(t, filepath.Join(r.project, ".pi", "settings.json"), projectSettings)
		put(t, filepath.Join(r.agent, "trust.json"), `{"`+r.project+`": true}`)
	}
	return r
}

func (r *rig) set() *settings.Set { return settings.Load(r.agent, r.project) }

func (r *rig) discover() Result {
	return Discover(Options{Home: r.home, AgentDir: r.agent, Cwd: r.project, Set: r.set(), Environ: []string{"HOME=" + r.home}})
}

func find(res Result, name string) (Agent, bool) {
	for _, a := range res.Agents {
		if a.Name == name {
			return a, true
		}
	}
	return Agent{}, false
}

const baseSettings = `{"packages":[%PKGS%]}`

func TestAgentsAreFoundFromEverySourceInPiSubagentsOrderAndTheHigherOneWins(t *testing.T) {
	r := newRig(t, baseSettings, `{}`, "0.73.1")
	put(t, filepath.Join(r.agent, "agents", "reviewer.md"), agentMD("reviewer", "user reviewer"))
	put(t, filepath.Join(r.project, ".pi", "agents", "worker.md"), agentMD("worker", "project worker"))
	put(t, filepath.Join(r.home, ".agents", "legacy.md"), agentMD("legacy", "legacy user agent"))
	res := r.discover()
	if !res.Installed || res.Version != "0.73.1" {
		t.Fatalf("%+v", res)
	}
	want := map[string]string{
		"reviewer": "user", "scout": "builtin", "code-analysis.scout": "package", "worker": "project", "legacy": "user",
	}
	for name, src := range want {
		if a, ok := find(res, name); !ok || a.Source != src {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if _, ok := find(res, "review"); ok {
		t.Error("a .chain.md file is a chain, not an agent")
	}
	rv, _ := find(res, "reviewer")
	if rv.Description != "user reviewer" || len(rv.Shadowed) != 1 || !strings.HasSuffix(rv.Shadowed[0], "pi-subagents/agents/reviewer.md") {
		t.Fatalf("the user reviewer hides the builtin one: %+v", rv)
	}
}

func TestAProjectAgentBeatsAUserAgentOfTheSameNameButOnlyInATrustedProject(t *testing.T) {
	r := newRig(t, baseSettings, `{}`, "0.73.1")
	put(t, filepath.Join(r.agent, "agents", "worker.md"), agentMD("worker", "user worker"))
	put(t, filepath.Join(r.project, ".pi", "agents", "worker.md"), agentMD("worker", "project worker"))
	if a, _ := find(r.discover(), "worker"); a.Source != "project" || a.Description != "project worker" {
		t.Fatalf("trusted: %+v", a)
	}
	if err := os.Remove(filepath.Join(r.agent, "trust.json")); err != nil {
		t.Fatal(err)
	}
	if a, _ := find(r.discover(), "worker"); a.Source != "user" {
		t.Fatalf("an untrusted project's agents are not used: %+v", a)
	}
}

func TestScanDirsAndExcludedDirsAreHonoured(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"agentScanDirs":["~/shared/*/agents"],"agentExcludeDirs":["~/shared/old"]}}`, ``, "0.73.1")
	put(t, filepath.Join(r.home, "shared", "team", "agents", "a.md"), agentMD("teamer", "from a scan dir"))
	put(t, filepath.Join(r.home, "shared", "old", "agents", "b.md"), agentMD("gone", "excluded"))
	put(t, filepath.Join(r.home, ".agents", "deep", "nested", "c.md"), agentMD("nested", "found recursively"))
	put(t, filepath.Join(r.home, ".agents", ".hidden", "d.md"), agentMD("hidden", "in a dot folder"))
	res := r.discover()
	for _, n := range []string{"teamer", "nested"} {
		if _, ok := find(res, n); !ok {
			t.Errorf("%s not found", n)
		}
	}
	for _, n := range []string{"gone", "hidden"} {
		if _, ok := find(res, n); ok {
			t.Errorf("%s should not be found", n)
		}
	}
}

func TestWithoutPiSubagentsNothingIsListedAndItIsSaid(t *testing.T) {
	r := newRig(t, `{"packages":[]}`, ``, "0.73.1")
	if res := r.discover(); res.Installed || len(res.Agents) != 0 {
		t.Fatalf("%+v", res)
	}
}

// ---- the frontmatter parser ----

func TestFrontmatterListsAcceptCommasAndBlockItemsAndKeepPositions(t *testing.T) {
	text := "---\n# a comment\nname: scout\ndescription: >\n  folded over\n  two lines\ntools:\n  - read\n  - mcp:github/search\nexcludeTools: bash, \"write\"\nmodel: \"claude-haiku-4-5\"\nmemory:\n  scope: project\n  path: scout\nasync: true # trailing\n---\nBody here.\n"
	d := ParseDoc(text)
	if v, _ := d.Scalar("description"); v != "folded over two lines" {
		t.Errorf("folded: %q", v)
	}
	if l, _ := d.List("tools"); strings.Join(l, "|") != "read|mcp:github/search" {
		t.Errorf("block list: %v", l)
	}
	if l, _ := d.List("excludeTools"); strings.Join(l, "|") != "bash|write" {
		t.Errorf("comma list: %v", l)
	}
	if v, _ := d.Scalar("model"); v != "claude-haiku-4-5" {
		t.Errorf("quoted: %q", v)
	}
	if v, _ := d.Scalar("async"); v != "true" {
		t.Errorf("trailing comment: %q", v)
	}
	mem, _ := d.Find("memory")
	if len(mem.Block) != 2 || d.Lines[mem.First] != "memory:" || d.Lines[mem.End-1] != "  path: scout" {
		t.Errorf("memory block %+v", mem)
	}
	if d.Body != "Body here." || d.Open != 0 || d.Lines[d.Close] != "---" {
		t.Errorf("body %q close %d", d.Body, d.Close)
	}
	tools, _ := d.Find("tools")
	if d.Lines[tools.First] != "tools:" || tools.End-tools.First != 3 {
		t.Errorf("tools lines [%d,%d)", tools.First, tools.End)
	}
	if got := ParseDoc("no frontmatter\nat all\n"); len(got.Entries) != 0 || got.Open != -1 {
		t.Errorf("%+v", got)
	}
	if got := ParseDoc("---\nname: x\nnever closed\n"); len(got.Entries) != 0 {
		t.Errorf("an unclosed block has no entries: %+v", got)
	}
}

// ---- effective values with provenance ----

func fieldOf(fs []Field, key string) Field {
	for _, f := range fs {
		if f.Key == key {
			return f
		}
	}
	return Field{}
}

func TestEachFieldSaysWhereItsValueComesFromAndWhatAnOverrideReplaced(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"openai/gpt-5.6-luna","tools":["read"],"inheritSkills":true}}}}`,
		`{"subagents":{"agentOverrides":{"reviewer":{"model":"anthropic/claude-opus-5-5"}}}}`, "0.73.1")
	set := r.set()
	a, _ := find(r.discover(), "reviewer")
	fs := Effective(a, LoadOverrides(set, "reviewer"), "0.73.1")

	m := fieldOf(fs, "model")
	if m.Value != "anthropic/claude-opus-5-5" || m.Source != FromProject || !m.Overridden || m.FileValue != "claude-haiku-4-5" {
		t.Errorf("model (project beats user beats file): %+v", m)
	}
	tl := fieldOf(fs, "tools")
	if tl.Value != "read" || tl.Source != FromUser || tl.FileValue != "read, grep" || !tl.Overridden {
		t.Errorf("tools: %+v", tl)
	}
	if is := fieldOf(fs, "inheritSkills"); is.Value != "true" || is.Source != FromUser || is.Overridden {
		t.Errorf("inheritSkills: the file did not say, so nothing was replaced: %+v", is)
	}
	if d := fieldOf(fs, "description"); d.Value != "builtin reviewer" || d.Source != FromFile {
		t.Errorf("description: %+v", d)
	}
	if p := fieldOf(fs, "systemPromptMode"); p.Value != "replace" || p.Source != FromDefault || p.Set {
		t.Errorf("a default is not a stated value: %+v", p)
	}
	if o := fieldOf(fs, "excludeTools"); o.Value != "not set" || o.Source != FromDefault {
		t.Errorf("excludeTools: %+v", o)
	}
}

func TestAnUntrustedProjectsOverridesAreIgnoredAndFalseMeansCleared(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":false}}}}`, `{"subagents":{"agentOverrides":{"reviewer":{"model":"x/y"}}}}`, "0.73.1")
	if err := os.Remove(filepath.Join(r.agent, "trust.json")); err != nil {
		t.Fatal(err)
	}
	a, _ := find(r.discover(), "reviewer")
	m := fieldOf(Effective(a, LoadOverrides(r.set(), "reviewer"), "0.73.1"), "model")
	if m.Value != "cleared" || m.Source != FromUser {
		t.Fatalf("%+v", m)
	}
}

func TestOverrideFieldsFollowTheInstalledVersion(t *testing.T) {
	old, now := OverrideFields("0.73.1"), OverrideFields("0.79.0")
	has := func(l []string, k string) bool {
		for _, x := range l {
			if x == k {
				return true
			}
		}
		return false
	}
	for _, k := range []string{"model", "tools", "excludeTools", "extensions", "allowNestedSubagents", "systemPrompt", "disabled"} {
		if !has(old, k) || !has(now, k) {
			t.Errorf("%s is an override at both versions", k)
		}
	}
	for _, k := range []string{"async", "timeoutMs", "toolTimeoutMs", "maxSubagentDepth", "memory", "aliases"} {
		if has(old, k) || has(now, k) {
			t.Errorf("%s lives only in the file", k)
		}
	}
	if has(old, "advertise") || !has(now, "advertise") || !has(OverrideFields("0.90.0"), "advertise") || !has(OverrideFields(""), "advertise") {
		t.Error("advertise became an override in 0.79.0; unknown or newer versions use the newest list")
	}
	if CanOverride("0.73.1", "async") || !CanOverride("0.73.1", "model") {
		t.Error("CanOverride")
	}
}

func TestTheModelAllowListCombinesTheGlobalAndThePerAgentList(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"modelScope":{"enforce":true,"strict":true,"allow":["inherit","openai/gpt-5-*"],"agents":{"worker":{"allow":["openai-codex/gpt-5.6-luna"]}}}}}`, ``, "0.73.1")
	w := ScopeFor(r.set(), "worker").Text()
	if !strings.Contains(w, "all agents: inherit, openai/gpt-5-*") || !strings.Contains(w, "this agent: openai-codex/gpt-5.6-luna") || !strings.Contains(w, "enforced, strict") {
		t.Fatalf("%s", w)
	}
	if o := ScopeFor(r.set(), "scout").Text(); strings.Contains(o, "this agent") {
		t.Fatalf("%s", o)
	}
	if none := (ScopeFor(newRig(t, baseSettings, ``, "0.73.1").set(), "scout")).Text(); none != "any model" {
		t.Fatalf("%q", none)
	}
}

func TestFalseClearsATextFieldButIsAnOrdinaryBooleanForASwitch(t *testing.T) {
	r := newRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"inheritSkills":false,"allowNestedSubagents":false,"tools":false}}}}`, ``, "0.73.1")
	a, _ := find(r.discover(), "reviewer")
	fs := Effective(a, LoadOverrides(r.set(), "reviewer"), "0.73.1")
	if f := fieldOf(fs, "inheritSkills"); f.Value != "false" || f.Source != FromUser {
		t.Errorf("a switch set to false: %+v", f)
	}
	if f := fieldOf(fs, "tools"); f.Value != "cleared" {
		t.Errorf("a list set to false is cleared: %+v", f)
	}
}

// Found against the real machine: ~/.agents holds skills (each SKILL.md has name: and
// description: like an agent), and a project under the home folder must not walk up into it.
func TestSkillsUnderDotAgentsAreNotAgentsAndTheProjectWalkStopsAtHome(t *testing.T) {
	r := newRig(t, baseSettings, ``, "0.73.1")
	put(t, filepath.Join(r.home, ".agents", "skills", "find-skills", "SKILL.md"), agentMD("find-skills", "a skill"))
	put(t, filepath.Join(r.home, ".agents", "skills", "hyperframes", "rules", "r.md"), agentMD("rule-one", "a rule file"))
	put(t, filepath.Join(r.home, ".pi", "agents", "outside.md"), agentMD("outside", "~/.pi/agents is not scanned"))
	if err := os.MkdirAll(filepath.Join(r.home, "work", "repo", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.project = filepath.Join(r.home, "work", "repo", "sub") // under home; no project folder of its own
	res := r.discover()
	for _, n := range []string{"find-skills", "rule-one", "outside"} {
		if _, ok := find(res, n); ok {
			t.Errorf("%s must not be listed as an agent", n)
		}
	}
	if len(res.Agents) != 3 { // the two builtins and the package one
		var names []string
		for _, a := range res.Agents {
			names = append(names, a.Name+"("+a.Source+")")
		}
		t.Fatalf("expected only reviewer, scout and the package agent: %v", names)
	}
	// a skill folder inside a real project's .agents is skipped too, but its agents are found
	repo := filepath.Join(r.home, "work", "repo")
	put(t, filepath.Join(repo, ".agents", "skills", "s", "SKILL.md"), agentMD("proj-skill", "skill"))
	put(t, filepath.Join(repo, ".agents", "legacy-agent.md"), agentMD("legacy-agent", "a project agent"))
	put(t, filepath.Join(repo, ".git", "HEAD"), "x")
	put(t, filepath.Join(repo, ".pi", "settings.json"), `{}`)
	put(t, filepath.Join(r.agent, "trust.json"), `{"`+repo+`": true}`)
	r.project = repo
	res = r.discover()
	if _, ok := find(res, "proj-skill"); ok {
		t.Error("a skill in the project's .agents/skills is not an agent")
	}
	if a, ok := find(res, "legacy-agent"); !ok || a.Source != "project" {
		t.Errorf("%+v", a)
	}
}

// Found against the live profile: a settings.json that lists pi-subagents by folder path
// (not "npm:pi-subagents") was reported as not installed.
func TestPiSubagentsListedByFolderPathIsStillFound(t *testing.T) {
	r := newRig(t, `{"packages":["`+"%PATH%"+`"]}`, "", "0.73.1")
	put(t, filepath.Join(r.agent, "settings.json"), `{"packages":["`+r.pk+`"]}`)
	res := r.discover()
	if !res.Installed || res.Version != "0.73.1" || len(res.Agents) != 2 {
		t.Fatalf("installed %v version %q agents %d", res.Installed, res.Version, len(res.Agents))
	}
	put(t, filepath.Join(r.agent, "settings.json"), `{"packages":["`+filepath.Join(r.agent, "npm", "node_modules", "extra-agents")+`"]}`)
	if r.discover().Installed {
		t.Fatal("a folder package that is not pi-subagents must not count")
	}
}
