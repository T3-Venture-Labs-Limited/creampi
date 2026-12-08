package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type env struct {
	agent, project string
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newEnv makes an agent dir and a project, trusts the project, and writes the
// two settings files.
func newEnv(t *testing.T, user, project string) (*env, *Set) {
	t.Helper()
	e := &env{agent: t.TempDir(), project: t.TempDir()}
	put(t, filepath.Join(e.agent, "trust.json"), `{"`+e.project+`": true}`)
	if user != "" {
		put(t, filepath.Join(e.agent, "settings.json"), user)
	}
	if project != "" {
		put(t, filepath.Join(e.project, ".pi", "settings.json"), project)
	}
	return e, Load(e.agent, e.project)
}

func TestScalarProjectOverridesUserAndShowsTheShadowedValue(t *testing.T) {
	_, s := newEnv(t, `{"steeringMode":"all"}`, `{"steeringMode":"one-at-a-time"}`)
	v := s.Get("steeringMode")
	if v.String() != "one-at-a-time" || v.Source.Layer != Project || len(v.Shadowed) != 1 || v.Shadowed[0].Layer != User {
		t.Fatalf("%+v", v)
	}
}

func TestUserValueDefaultAndUnsetKeys(t *testing.T) {
	_, s := newEnv(t, `{"followUpMode":"all"}`, ``)
	if v := s.Get("followUpMode"); v.String() != "all" || v.Source.Layer != User {
		t.Fatalf("%+v", v)
	}
	if v := s.Get("steeringMode"); v.String() != "one-at-a-time" || v.Source.Layer != Default {
		t.Fatalf("default: %+v", v)
	}
	if v := s.Get("compaction.enabled"); !v.Bool() || v.Source.Layer != Default {
		t.Fatalf("nested default: %+v", v)
	}
	if v := s.Get("defaultModel"); v.Found {
		t.Fatalf("a key without a default must be absent: %+v", v)
	}
}

func TestNestedObjectsMergeKeyByKey(t *testing.T) {
	_, s := newEnv(t,
		`{"compaction":{"enabled":true,"reserveTokens":1000,"keepRecentTokens":5000}}`,
		`{"compaction":{"reserveTokens":2000}}`)
	if v := s.Get("compaction.reserveTokens"); v.Int() != 2000 || v.Source.Layer != Project {
		t.Fatalf("%+v", v)
	}
	if v := s.Get("compaction.keepRecentTokens"); v.Int() != 5000 || v.Source.Layer != User {
		t.Fatalf("the user leaf must survive a project object: %+v", v)
	}
	if v := s.Get("compaction.enabled"); !v.Bool() || v.Source.Layer != User {
		t.Fatalf("%+v", v)
	}
	kids := s.Object("compaction")
	got := map[string]Layer{}
	for _, k := range kids {
		got[k.Key] = k.Source.Layer
	}
	want := map[string]Layer{"enabled": User, "reserveTokens": Project, "keepRecentTokens": User}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v want %v", got, want)
	}
}

func TestDefaultToolsDeltaVersusReplace(t *testing.T) {
	cases := []struct {
		name, user, project string
		want                []string
		replaced            bool
	}{
		{"defaults", ``, ``, []string{"read", "bash", "edit", "write"}, false},
		{"user delta adds", `{"defaultTools":["+codemode"]}`, ``, []string{"read", "bash", "edit", "write", "codemode"}, false},
		{"user plain replaces", `{"defaultTools":["read","grep"]}`, ``, []string{"read", "grep"}, false},
		{"project delta over user plain", `{"defaultTools":["read","grep"]}`, `{"defaultTools":["+bash","-grep"]}`, []string{"read", "bash"}, false},
		{"project plain replaces user", `{"defaultTools":["read","grep"]}`, `{"defaultTools":["ls"]}`, []string{"ls"}, true},
		{"project delta over the defaults", ``, `{"defaultTools":["-bash","+powershell","+grep"]}`, []string{"read", "edit", "write", "powershell", "grep"}, false},
		{"empty disables all", `{"defaultTools":[]}`, ``, []string{}, false},
		{"plain then deltas in one list", ``, `{"defaultTools":["read","+grep","-read"]}`, []string{"grep"}, true},
	}
	for _, c := range cases {
		_, s := newEnv(t, c.user, c.project)
		got := s.Tools()
		if !reflect.DeepEqual(got.Tools, c.want) || got.Replaced != c.replaced {
			t.Errorf("%s: got %v replaced=%v, want %v replaced=%v", c.name, got.Tools, got.Replaced, c.want, c.replaced)
		}
	}
}

