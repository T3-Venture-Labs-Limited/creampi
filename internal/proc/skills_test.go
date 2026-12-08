package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skillBody(name string) string {
	return "---\nname: " + name + "\ndescription: fixture skill " + name + "\n---\n\n# " + name + "\n"
}

// Task 3.1: for every filter form creampi computes, the state it computes must
// be the state real Pi reports (the `skill` entries of get_commands). A form
// where they differ would show "?" in the Skills tab; this test makes sure the
// forms creampi writes agree with Pi.
func TestComputedSkillStatesAgreeWithWhatPiLoads(t *testing.T) {
	e := harness.New(t)
	work := e.WorkDir
	if err := os.MkdirAll(filepath.Join(work, ".git"), 0o755); err != nil { // stop the ancestor walk at the project
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.AgentDir, "trust.json"), `{"`+work+`": true}`)

	// plain locations
	for _, n := range []string{"u1", "u2", "tmp-a", "tmp-keep"} {
		writeFile(t, filepath.Join(e.AgentDir, "skills", n, "SKILL.md"), skillBody(n))
	}
	writeFile(t, filepath.Join(work, ".pi", "skills", "p1", "SKILL.md"), skillBody("p1"))
	writeFile(t, filepath.Join(work, ".pi", "skills", "p2", "SKILL.md"), skillBody("p2"))
	writeFile(t, filepath.Join(e.Home, ".agents", "skills", "h1", "SKILL.md"), skillBody("h1"))
	writeFile(t, filepath.Join(work, ".agents", "skills", "a1", "SKILL.md"), skillBody("a1"))
	writeFile(t, filepath.Join(e.AgentDir, "extra", "x1", "SKILL.md"), skillBody("x1"))

	// local-path packages, one per filter form
	mkpkg := func(dir string, names ...string) string {
		root := filepath.Join(e.Root, "pkgs", dir)
		writeFile(t, filepath.Join(root, "package.json"), `{"name":"`+dir+`","version":"1.0.0","pi":{"skills":["./skills"]}}`)
		for _, n := range names {
			writeFile(t, filepath.Join(root, "skills", n, "SKILL.md"), skillBody(dir+"-"+n))
		}
		return root
	}
	type pk struct {
		dir    string
		filter string
	}
	var pkgs []any
	for _, p := range []pk{
		{"all", ``}, {"none", `"skills": []`}, {"minus", `"skills": ["-skills/b/SKILL.md"]`},
		{"plus", `"skills": ["+skills/a/SKILL.md"]`}, {"bang", `"skills": ["!skills/b*"]`},
		{"include", `"skills": ["skills/a/SKILL.md"]`}, {"bangplus", `"skills": ["!skills/*", "+skills/b/SKILL.md"]`},
		{"projminus", ``}, {"replaced", `"skills": ["-skills/a/SKILL.md"]`},
	} {
		root := mkpkg(p.dir, "a", "b", "c")
		entry := `{"source":` + jsonStr(root)
		if p.filter != "" {
			entry += "," + p.filter
		}
		pkgs = append(pkgs, json.RawMessage(entry+"}"))
	}
	userSettings := map[string]any{
		"packages": pkgs,
		"skills":   []string{"extra", "-skills/u2/SKILL.md", "!skills/tmp-*", "+skills/tmp-keep/SKILL.md"},
	}
	b, _ := json.Marshal(userSettings)
	writeFile(t, filepath.Join(e.AgentDir, "settings.json"), mergeProviderSettings(t, e, b))

	// project: a delta on one package, a replacing entry for another, and skill filters
	projminus := filepath.Join(e.Root, "pkgs", "projminus")
	replaced := filepath.Join(e.Root, "pkgs", "replaced")
	proj := `{"packages":[{"source":` + jsonStr(projminus) + `,"autoload":false,"skills":["-skills/c/SKILL.md"]},{"source":` + jsonStr(replaced) + `,"skills":["-skills/c/SKILL.md"]}],"skills":["-skills/p2/SKILL.md"]}`
	writeFile(t, filepath.Join(work, ".pi", "settings.json"), proj)

	sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	var args []string
	for _, a := range sp.Args {
		if a != "--no-skills" { // the shared spec switches skills off: this test is about them
			args = append(args, a)
		}
	}
	sp.Args = args
	r, err := Start(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	resp, err := r.Client().Call(context.Background(), map[string]any{"type": "get_commands"})
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Commands []pi.Command `json:"commands"`
	}
	if err := json.Unmarshal(resp.Data, &d); err != nil {
		t.Fatal(err)
	}

	set := settings.Load(e.AgentDir, work)
	inv := skills.Discover(skills.Options{Home: e.Home, Cwd: work, Set: set})
	inv.MarkLoaded(d.Commands, true)

	var lines []string
	bad := 0
	for _, s := range inv.Skills {
		state := "off"
		if s.Loaded {
			state = "ON"
		}
		mark := ""
		if s.Disagree {
			mark = "   <-- DISAGREES: computed enabled=" + boolStr(s.Enabled)
			bad++
		}
		lines = append(lines, state+"  "+s.Name+"  ["+s.Source+"]"+mark)
	}
	sort.Strings(lines)
	t.Logf("computed vs loaded (%d skills):\n%s", len(inv.Skills), strings.Join(lines, "\n"))
	if len(inv.Skills) < 25 {
		t.Fatalf("only %d skills discovered: the fixture was not read", len(inv.Skills))
	}
	if bad > 0 {
		t.Fatalf("%d skills where creampi's computed state differs from Pi's", bad)
	}
	// and Pi loaded no skill that creampi did not discover
	known := map[string]bool{}
	for _, s := range inv.Skills {
		known[canonPath(s.File)] = true
	}
	for _, c := range d.Commands {
		if c.Source == "skill" && !known[canonPath(c.SourceInfo.Path)] && strings.Contains(c.SourceInfo.Path, e.Root) {
			t.Errorf("Pi loaded %s which creampi did not find", c.SourceInfo.Path)
		}
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func canonPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// mergeProviderSettings keeps the harness's own provider/model keys when the
// test writes its settings file.
func mergeProviderSettings(t *testing.T, e *harness.Env, extra []byte) string {
	t.Helper()
	var base, add map[string]any
	if b, err := os.ReadFile(filepath.Join(e.AgentDir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &base)
	}
	if base == nil {
		base = map[string]any{}
	}
	_ = json.Unmarshal(extra, &add)
	for k, v := range add {
		base[k] = v
	}
	out, _ := json.MarshalIndent(base, "", "  ")
	return string(out)
}
