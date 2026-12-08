package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skillMD(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n# " + name + "\n"
}

type tree struct {
	agent, project, home string
}

// newTree makes an agent dir, a project (trusted, with a .git), and a home.
func newTree(t *testing.T, userSettings, projectSettings string) (*tree, *settings.Set) {
	t.Helper()
	tr := &tree{agent: t.TempDir(), project: t.TempDir(), home: t.TempDir()}
	put(t, filepath.Join(tr.agent, "trust.json"), `{"`+tr.project+`": true}`)
	if err := os.MkdirAll(filepath.Join(tr.project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if userSettings != "" {
		put(t, filepath.Join(tr.agent, "settings.json"), userSettings)
	}
	if projectSettings != "" {
		put(t, filepath.Join(tr.project, ".pi", "settings.json"), projectSettings)
	}
	return tr, settings.Load(tr.agent, tr.project)
}

func (tr *tree) discover(set *settings.Set) Inventory {
	return Discover(Options{Home: tr.home, Cwd: tr.project, Set: set})
}

func byName(inv Inventory) map[string]Skill {
	m := map[string]Skill{}
	for _, s := range inv.Skills {
		m[s.Name] = s
	}
	return m
}

func names(inv Inventory) []string {
	var out []string
	for _, s := range inv.Skills {
		out = append(out, s.Name)
	}
	sort.Strings(out)
	return out
}

// pkg writes an npm-style package with skills under skills/<name>/SKILL.md.
func (tr *tree) pkg(t *testing.T, name string, skills ...string) {
	t.Helper()
	dir := filepath.Join(tr.agent, "npm", "node_modules", name)
	put(t, filepath.Join(dir, "package.json"), `{"name":"`+name+`","version":"1.0.0","pi":{"skills":["./skills"]}}`)
	for _, s := range skills {
		put(t, filepath.Join(dir, "skills", s, "SKILL.md"), skillMD(s, "does "+s))
	}
}

func TestFrontMatterForms(t *testing.T) {
	cases := []struct {
		in   string
		want Meta
		ok   bool
	}{
		{"---\nname: a\ndescription: plain text\n---\nbody", Meta{Name: "a", Description: "plain text"}, true},
		{"---\nname: \"q\"\ndescription: 'it''s quoted'\n---\n", Meta{Name: "q", Description: "it's quoted"}, true},
		{"---\nname: f\ndescription: >\n  folded over\n  two lines\ndisable-model-invocation: true\n---\n", Meta{Name: "f", Description: "folded over two lines", DisableModelInvocation: true}, true},
		{"---\nname: l\ndescription: |\n  literal\n  lines\n---\n", Meta{Name: "l", Description: "literal\nlines"}, true},
		{"\ufeff---\nname: bom\ndescription: x # comment\n---\n", Meta{Name: "bom", Description: "x"}, true},
		{"no front matter", Meta{}, false},
		{"---\nname: unterminated\n", Meta{}, false},
		{"---\r\nname: crlf\r\ndescription: d\r\n---\r\n", Meta{Name: "crlf", Description: "d"}, true},
	}
	for _, c := range cases {
		got, ok := ParseFrontMatter(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("%q: got %+v ok=%v want %+v ok=%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestTokenEstimateIsAQuarterOfTheCharacters(t *testing.T) {
	if got := Tokens("abcd", "efghijkl", "mnopqrst"); got != 5 {
		t.Fatalf("%d", got)
	}
}

func TestDiscoverFindsEveryLocationAndOrigin(t *testing.T) {
	tr, set := newTree(t, `{"packages":["npm:pkg-a"],"skills":["extra"]}`, `{}`)
	put(t, filepath.Join(tr.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "user skill"))
	put(t, filepath.Join(tr.project, ".pi", "skills", "p1", "SKILL.md"), skillMD("p1", "project skill"))
	put(t, filepath.Join(tr.home, ".agents", "skills", "h1", "SKILL.md"), skillMD("h1", "home agents"))
	put(t, filepath.Join(tr.project, ".agents", "skills", "a1", "SKILL.md"), skillMD("a1", "repo agents"))
	put(t, filepath.Join(tr.agent, "extra", "e1", "SKILL.md"), skillMD("e1", "from settings"))
	tr.pkg(t, "pkg-a", "k1", "k2")
	put(t, filepath.Join(tr.agent, "skills", "bad", "SKILL.md"), "no front matter at all")
	put(t, filepath.Join(tr.agent, "skills", "nodesc", "SKILL.md"), "---\nname: nodesc\n---\n")

	inv := tr.discover(set)
	got := byName(inv)
	want := map[string]string{"u1": "user", "p1": "project", "h1": "agents-user", "a1": "agents-ancestor", "e1": "settings-user", "k1": "package", "k2": "package"}
	if len(got) != len(want) {
		t.Fatalf("found %v", names(inv))
	}
	for n, kind := range want {
		if got[n].Origin.Kind != kind {
			t.Errorf("%s: origin %q want %q", n, got[n].Origin.Kind, kind)
		}
		if !got[n].Enabled || got[n].Source != "default" || !got[n].ModelInvocable || got[n].Tokens <= 0 {
			t.Errorf("%s: %+v", n, got[n])
		}
	}
	if got["k1"].Origin.Label() != "package pkg-a" {
		t.Errorf("label %q", got["k1"].Origin.Label())
	}
}

func TestUntrustedProjectSkillsAreNotListed(t *testing.T) {
	tr := &tree{agent: t.TempDir(), project: t.TempDir(), home: t.TempDir()}
	put(t, filepath.Join(tr.project, ".pi", "skills", "p1", "SKILL.md"), skillMD("p1", "project"))
	if err := os.MkdirAll(filepath.Join(tr.project, ".git"), 0o755); err != nil { // stop the ancestor walk here
		t.Fatal(err)
	}
	set := settings.Load(tr.agent, tr.project)
	if got := names(tr.discover(set)); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestDisableModelInvocationIsRead(t *testing.T) {
	tr, set := newTree(t, ``, ``)
	put(t, filepath.Join(tr.agent, "skills", "manual", "SKILL.md"), "---\nname: manual\ndescription: only by command\ndisable-model-invocation: true\n---\n")
	if s := byName(tr.discover(set))["manual"]; s.ModelInvocable {
		t.Fatal("the model may invoke it")
	}
}

func TestPackageFilterForms(t *testing.T) {
	cases := []struct {
		name   string
		filter string // the package's "skills" value, "" = omitted
		want   map[string]bool
	}{
		{"omitted allows all", ``, map[string]bool{"s1": true, "s2": true, "s3": true}},
		{"empty list none", `"skills": []`, map[string]bool{"s1": false, "s2": false, "s3": false}},
		{"minus path", `"skills": ["-skills/s2/SKILL.md"]`, map[string]bool{"s1": true, "s2": false, "s3": true}},
		{"plus path only keeps the rest", `"skills": ["+skills/s1/SKILL.md"]`, map[string]bool{"s1": true, "s2": true, "s3": true}},
		{"bang glob", `"skills": ["!skills/s[12]/*"]`, map[string]bool{"s1": true, "s2": true, "s3": true}}, // [..] is not a glob feature here
		{"bang star", `"skills": ["!skills/s*"]`, map[string]bool{"s1": false, "s2": false, "s3": false}},
		{"bang then plus", `"skills": ["!skills/*", "+skills/s3/SKILL.md"]`, map[string]bool{"s1": false, "s2": false, "s3": true}},
		{"plain include selects", `"skills": ["skills/s1/SKILL.md"]`, map[string]bool{"s1": true, "s2": false, "s3": false}},
		{"plain glob include", `"skills": ["skills/s*/SKILL.md", "-skills/s3/SKILL.md"]`, map[string]bool{"s1": true, "s2": true, "s3": false}},
		{"folder spelled without the file", `"skills": ["-skills/s2"]`, map[string]bool{"s1": true, "s2": false, "s3": true}},
		{"double star", `"skills": ["!**/s2/**"]`, map[string]bool{"s1": true, "s2": false, "s3": true}},
	}
	for _, c := range cases {
		entry := `{"source":"npm:pk"`
		if c.filter != "" {
			entry += "," + c.filter
		}
		entry += "}"
		tr, set := newTree(t, `{"packages":[`+entry+`]}`, ``)
		tr.pkg(t, "pk", "s1", "s2", "s3")
		got := map[string]bool{}
		for _, s := range tr.discover(set).Skills {
			got[s.Name] = s.Enabled
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestPackageFilterSourceIsNamed(t *testing.T) {
	tr, set := newTree(t, `{"packages":[{"source":"npm:pk","skills":["-skills/langfuse/SKILL.md"]}]}`, ``)
	tr.pkg(t, "pk", "langfuse", "other")
	m := byName(tr.discover(set))
	if m["langfuse"].Enabled || m["langfuse"].Source != "package filter (user)" {
		t.Fatalf("%+v", m["langfuse"])
	}
	if !m["other"].Enabled || m["other"].Source != "default" {
		t.Fatalf("%+v", m["other"])
	}
}

func TestTopLevelSkillsEntriesFilterEverything(t *testing.T) {
	tr, set := newTree(t, `{"skills":["-skills/u2/SKILL.md","!skills/tmp-*","+skills/tmp-keep/SKILL.md"]}`, ``)
	for _, n := range []string{"u1", "u2", "tmp-a", "tmp-keep"} {
		put(t, filepath.Join(tr.agent, "skills", n, "SKILL.md"), skillMD(n, "d"))
	}
	m := byName(tr.discover(set))
	if !m["u1"].Enabled || m["u2"].Enabled || m["tmp-a"].Enabled || !m["tmp-keep"].Enabled {
		t.Fatalf("u1=%v u2=%v tmp-a=%v tmp-keep=%v", m["u1"].Enabled, m["u2"].Enabled, m["tmp-a"].Enabled, m["tmp-keep"].Enabled)
	}
	if m["u2"].Source != "settings (user)" || m["tmp-keep"].Source != "settings (user)" || m["u1"].Source != "default" {
		t.Fatalf("sources: u2 %q keep %q u1 %q", m["u2"].Source, m["tmp-keep"].Source, m["u1"].Source)
	}
}

func TestProjectEntriesDecideAfterUserEntries(t *testing.T) {
	tr, set := newTree(t, `{"skills":["-skills/u1/SKILL.md"]}`, `{"skills":["+../skills/u1/SKILL.md"]}`)
	put(t, filepath.Join(tr.agent, "skills", "u1", "SKILL.md"), skillMD("u1", "d"))
	// the project turns it back on by absolute path (a project entry measures from .pi)
	set2 := settings.Load(tr.agent, tr.project)
	_ = set2
	abs := filepath.Join(tr.agent, "skills", "u1", "SKILL.md")
	put(t, filepath.Join(tr.project, ".pi", "settings.json"), `{"skills":["+`+abs+`"]}`)
	set = settings.Load(tr.agent, tr.project)
	s := byName(tr.discover(set))["u1"]
	if !s.Enabled || s.Source != "settings (project)" {
		t.Fatalf("%+v", s)
	}
}

func TestProjectPackageDeltaNarrowsWithoutReenablingUserFilters(t *testing.T) {
	// the pi-intercom case: the user turned the package's extensions off; a
	// project delta turns one skill off. Skills are judged by the skills filters.
	tr, set := newTree(t,
		`{"packages":[{"source":"npm:pk","extensions":[],"skills":["!skills/old*"]}]}`,
		`{"packages":[{"source":"npm:pk","autoload":false,"skills":["-skills/s2/SKILL.md"]}]}`)
	tr.pkg(t, "pk", "s1", "s2", "oldone")
	m := byName(tr.discover(set))
	if !m["s1"].Enabled || m["s2"].Enabled || m["oldone"].Enabled {
		t.Fatalf("s1=%v s2=%v oldone=%v", m["s1"].Enabled, m["s2"].Enabled, m["oldone"].Enabled)
	}
	if m["s2"].Source != "package filter (project)" || m["oldone"].Source != "package filter (user)" {
		t.Fatalf("sources: s2 %q old %q", m["s2"].Source, m["oldone"].Source)
	}
	ext, ok := set.EffectivePackages()[0].Filter("extensions")
	if !ok || len(ext) != 0 {
		t.Fatalf("the user's empty extensions list was lost: %v %v", ext, ok)
	}
}

func TestProjectReplacingEntryUsesOnlyItsOwnFilter(t *testing.T) {
	tr, set := newTree(t,
		`{"packages":[{"source":"npm:pk","skills":["-skills/s1/SKILL.md"]}]}`,
		`{"packages":[{"source":"npm:pk","skills":["-skills/s2/SKILL.md"]}]}`)
	tr.pkg(t, "pk", "s1", "s2")
	m := byName(tr.discover(set))
	if !m["s1"].Enabled || m["s2"].Enabled {
		t.Fatalf("a replacing project entry must not inherit the user filter: s1=%v s2=%v", m["s1"].Enabled, m["s2"].Enabled)
	}
}

func TestCollisionsKeepTheFirstAndMarkTheRest(t *testing.T) {
	tr, set := newTree(t, ``, ``)
	put(t, filepath.Join(tr.agent, "skills", "dup", "SKILL.md"), skillMD("same-name", "user copy"))
	put(t, filepath.Join(tr.home, ".agents", "skills", "dup", "SKILL.md"), skillMD("same-name", "agents copy"))
	inv := tr.discover(set)
	var firstUser, second Skill
	for _, s := range inv.Skills {
		if s.Origin.Kind == "user" {
			firstUser = s
		} else {
			second = s
		}
	}
	if firstUser.Collision != "" || second.Collision != firstUser.File {
		t.Fatalf("first %+v second %+v", firstUser, second)
	}
}

func cmd(name, path string) pi.Command {
	c := pi.Command{Name: "skill:" + name, Source: "skill"}
	c.SourceInfo.Path = path
	return c
}

func TestMarkLoadedTakesPisStateAndFlagsDisagreement(t *testing.T) {
	tr, set := newTree(t, `{"skills":["-skills/off/SKILL.md"]}`, ``)
	for _, n := range []string{"on", "off", "ghost"} {
		put(t, filepath.Join(tr.agent, "skills", n, "SKILL.md"), skillMD(n, "d"))
	}
	inv := tr.discover(set)
	// Pi loaded "on" (agrees), did not load "off" (agrees), and loaded "off"... no:
	// Pi did NOT load "ghost" although it looks enabled (disagrees)
	inv.MarkLoaded([]pi.Command{cmd("on", filepath.Join(tr.agent, "skills", "on", "SKILL.md"))}, true)
	m := byName(inv)
	if !m["on"].Loaded || m["on"].Disagree || m["on"].Source != "default" {
		t.Fatalf("on: %+v", m["on"])
	}
	if m["off"].Loaded || m["off"].Disagree || m["off"].Source != "settings (user)" {
		t.Fatalf("off: %+v", m["off"])
	}
	if m["ghost"].Loaded || !m["ghost"].Disagree || m["ghost"].Source != "?" || m["ghost"].Effective() {
		t.Fatalf("ghost: %+v", m["ghost"])
	}
	// without Pi's list the computed state is what is shown
	inv2 := tr.discover(set)
	inv2.MarkLoaded(nil, false)
	if m2 := byName(inv2); !m2["ghost"].Effective() || m2["off"].Effective() || m2["ghost"].KnownLoaded {
		t.Fatal("computed fallback")
	}
}

func TestSymlinkedSkillFoldersAreMatchedByRealPath(t *testing.T) {
	tr, set := newTree(t, ``, ``)
	real := filepath.Join(t.TempDir(), "real", "SKILL.md")
	put(t, real, skillMD("linked", "d"))
	if err := os.MkdirAll(filepath.Join(tr.agent, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(real), filepath.Join(tr.agent, "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	inv := tr.discover(set)
	if len(inv.Skills) != 1 {
		t.Fatalf("%v", names(inv))
	}
	inv.MarkLoaded([]pi.Command{cmd("linked", real)}, true)
	if !inv.Skills[0].Loaded {
		t.Fatal("Pi reports the real path; the symlinked skill should match it")
	}
}

func TestGlobConversion(t *testing.T) {
	for g, cases := range map[string]map[string]bool{
		"skills/*":     {"skills/a": true, "skills/a/b": false},
		"skills/**":    {"skills/a/b/c": true},
		"**/s2/**":     {"skills/s2/SKILL.md": true, "s2/x": true, "skills/s3/x": false},
		"skills/s?":    {"skills/s1": true, "skills/s12": false},
		"Skills/LANG*": {"skills/langfuse": true},
		"a.b":          {"a.b": true, "axb": false},
	} {
		re := globToRegexp(g)
		for in, want := range cases {
			if re.MatchString(in) != want {
				t.Errorf("glob %q on %q: want %v", g, in, want)
			}
		}
	}
	_ = strings.ToLower
}

// The outcomes below were recorded from real Pi 1.3.0 (one package with skills
// a, b, c; a user entry; a project entry that either replaces it or, with
// autoload:false, acts as a delta; which skills were loaded). They pin the
// filter model to Pi's behaviour.
func TestProjectPackageEntriesMatchWhatRealPiLoaded(t *testing.T) {
	user := map[string]string{
		"omitted": ``, "none": `,"skills":[]`, "inc-b": `,"skills":["skills/b/SKILL.md"]`, "minus-b": `,"skills":["-skills/b/SKILL.md"]`,
	}
	proj := map[string]string{"!b*": `["!skills/b*"]`, "+a": `["+skills/a/SKILL.md"]`, "-b": `["-skills/b/SKILL.md"]`, "[]": `[]`, "plain a": `["skills/a/SKILL.md"]`}
	type key struct{ user, mode, proj string }
	want := map[key]string{
		{"inc-b", "delta", "!b*"}: "", {"inc-b", "replace", "!b*"}: "ac", {"inc-b", "delta", "+a"}: "ab", {"inc-b", "replace", "+a"}: "abc",
		{"inc-b", "delta", "-b"}: "", {"inc-b", "replace", "-b"}: "ac", {"inc-b", "delta", "[]"}: "b", {"inc-b", "replace", "[]"}: "",
		{"inc-b", "delta", "plain a"}: "ab", {"inc-b", "replace", "plain a"}: "a",
		{"minus-b", "delta", "!b*"}: "ac", {"minus-b", "replace", "!b*"}: "ac", {"minus-b", "delta", "+a"}: "ac", {"minus-b", "replace", "+a"}: "abc",
		{"minus-b", "delta", "-b"}: "ac", {"minus-b", "replace", "-b"}: "ac", {"minus-b", "delta", "[]"}: "ac", {"minus-b", "replace", "[]"}: "",
		{"minus-b", "delta", "plain a"}: "ac", {"minus-b", "replace", "plain a"}: "a",
		{"none", "delta", "!b*"}: "", {"none", "replace", "!b*"}: "ac", {"none", "delta", "+a"}: "a", {"none", "replace", "+a"}: "abc",
		{"none", "delta", "-b"}: "", {"none", "replace", "-b"}: "ac", {"none", "delta", "[]"}: "", {"none", "replace", "[]"}: "",
		{"none", "delta", "plain a"}: "a", {"none", "replace", "plain a"}: "a",
		{"omitted", "delta", "!b*"}: "ac", {"omitted", "replace", "!b*"}: "ac", {"omitted", "delta", "+a"}: "abc", {"omitted", "replace", "+a"}: "abc",
		{"omitted", "delta", "-b"}: "ac", {"omitted", "replace", "-b"}: "ac", {"omitted", "delta", "[]"}: "abc", {"omitted", "replace", "[]"}: "",
		{"omitted", "delta", "plain a"}: "abc", {"omitted", "replace", "plain a"}: "a",
	}
	if len(want) != 40 {
		t.Fatalf("table has %d rows", len(want))
	}
	for k, w := range want {
		auto := `,"autoload":false`
		if k.mode == "replace" {
			auto = ``
		}
		tr, set := newTree(t,
			`{"packages":[{"source":"npm:pk"`+user[k.user]+`}]}`,
			`{"packages":[{"source":"npm:pk"`+auto+`,"skills":`+proj[k.proj]+`}]}`)
		tr.pkg(t, "pk", "a", "b", "c")
		got := ""
		for _, n := range []string{"a", "b", "c"} {
			if byName(tr.discover(set))[n].Enabled {
				got += n
			}
		}
		if got != w {
			t.Errorf("user %-7s project %-7s %-9s: computed %q, real Pi loaded %q", k.user, k.mode, k.proj, got, w)
		}
	}
}

// A skill under ~/.agents/skills turned off by the user's top-level entries: `!glob` names match the
// skill's folder name, and `-skills/<name>/SKILL.md` is relative to ~/.agents, not to the agent
// folder. creampi used to read both wrong, showed such skills as on, and then marked them "?"
// because Pi (correctly) did not load them.
func TestSkillsUnderDotAgentsAreTurnedOffByTheUsersEntries(t *testing.T) {
	tr, _ := newTree(t, `{"skills":["!hyperframes-*","!figma","-skills/parallel-web-search/SKILL.md","-skills/migrate-to-parallel/SKILL.md"]}`, "")
	for _, n := range []string{"hyperframes-core", "hyperframes", "figma", "parallel-web-search", "migrate-to-parallel", "composio"} {
		put(t, filepath.Join(tr.home, ".agents", "skills", n, "SKILL.md"), skillMD(n, "d"))
	}
	set := settings.Load(tr.agent, tr.project)
	got := byName(tr.discover(set))
	for n, want := range map[string]bool{
		"hyperframes-core": false, "figma": false, "parallel-web-search": false, "migrate-to-parallel": false,
		"hyperframes": true, // `!hyperframes-*` does not name it: the dash is part of the pattern
		"composio":    true,
	} {
		if got[n].Enabled != want {
			t.Errorf("%s: enabled = %v, want %v (source %q)", n, got[n].Enabled, want, got[n].Source)
		}
	}
	// and Pi's own list then agrees: nothing is marked "?"
	inv := tr.discover(set)
	var cmds []pi.Command
	for _, n := range []string{"hyperframes", "composio"} {
		cmds = append(cmds, cmd("skill:"+n, filepath.Join(tr.home, ".agents", "skills", n, "SKILL.md")))
	}
	inv.MarkLoaded(cmds, true)
	for _, s := range inv.Skills {
		if s.Disagree {
			t.Errorf("%s is marked as a disagreement although the settings and Pi agree", s.Name)
		}
	}
}

func TestAnEntryForOneAgentSkillDoesNotTurnOffAnotherWithTheSameFolderNameElsewhere(t *testing.T) {
	tr, _ := newTree(t, `{"skills":["-skills/status/SKILL.md"]}`, "")
	put(t, filepath.Join(tr.home, ".agents", "skills", "status", "SKILL.md"), skillMD("status", "d"))
	put(t, filepath.Join(tr.agent, "skills", "other", "SKILL.md"), skillMD("other", "d"))
	got := byName(tr.discover(settings.Load(tr.agent, tr.project)))
	if got["status"].Enabled || !got["other"].Enabled {
		t.Errorf("status %v other %v", got["status"].Enabled, got["other"].Enabled)
	}
}

// ---- copying a skill ----

func putTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func snapshotTree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, _ := d.Info()
		c := ""
		if d.Type().IsRegular() {
			raw, _ := os.ReadFile(p)
			c = string(raw)
		}
		b.WriteString(p + "|" + info.Mode().String() + "|" + info.ModTime().String() + "|" + c + "\n")
		return nil
	})
	return b.String()
}

func TestCopyDirCopiesTheFolderAndLeavesTheSourceUntouched(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "demo"), filepath.Join(t.TempDir(), "skills", "demo")
	putTree(t, src, map[string]string{"SKILL.md": "---\nname: demo\ndescription: d\n---\nbody\n", "refs/notes.md": "notes", "scripts/run.sh": "#!/bin/sh\n"})
	if err := os.Chmod(filepath.Join(src, "scripts", "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, src)
	res, err := CopyDir(src, dst)
	if err != nil || res.Files != 3 || len(res.Skipped) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := snapshotTree(t, dst); strings.ReplaceAll(strings.ReplaceAll(got, dst, "X"), "|"+"", "|") == "" {
		t.Fatal("nothing copied")
	}
	for p, want := range map[string]string{"SKILL.md": "---\nname: demo\ndescription: d\n---\nbody\n", "refs/notes.md": "notes"} {
		if b, err := os.ReadFile(filepath.Join(dst, p)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
	if info, err := os.Stat(filepath.Join(dst, "scripts", "run.sh")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the executable bit is kept: %v %v", info, err)
	}
	if snapshotTree(t, src) != before {
		t.Error("the source changed")
	}
}

func TestCopyDirRefusesToOverwriteAndChangesNothing(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "demo"), filepath.Join(t.TempDir(), "demo")
	putTree(t, src, map[string]string{"SKILL.md": "new"})
	putTree(t, dst, map[string]string{"SKILL.md": "old", "keep.txt": "mine"})
	before := snapshotTree(t, dst)
	if _, err := CopyDir(src, dst); !errors.Is(err, ErrExists) {
		t.Fatalf("err %v", err)
	}
	if snapshotTree(t, dst) != before {
		t.Error("the existing skill was touched")
	}
}

func TestCopyDirDoesNotFollowALinkThatLeadsOutsideTheFolder(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "private")
	putTree(t, outside, map[string]string{"secret.txt": "TOP-SECRET-IN-HOME"})
	src, dst := filepath.Join(t.TempDir(), "demo"), filepath.Join(t.TempDir(), "out", "demo")
	putTree(t, src, map[string]string{"SKILL.md": "x", "inside.txt": "ok"})
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(src, "leak.txt")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "folder-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inside.txt", filepath.Join(src, "good-link")); err != nil {
		t.Fatal(err)
	}
	res, err := CopyDir(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 2 {
		t.Errorf("two links lead outside: %v", res.Skipped)
	}
	_ = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "TOP-SECRET") {
				t.Errorf("%s holds what the link pointed to", p)
			}
		}
		return nil
	})
	for _, gone := range []string{"leak.txt", "folder-link"} {
		if _, err := os.Lstat(filepath.Join(dst, gone)); err == nil {
			t.Errorf("%s was copied", gone)
		}
	}
	if target, err := os.Readlink(filepath.Join(dst, "good-link")); err != nil || target != "inside.txt" {
		t.Errorf("a link inside the folder is kept: %q %v", target, err)
	}
}

func TestCopyDirRemovesWhatItMadeWhenItFails(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "demo"), filepath.Join(t.TempDir(), "out", "demo")
	putTree(t, src, map[string]string{"SKILL.md": "x", "a/b.txt": "y"})
	if err := os.Chmod(filepath.Join(src, "a", "b.txt"), 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(src, "a", "b.txt"), 0o644)
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	if _, err := CopyDir(src, dst); err == nil {
		t.Fatal("an unreadable file should fail the copy")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("a half-made copy was left behind")
	}
}

func TestCopyDirNeedsAFolder(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyDir(f, filepath.Join(t.TempDir(), "y")); err == nil {
		t.Error("a file is not a skill folder")
	}
}