func TestToolsRemovedNeedsARestart(t *testing.T) {
	if got := ToolsRemovedSince([]string{"read", "bash", "edit"}, []string{"read", "grep"}); !reflect.DeepEqual(got, []string{"bash", "edit"}) {
		t.Fatal(got)
	}
	if got := ToolsRemovedSince([]string{"read"}, []string{"read", "grep"}); len(got) != 0 {
		t.Fatalf("adding a tool must not need a restart: %v", got)
	}
}

func TestResourceArraysCombine(t *testing.T) {
	_, s := newEnv(t, `{"skills":["+a","-b"],"extensions":["x"]}`, `{"skills":["!c*"]}`)
	var got []string
	for _, e := range s.Resources("skills") {
		got = append(got, string(e.Source.Layer)+":"+e.Value)
	}
	want := []string{"user:+a", "user:-b", "project:!c*"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if len(s.Resources("extensions")) != 1 || len(s.Resources("prompts")) != 0 {
		t.Fatal("other arrays")
	}
}

func TestAgentDirOnlyAndGlobalOnlyKeysIgnoreTheProject(t *testing.T) {
	_, s := newEnv(t,
		`{"defaultProjectTrust":"ask","httpProxy":"http://u","cacheWarming":"idle"}`,
		`{"defaultProjectTrust":"always","httpProxy":"http://evil","cacheWarming":"off"}`)
	for key, want := range map[string]string{"defaultProjectTrust": "ask", "httpProxy": "http://u", "cacheWarming": "idle"} {
		v := s.Get(key)
		if v.String() != want || v.Source.Layer != User {
			t.Errorf("%s: %+v", key, v)
		}
		if !s.ProjectIgnored(key) {
			t.Errorf("%s: the ignored project value is not reported", key)
		}
	}
	if s.ProjectIgnored("steeringMode") {
		t.Fatal("an ordinary key is not ignored")
	}
}

func TestUntrustedProjectContributesNothing(t *testing.T) {
	agent, project := t.TempDir(), t.TempDir()
	put(t, filepath.Join(agent, "settings.json"), `{"steeringMode":"all"}`)
	put(t, filepath.Join(project, ".pi", "settings.json"), `{"steeringMode":"one-at-a-time","skills":["+evil"]}`)
	s := Load(agent, project) // no trust decision
	if s.ProjectTrusted() {
		t.Fatal("trusted without a decision")
	}
	if v := s.Get("steeringMode"); v.String() != "all" || v.Source.Layer != User {
		t.Fatalf("%+v", v)
	}
	if len(s.Resources("skills")) != 0 {
		t.Fatal("untrusted project resources were used")
	}
	put(t, filepath.Join(agent, "trust.json"), `{"`+project+`": false}`)
	if s2 := Load(agent, project); s2.ProjectTrusted() || s2.Get("steeringMode").Source.Layer == Project {
		t.Fatal("an explicit distrust was ignored")
	}
}

func TestSessionLayerWinsAndStaysOutOfFiles(t *testing.T) {
	e, s := newEnv(t, `{"defaultThinkingLevel":"low"}`, `{"defaultThinkingLevel":"high"}`)
	s.SetSession("defaultThinkingLevel", "off")
	v := s.Get("defaultThinkingLevel")
	if v.String() != "off" || v.Source.Layer != Session || len(v.Shadowed) != 2 {
		t.Fatalf("%+v", v)
	}
	s.SetSession("defaultThinkingLevel", nil)
	if s.Get("defaultThinkingLevel").Source.Layer != Project {
		t.Fatal("removing the session value should expose the project's")
	}
	b, _ := os.ReadFile(filepath.Join(e.agent, "settings.json"))
	if string(b) != `{"defaultThinkingLevel":"low"}` {
		t.Fatal("a session value reached a file")
	}
}

func TestBrokenFileIsReportedAndContributesNothing(t *testing.T) {
	_, s := newEnv(t, `{"steeringMode": "all",`, ``)
	if s.ParseError(User) == nil {
		t.Fatal("no parse error")
	}
	if v := s.Get("steeringMode"); v.Source.Layer != Default {
		t.Fatalf("a broken file must not be read: %+v", v)
	}
	_, s = newEnv(t, `[1,2]`, ``)
	if s.ParseError(User) == nil {
		t.Fatal("a non-object must be an error")
	}
}

func TestMissingFilesAreEmptyLayers(t *testing.T) {
	s := Load(t.TempDir(), t.TempDir())
	if s.ParseError(User) != nil || s.Get("steeringMode").Source.Layer != Default {
		t.Fatal("missing user file")
	}
	if s := Load(t.TempDir(), ""); s.ProjectFile() != "" || s.ProjectTrusted() {
		t.Fatal("no project")
	}
}

func TestPackageIdentity(t *testing.T) {
	base := "/agent"
	cases := map[string]string{
		"npm:pi-lens":               "npm:pi-lens",
		"npm:pi-lens@4.4.3":         "npm:pi-lens",
		"npm:@ff-labs/pi-fff@1.2.0": "npm:@ff-labs/pi-fff",
		"npm:@ff-labs/pi-fff":       "npm:@ff-labs/pi-fff",
		"git:github.com/a/b@v1":     "git:github.com/a/b@v1",
		"https://github.com/a/b":    "https://github.com/a/b",
		"/abs/path/pkg":             "/abs/path/pkg",
		"../rel/pkg":                "/rel/pkg",
		"./pkg/../pkg":              "/agent/pkg",
	}
	for in, want := range cases {
		if got := Identity(in, base); got != want {
			t.Errorf("Identity(%q) = %q want %q", in, got, want)
		}
	}
}

func TestProjectEntryReplacesUnlessAutoloadFalse(t *testing.T) {
	_, s := newEnv(t,
		`{"packages":["npm:alpha@1","npm:beta",{"source":"npm:gamma","extensions":[]}]}`,
		`{"packages":[{"source":"npm:alpha@2","skills":["x"]},{"source":"npm:beta","autoload":false,"skills":["-skills/s/SKILL.md"]},{"source":"npm:gamma","autoload":false,"skills":["!a*"]},"npm:delta"]}`)
	eff := s.EffectivePackages()
	by := map[string]EffectivePackage{}
	for _, e := range eff {
		by[e.Identity] = e
	}
	if len(eff) != 4 {
		t.Fatalf("%d packages", len(eff))
	}
	if a := by["npm:alpha"]; !a.ReplacesUser || a.Delta || a.User == nil || a.Project == nil {
		t.Fatalf("alpha %+v", a)
	}
	if b := by["npm:beta"]; b.ReplacesUser || !b.Delta {
		t.Fatalf("beta %+v", b)
	}
	if d := by["npm:delta"]; d.User != nil || d.Project == nil || d.ReplacesUser || d.Delta {
		t.Fatalf("delta %+v", d)
	}
}

func TestPackageFiltersAcrossLayers(t *testing.T) {
	_, s := newEnv(t,
		`{"packages":[{"source":"npm:gamma","extensions":[]},{"source":"npm:eps","skills":["skills/a/SKILL.md"]}]}`,
		`{"packages":[{"source":"npm:gamma","autoload":false,"skills":["-skills/s/SKILL.md"]},{"source":"npm:eps","autoload":false,"skills":["+skills/b/SKILL.md"]}]}`)
	by := map[string]EffectivePackage{}
	for _, e := range s.EffectivePackages() {
		by[e.Identity] = e
	}
	// the pi-intercom case: a project skill change must keep the user's empty extensions
	g := by["npm:gamma"]
	if ext, ok := g.Filter("extensions"); !ok || len(ext) != 0 {
		t.Fatalf("project narrowing re-enabled extensions: %v %v", ext, ok)
	}
	if sk, ok := g.Filter("skills"); !ok || !reflect.DeepEqual(sk, []string{"-skills/s/SKILL.md"}) {
		t.Fatalf("skills %v %v", sk, ok)
	}
	e := by["npm:eps"]
	if sk, _ := e.Filter("skills"); !reflect.DeepEqual(sk, []string{"skills/a/SKILL.md", "+skills/b/SKILL.md"}) {
		t.Fatalf("a delta of + entries must extend the user's list: %v", sk)
	}
	if _, ok := e.Filter("extensions"); ok {
		t.Fatal("an unset filter means everything")
	}
}

func TestApplyFilterRules(t *testing.T) {
	if got := ApplyFilter([]string{"a"}, true, []string{}); len(got) != 0 {
		t.Fatalf("[] replaces: %v", got)
	}
	if got := ApplyFilter([]string{"a"}, true, []string{"b"}); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("plain replaces: %v", got)
	}
	if got := ApplyFilter(nil, false, []string{"-x"}); !reflect.DeepEqual(got, []string{"-x"}) {
		t.Fatalf("over nothing: %v", got)
	}
	if got := ApplyFilter([]string{"a"}, true, []string{"!legacy*", "-b"}); !reflect.DeepEqual(got, []string{"a", "!legacy*", "-b"}) {
		t.Fatalf("adjust: %v", got)
	}
}

func TestSchemaTableIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Schema() {
		if seen[k.Key] {
			t.Errorf("duplicate %s", k.Key)
		}
		seen[k.Key] = true
		if k.Type == "enum" && len(k.Enum) == 0 {
			t.Errorf("%s: enum without values", k.Key)
		}
	}
	for _, k := range []string{"defaultProjectTrust", "httpProxy"} {
		if !SpecFor(k).AgentOnly {
			t.Errorf("%s must be agent-dir only", k)
		}
	}
	if !SpecFor("cacheWarming").GlobalOnly || SpecFor("steeringMode").Apply != ApplyLive || SpecFor("enabledModels").Apply != ApplyRestart {
		t.Fatal("spec flags")
	}
	if SpecFor("somethingElse").Apply != ApplyReload {
		t.Fatal("unknown keys default to reload")
	}
}

// ---- model patterns (task 2.3) ----

var testModels = []Model{
	{"anthropic", "claude-sonnet-4", "Claude Sonnet 4"},
	{"anthropic", "claude-opus-4", "Claude Opus 4"},
	{"openai", "gpt-5", "GPT-5"},
	{"fake", "fake-1", "fake-1"},
}

func refs(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Model.Ref()+":"+m.How)
	}
	return out
}

func TestModelPatterns(t *testing.T) {
	cases := []struct {
		pattern string
		want    []string
	}{
		{"anthropic/*sonnet*", []string{"anthropic/claude-sonnet-4:glob"}},
		{"ANTHROPIC/*", []string{"anthropic/claude-sonnet-4:glob", "anthropic/claude-opus-4:glob"}},
		{"*opus*:high", []string{"anthropic/claude-opus-4:glob"}},
		{"gpt-5", []string{"openai/gpt-5:exact"}},
		{"openai/gpt-5:medium", []string{"openai/gpt-5:exact"}},
		{"fake/fake-1", []string{"fake/fake-1:exact"}},
		{"sonet", []string{"anthropic/claude-sonnet-4:fuzzy"}},
		{"nothing-like-this", nil},
		{"", nil},
		{"fake-?", []string{"fake/fake-1:glob"}},
	}
	for _, c := range cases {
		if got := refs(MatchModels(c.pattern, testModels)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v want %v", c.pattern, got, c.want)
		}
	}
}

