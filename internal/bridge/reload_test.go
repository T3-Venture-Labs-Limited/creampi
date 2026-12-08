package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

var memoryPkg = harness.InstalledPackage("pi-memory")

func jsonEdit(t *testing.T, path string, edit func(m map[string]any)) {
	t.Helper()
	var m map[string]any
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if m == nil {
		m = map[string]any{}
	}
	edit(m)
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(sha256.New().Sum(b))
}

func (g *rig) rpc(t *testing.T, cmd map[string]any) json.RawMessage {
	t.Helper()
	r, err := g.r.Client().Call(context.Background(), cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd["type"], err)
	}
	return r.Data
}

func (g *rig) reload(t *testing.T) {
	t.Helper()
	err := g.srv.Reload(ctxT(t, 30*time.Second), func(id string) error {
		_, err := g.r.Client().Call(context.Background(), map[string]any{"type": "prompt", "message": "/creampi-run " + id})
		return err
	})
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
}

func (g *rig) commands(t *testing.T) string {
	return string(g.rpc(t, map[string]any{"type": "get_commands"}))
}

func (g *rig) modelIDs(t *testing.T) []string {
	var d struct {
		Models []struct{ ID string } `json:"models"`
	}
	_ = json.Unmarshal(g.rpc(t, map[string]any{"type": "get_available_models"}), &d)
	var out []string
	for _, m := range d.Models {
		out = append(out, m.ID)
	}
	return out
}