func TestSplitThinking(t *testing.T) {
	for in, want := range map[string][2]string{
		"sonnet:high": {"sonnet", "high"}, "a/b:max": {"a/b", "max"}, "a:b": {"a:b", ""}, "plain": {"plain", ""}, "x:": {"x:", ""},
	} {
		if b, l := SplitThinking(in); b != want[0] || l != want[1] {
			t.Errorf("%q -> %q %q", in, b, l)
		}
	}
	if len(ThinkingLevels()) != 7 {
		t.Fatal("levels")
	}
}

// ---- PlanTool: one tool at a time, read back through Tools() -

func TestPlanToolWritesAMinimalDeltaAndChangesNothingElse(t *testing.T) {
	cases := []struct {
		name, user, project string
		layer               Layer
		tool                string
		want                ToolWant
		wantValue           string // the defaultTools array the layer ends up with; "-" = key removed; "" = no edit
		after               []string
	}{
		{"turn on at user over the defaults", ``, ``, User, "grep", ToolOn, `["+grep"]`, []string{"read", "bash", "edit", "write", "grep"}},
		{"turn off at project over the defaults", ``, ``, Project, "write", ToolOff, `["-write"]`, []string{"read", "bash", "edit"}},
		{"already on: nothing to write", ``, ``, User, "bash", ToolOn, ``, nil},
		{"on then off removes the entry again", `{"defaultTools":["+grep"]}`, ``, User, "grep", ToolOff, `-`, []string{"read", "bash", "edit", "write"}},
		{"reset removes the entry", `{"defaultTools":["+grep","-write"]}`, ``, User, "write", ToolInherit, `["+grep"]`, []string{"read", "bash", "edit", "grep", "write"}},
		{"plain list is edited in place (on)", `{"defaultTools":["read","bash"]}`, ``, User, "ls", ToolOn, `["read","bash","ls"]`, []string{"read", "bash", "ls"}},
		{"plain list is edited in place (off)", `{"defaultTools":["read","bash"]}`, ``, User, "bash", ToolOff, `["read"]`, []string{"read"}},
		{"project delta over a user plain list", `{"defaultTools":["read","grep"]}`, ``, Project, "grep", ToolOff, `["-grep"]`, []string{"read"}},
		{"turning the last plain tool off leaves an explicit empty list", `{"defaultTools":["read"]}`, ``, User, "read", ToolOff, `[]`, []string{}},
	}
	for _, c := range cases {
		_, s := newEnv(t, c.user, c.project)
		edits, err := PlanTool(s, c.layer, c.tool, c.want)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if c.wantValue == "" {
			if len(edits) != 0 {
				t.Errorf("%s: expected no edit, got %+v", c.name, edits)
			}
			continue
		}
		if len(edits) != 1 || edits[0].Key != "defaultTools" || edits[0].Layer != c.layer {
			t.Errorf("%s: %+v", c.name, edits)
			continue
		}
		got := "-"
		if !edits[0].Delete {
			b, _ := json.Marshal(edits[0].Value)
			got = string(b)
		}
		if got != c.wantValue {
			t.Errorf("%s: wrote %s, want %s", c.name, got, c.wantValue)
		}
		sim, err := s.Simulate(edits)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !sameSet(sim.Tools().Tools, c.after) {
			t.Errorf("%s: tools after = %v, want %v", c.name, sim.Tools().Tools, c.after)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}

func TestPlanToolRefusesWhatItCannotDoSafely(t *testing.T) {
	// a project list of plain names replaces the user's selection: turning a user tool "on"
	// at user scope would have no effect, and the read-back catches it
	_, s := newEnv(t, ``, `{"defaultTools":["read"]}`)
	if _, err := PlanTool(s, User, "grep", ToolOn); err == nil {
		t.Error("a project replacement hides the user's choice: the plan must be refused")
	}
	e, s2 := newEnv(t, ``, ``)
	_ = os.Remove(filepath.Join(e.agent, "trust.json"))
	s2 = Load(e.agent, e.project)
	if _, err := PlanTool(s2, Project, "grep", ToolOn); err == nil {
		t.Error("an untrusted project has no project scope")
	}
	for _, bad := range []string{"", "+grep", "-grep", "  "} {
		if _, err := PlanTool(s, User, bad, ToolOn); err == nil {
			t.Errorf("%q is not a tool name", bad)
		}
	}
	if _, err := PlanTool(s, Default, "grep", ToolOn); err == nil {
		t.Error("only user and project scope can be written")
	}
}