// mcpTools lists the MCP tool names the bridge reports, waiting up to d for at
// least want of them (a server connects in the background after start).
func (g *rig) mcpTools(t *testing.T, want int, d time.Duration) []string {
	t.Helper()
	deadline := time.Now().Add(d)
	var tools []string
	for {
		raw, err := g.srv.Call(ctxT(t, 10*time.Second), "inventory", nil)
		if err != nil {
			t.Fatal(err)
		}
		var inv struct {
			Tools []string `json:"tools"`
		}
		_ = json.Unmarshal(raw, &inv)
		tools = nil
		for _, n := range inv.Tools {
			if strings.HasPrefix(n, "mcp__") {
				tools = append(tools, n)
			}
		}
		if len(tools) >= want || time.Now().After(deadline) {
			return tools
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func addSecondModel(t *testing.T, agentDir string) {
	t.Helper()
	jsonEdit(t, filepath.Join(agentDir, "models.json"), func(m map[string]any) {
		prov := m["providers"].(map[string]any)["fake"].(map[string]any)
		ms := prov["models"].([]any)
		second := map[string]any{}
		for k, v := range ms[0].(map[string]any) {
			second[k] = v
		}
		second["id"], second["name"] = "fake-2", "fake-2"
		prov["models"] = append(ms, second)
	})
}

// Task 1.2 / design S3: each kind of change in the "Apply (reload)" row really
// takes effect after ctx.reload() on the same session, with no memory summary.
func TestReloadAppliesPackageFiltersMcpTogglesAndModelsOnTheSameSession(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed for the MCP fixture")
	}
	server, _ := filepath.Abs("../../testdata/mcp/echo_server.py")
	pkg := t.TempDir()
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"fixture-pkg","version":"1.0.0","pi":{"extensions":["./ext.ts"]}}`), 0o644)
	_ = os.WriteFile(filepath.Join(pkg, "ext.ts"), []byte(`export default function (pi: any) { pi.registerCommand("fixturecmd", { description: "fixture", handler: async () => {} }); }`), 0o644)
	pkgs := []any{pkg}
	haveMemory := false
	if _, err := os.Stat(memoryPkg); err == nil {
		pkgs = append(pkgs, memoryPkg)
		haveMemory = true
	}
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"packages": pkgs})}, true)
	mcpPath := filepath.Join(g.e.AgentDir, "mcp.json")
	jsonEdit(t, mcpPath, func(m map[string]any) {
		m["mcpServers"] = map[string]any{"echo": map[string]any{"command": python, "args": []string{server}}}
	})
	// the MCP file is read at start, so restart-free: reload picks it up too
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	g.reload(t)
	if tools := g.mcpTools(t, 2, 20*time.Second); len(tools) != 2 {
		t.Fatalf("the MCP server's tools did not appear after a reload: %v", tools)
	}

	for i := 0; i < 4; i++ { // pi-memory only summarises longer sessions
		prompt(t, g, "hello number "+string(rune('a'+i)))
	}
	file := g.r.SessionFile()
	msgs := string(g.rpc(t, map[string]any{"type": "get_messages"}))
	reqs := len(g.e.Fake.Requests())
	if !strings.Contains(g.commands(t), `"fixturecmd"`) {
		t.Fatal("the package command is missing before the change")
	}

	// one change from each kind
	jsonEdit(t, filepath.Join(g.e.AgentDir, "settings.json"), func(m map[string]any) {
		m["packages"] = append([]any{map[string]any{"source": pkg, "extensions": []string{}}}, pkgs[1:]...)
	})
	jsonEdit(t, mcpPath, func(m map[string]any) {
		m["mcpServers"].(map[string]any)["echo"].(map[string]any)["enabled"] = false
	})
	addSecondModel(t, g.e.AgentDir)
	g.reload(t)

	if strings.Contains(g.commands(t), `"fixturecmd"`) {
		t.Error("the package filter did not take effect after reload")
	}
	if tools := g.mcpTools(t, 0, 3*time.Second); len(tools) != 0 {
		t.Errorf("the disabled MCP server still has tools after reload: %v", tools)
	}
	if ids := g.modelIDs(t); len(ids) != 2 {
		t.Errorf("models.json change not picked up: %v", ids)
	}

	// the conversation and the session are untouched
	if g.r.SessionFile() != file {
		t.Errorf("the session file changed: %s -> %s", file, g.r.SessionFile())
	}
	if got := string(g.rpc(t, map[string]any{"type": "get_messages"})); got != msgs {
		t.Error("the transcript changed during reload")
	}
	if n := len(g.e.Fake.Requests()); n != reqs {
		t.Errorf("model requests %d -> %d: reload made a request (a memory summary?)", reqs, n)
	}
	if haveMemory {
		var wrote []string
		_ = filepath.Walk(g.e.MemoryDir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.HasSuffix(p, ".md") {
				wrote = append(wrote, p)
			}
			return nil
		})
		if len(wrote) != 0 {
			t.Errorf("pi-memory wrote %v during reload", wrote)
		}
	}
	// and a later turn still works on the same session
	prompt(t, g, "after the reload")
	if g.r.SessionFile() != file {
		t.Error("the session changed after the next turn")
	}
}

// S3: enabledModels is read when Pi starts. A reload does not rebuild the model
// cycle, so creampi must put this key on the "needs restart" row. This test
// pins that: if a Pi release makes reload enough, it fails and the row can go.
func TestEnabledModelsNeedsARestartNotAReload(t *testing.T) {
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"enabledModels": []string{"fake/fake-1"}})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	addSecondModel(t, g.e.AgentDir)
	jsonEdit(t, filepath.Join(g.e.AgentDir, "settings.json"), func(m map[string]any) {
		m["enabledModels"] = []string{"fake/fake-1", "fake/fake-2"}
	})
	g.reload(t)
	if ids := g.modelIDs(t); len(ids) != 2 {
		t.Fatalf("models.json is picked up by reload: %v", ids)
	}
	r, err := g.r.Client().Call(context.Background(), map[string]any{"type": "cycle_model"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(r.Data)) != "null" {
		t.Fatalf("a reload now applies enabledModels (cycle_model returned %.80s): remove it from the restart row", r.Data)
	}
}

// S3 assumed that the live RPC calls change the running session only. In Pi
// 1.3.0 that is true for set_model and set_thinking_level, but set_steering_mode,
// set_follow_up_mode and set_auto_compaction also SAVE the value in the user's
// settings.json. This test pins the real behaviour so a Pi change is noticed;
// the Session tab's "session only" promise depends on it (see the 1.2 notes).
func TestWhichLiveSetRPCsWriteSettingsJson(t *testing.T) {
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"steeringMode": "one-at-a-time"})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(g.e.AgentDir, "settings.json")
	read := func() string { b, _ := os.ReadFile(settings); return string(b) }
	cases := []struct {
		cmd    map[string]any
		writes bool
		key    string
	}{
		{map[string]any{"type": "set_model", "provider": "fake", "modelId": "fake-1"}, false, ""},
		{map[string]any{"type": "set_thinking_level", "level": "high"}, false, ""},
		{map[string]any{"type": "set_steering_mode", "mode": "all"}, true, `"steeringMode": "all"`},
		{map[string]any{"type": "set_follow_up_mode", "mode": "all"}, true, `"followUpMode": "all"`},
		{map[string]any{"type": "set_auto_compaction", "enabled": false}, true, `"enabled": false`},
	}
	for _, c := range cases {
		before := read()
		g.rpc(t, c.cmd)
		after := read()
		if wrote := before != after; wrote != c.writes {
			t.Errorf("%v: wrote settings.json = %v, want %v", c.cmd["type"], wrote, c.writes)
		}
		if c.writes && !strings.Contains(after, c.key) {
			t.Errorf("%v: expected %s in\n%s", c.cmd["type"], c.key, after)
		}
	}
	if _, err := os.Stat(filepath.Join(g.e.WorkDir, ".pi", "settings.json")); err == nil {
		t.Error("a project settings file appeared: the writes go to the user file")
	}
}

// Task 3.3: a skill that the user's package filter turns off is switched on at
// project scope by the planner's edit, and after Apply (reload) Pi loads it; a
// user-scope off edit unloads another. The files are written by the same code
// the Skills tab uses.
func TestProjectOnSkillLoadsAfterApplyAndUserOffUnloadsAnother(t *testing.T) {
	pkg := t.TempDir()
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"skillpkg","version":"1.0.0","pi":{"skills":["./skills"]}}`), 0o644)
	for _, n := range []string{"alpha", "beta", "gamma"} {
		_ = os.MkdirAll(filepath.Join(pkg, "skills", n), 0o755)
		_ = os.WriteFile(filepath.Join(pkg, "skills", n, "SKILL.md"), []byte("---\nname: "+n+"\ndescription: fixture "+n+"\n---\nbody\n"), 0o644)
	}
	// the user keeps only gamma from the package
	pkgs := []any{map[string]any{"source": pkg, "skills": []string{"skills/gamma/SKILL.md"}}}
	trust := func(e *harness.Env) { // the project is trusted from the start, as a real user's would be
		_ = os.WriteFile(filepath.Join(e.AgentDir, "trust.json"), []byte(`{"`+e.WorkDir+`": true}`), 0o600)
	}
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"packages": pkgs}), trust}, true, "--with-skills")
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	loaded := func() map[string]bool {
		var d struct {
			Commands []struct {
				Name   string `json:"name"`
				Source string `json:"source"`
			} `json:"commands"`
		}
		_ = json.Unmarshal(g.rpc(t, map[string]any{"type": "get_commands"}), &d)
		out := map[string]bool{}
		for _, c := range d.Commands {
			if c.Source == "skill" {
				out[strings.TrimPrefix(c.Name, "skill:")] = true
			}
		}
		return out
	}
	if at := loaded(); !at["gamma"] || at["alpha"] || at["beta"] {
		t.Fatalf("setup: the user filter should leave only gamma loaded, got %v", at)
	}
	set := settings.Load(g.e.AgentDir, g.e.WorkDir)
	opts := skills.Options{Home: g.e.Home, Cwd: g.e.WorkDir, Set: set}
	inv := skills.Discover(opts)
	pick := func(name string) skills.Skill {
		for _, s := range inv.Skills {
			if s.Name == name {
				return s
			}
		}
		t.Fatalf("no skill %s in %v", name, inv.Skills)
		return skills.Skill{}
	}
	if pick("alpha").Enabled || !pick("gamma").Enabled {
		t.Fatalf("setup: alpha=%v gamma=%v", pick("alpha").Enabled, pick("gamma").Enabled)
	}
	save := func(s skills.Skill, layer settings.Layer, want skills.Want) {
		t.Helper()
		edits, err := skills.Plan(set, opts, s, layer, want)
		if err != nil {
			t.Fatal(err)
		}
		if err := set.Save(edits, settings.SaveOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	save(pick("alpha"), settings.Project, skills.On) // project on
	save(pick("gamma"), settings.User, skills.Off)   // user off
	g.reload(t)

	got := loaded()
	if !got["alpha"] {
		t.Errorf("alpha was turned on at project scope but Pi did not load it after Apply: %v", got)
	}
	if got["gamma"] {
		t.Errorf("gamma was turned off at user scope but Pi still loads it: %v", got)
	}
	if got["beta"] {
		t.Errorf("beta was never touched and must stay off: %v", got)
	}
	if _, err := os.Stat(filepath.Join(g.e.WorkDir, ".pi", "settings.json")); err != nil {
		t.Fatal("the project filter was not written")
	}
	proj, _ := os.ReadFile(filepath.Join(g.e.WorkDir, ".pi", "settings.json"))
	if !strings.Contains(string(proj), `"autoload": false`) && !strings.Contains(string(proj), `"autoload":false`) {
		t.Fatalf("the project entry must be a delta:\n%s", proj)
	}
}

// Task 4.3: a server disabled at project scope by the MCP tab's planner loses
// its tools after Apply (reload), and the user's mcp.json is untouched.
func TestProjectOverrideFromThePlannerRemovesAnMcpServersToolsAfterApply(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed for the MCP fixture")
	}
	server, _ := filepath.Abs("../../testdata/mcp/echo_server.py")
	trust := func(e *harness.Env) {
		_ = os.WriteFile(filepath.Join(e.AgentDir, "trust.json"), []byte(`{"`+e.WorkDir+`": true}`), 0o600)
	}
	g := startWith(t, []harness.Option{trust}, true)
	userMcp := filepath.Join(g.e.AgentDir, "mcp.json")
	jsonEdit(t, userMcp, func(m map[string]any) {
		m["mcpServers"] = map[string]any{"echo": map[string]any{"command": python, "args": []string{server}}}
	})
	if _, err := g.srv.WaitHello(ctxT(t, 20*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	g.reload(t)
	if tools := g.mcpTools(t, 2, 20*time.Second); len(tools) != 2 {
		t.Fatalf("setup: tools %v", tools)
	}
	before, _ := os.ReadFile(userMcp)

	set := settings.Load(g.e.AgentDir, g.e.WorkDir)
	servers, _ := mcp.Load(set, nil)
	edits, err := mcp.PlanEnabled(set, servers, "echo", settings.Project, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Save(edits, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	g.reload(t)
	if tools := g.mcpTools(t, 99, 3*time.Second); len(tools) != 0 {
		t.Fatalf("the server's tools are still there after Apply: %v", tools)
	}
	after, _ := os.ReadFile(userMcp)
	if string(before) != string(after) {
		t.Fatal("the user mcp.json changed")
	}
}
