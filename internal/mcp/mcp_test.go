package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func rig(t *testing.T, user, project string) (agent, proj string, set *settings.Set) {
	t.Helper()
	agent, proj = t.TempDir(), t.TempDir()
	put := func(p, b string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if user != "" {
		put(filepath.Join(agent, "mcp.json"), user)
	}
	if project != "" {
		put(filepath.Join(proj, ".pi", "mcp.json"), project)
	}
	put(filepath.Join(agent, "trust.json"), `{"`+proj+`": true}`)
	return agent, proj, settings.Load(agent, proj)
}

const userServers = `{"mcpServers":{
 "echo":{"command":"/usr/bin/python3","args":["/x/server.py","--key","sk-abc"],"env":{"API_TOKEN":"supersecret"}},
 "docs":{"url":"https://u:pw@docs.example.com/mcp?token=qq","headers":{"Authorization":"Bearer abc123"},"exposure":"deferred","description":"Docs"},
 "off":{"command":"x","enabled":false}
}}`

func TestLoadListsServersWithoutAnySecret(t *testing.T) {
	_, _, set := rig(t, userServers, "")
	srv, problems := Load(set, nil)
	if len(problems) != 0 || len(srv) != 3 {
		t.Fatalf("%v %v", srv, problems)
	}
	docs, _ := Find(srv, "docs")
	if docs.Transport != "http" || docs.Exposure != "deferred" || !docs.HasHeaders || docs.Host != "docs.example.com" {
		t.Fatalf("%+v", docs)
	}
	echo, _ := Find(srv, "echo")
	if echo.Transport != "stdio" || echo.Command != "python3" || !echo.HasEnv {
		t.Fatalf("%+v", echo)
	}
	if off, _ := Find(srv, "off"); off.Enabled {
		t.Fatal("off should be disabled")
	}
	// no field of any server holds a secret value, anywhere
	all := fmt.Sprintf("%#v", srv)
	for _, secret := range []string{"supersecret", "sk-abc", "abc123", "pw@", "token=qq", "API_TOKEN", "Authorization", "server.py"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q leaked into the server list: %s", secret, all)
		}
	}
}

func TestProjectOverrideTurnsAUserServerOffAndSaysSo(t *testing.T) {
	_, _, set := rig(t, userServers, `{"mcpServers":{"echo":{"enabled":false}}}`)
	srv, _ := Load(set, nil)
	echo, _ := Find(srv, "echo")
	if echo.Enabled || echo.Source != "project override" || !echo.Override || echo.Transport != "stdio" || !echo.HasEnv {
		t.Fatalf("%+v", echo)
	}
}

func TestProjectEntryWithACommandReplacesTheUsersServer(t *testing.T) {
	_, _, set := rig(t, userServers, `{"mcpServers":{"echo":{"command":"other"}}}`)
	echo, _ := Find(func() []Server { s, _ := Load(set, nil); return s }(), "echo")
	if echo.Source != "project" || echo.HasEnv || echo.Command != "other" {
		t.Fatalf("%+v", echo)
	}
}

func TestOverrideOfAnUnknownServerAndBrokenFilesAreReported(t *testing.T) {
	_, _, set := rig(t, userServers, `{"mcpServers":{"ghost":{"enabled":false}}}`)
	if _, p := Load(set, nil); len(p) != 1 || !strings.Contains(p[0], "ghost") {
		t.Fatalf("%v", p)
	}
	_, _, set = rig(t, `{ not json`, "")
	if _, p := Load(set, nil); len(p) != 1 {
		t.Fatalf("%v", p)
	}
}

func TestExtensionServersAreListedAndMcpJsonWins(t *testing.T) {
	_, _, set := rig(t, userServers, "")
	reg := []Registered{
		{Name: "fromext", Config: `{"command":"c","env":{"K":"v"}}`, ExtensionPath: "/e/ext.ts"},
		{Name: "echo", Config: `{"command":"zzz"}`},
	}
	srv, _ := Load(set, reg)
	fe, _ := Find(srv, "fromext")
	if fe.Source != "extension" || fe.Extension != "/e/ext.ts" || !fe.HasEnv {
		t.Fatalf("%+v", fe)
	}
	if e, _ := Find(srv, "echo"); e.Source != "user" {
		t.Fatalf("mcp.json should win: %+v", e)
	}
	if _, err := PlanEnabled(set, srv, "fromext", settings.User, false); err == nil {
		t.Fatal("an extension's server cannot be edited in place")
	}
}

func TestToolCountsUseTheLongestServerPrefix(t *testing.T) {
	srv := []Server{{Name: "a"}, {Name: "a__b"}, {Name: "my-srv"}}
	CountTools(srv, []string{"mcp__a__x", "mcp__a__y", "mcp__a__b__z", "mcp__my_srv__t1", "mcp__my_srv__t2", "mcp__my_srv__t3", "read", "mcp__other__q"})
	got := []int{srv[0].Tools, srv[1].Tools, srv[2].Tools}
	if !reflect.DeepEqual(got, []int{2, 1, 3}) {
		t.Fatalf("%v", got)
	}
}

func TestSameNameUpToDashAndUnderscoreIsFlagged(t *testing.T) {
	_, _, set := rig(t, `{"mcpServers":{"my-srv":{"command":"a"},"my_srv":{"command":"b"}}}`, "")
	srv, _ := Load(set, nil)
	if srv[0].Invalid != "" || !strings.Contains(srv[1].Invalid, "same server name") {
		t.Fatalf("%+v", srv)
	}
}

func save(t *testing.T, set *settings.Set, edits []settings.Edit, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Save(edits, settings.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestDisableAUserServerForThisProjectWritesAnOverrideAndLeavesTheUserFile(t *testing.T) {
	agent, proj, set := rig(t, userServers, "")
	before, _ := os.ReadFile(filepath.Join(agent, "mcp.json"))
	srv, _ := Load(set, nil)
	e, err := PlanEnabled(set, srv, "echo", settings.Project, false)
	save(t, set, e, err)
	after, _ := os.ReadFile(filepath.Join(agent, "mcp.json"))
	if string(before) != string(after) {
		t.Fatal("the user file changed")
	}
	p, _ := os.ReadFile(filepath.Join(proj, ".pi", "mcp.json"))
	if !strings.Contains(string(p), `"echo"`) || !strings.Contains(string(p), `"enabled": false`) || strings.Contains(string(p), "command") {
		t.Fatalf("project file: %s", p)
	}
	srv, _ = Load(settings.Load(agent, proj), nil)
	if echo, _ := Find(srv, "echo"); echo.Enabled || echo.Source != "project override" {
		t.Fatalf("%+v", echo)
	}
	// and back on at project scope must beat the user's value, here the default (on)
	set = settings.Load(agent, proj)
	e, err = PlanEnabled(set, srv, "echo", settings.Project, true)
	save(t, set, e, err)
	srv, _ = Load(settings.Load(agent, proj), nil)
	if echo, _ := Find(srv, "echo"); !echo.Enabled {
		t.Fatalf("%+v", echo)
	}
}

func TestTurnOnAtProjectScopeBeatsAUserDisabledServer(t *testing.T) {
	agent, proj, set := rig(t, userServers, "")
	srv, _ := Load(set, nil)
	e, err := PlanEnabled(set, srv, "off", settings.Project, true)
	save(t, set, e, err)
	srv, _ = Load(settings.Load(agent, proj), nil)
	if off, _ := Find(srv, "off"); !off.Enabled {
		t.Fatalf("%+v", off)
	}
}

func TestUserScopeEditsKeepTheRestOfTheFileAndSecretsUntouched(t *testing.T) {
	agent, proj, set := rig(t, userServers, "")
	srv, _ := Load(set, nil)
	e, err := PlanExposure(set, srv, "echo", settings.User, "direct")
	save(t, set, e, err)
	e, err = PlanEnabled(set, srv, "off", settings.User, true)
	set = settings.Load(agent, proj)
	save(t, set, e, err)
	b, _ := os.ReadFile(filepath.Join(agent, "mcp.json"))
	s := string(b)
	for _, keep := range []string{"supersecret", "sk-abc", "Bearer abc123", `"exposure":"direct"`} {
		if !strings.Contains(s, keep) {
			t.Errorf("lost %q:\n%s", keep, s)
		}
	}
	srv, _ = Load(settings.Load(agent, proj), nil)
	if off, _ := Find(srv, "off"); !off.Enabled || strings.Contains(s, `"enabled":false`) {
		t.Fatalf("%+v\n%s", off, s)
	}
	// putting the default back removes the key instead of writing it
	set = settings.Load(agent, proj)
	e, err = PlanExposure(set, srv, "echo", settings.User, "codemode")
	save(t, set, e, err)
	if b, _ = os.ReadFile(filepath.Join(agent, "mcp.json")); strings.Contains(string(b), `"exposure":"direct"`) {
		t.Fatalf("%s", b)
	}
}

func TestPlansRefuseWhatTheyCannotDo(t *testing.T) {
	_, _, set := rig(t, userServers, `{"mcpServers":{"mine":{"command":"c"}}}`)
	srv, _ := Load(set, nil)
	if _, err := PlanEnabled(set, srv, "mine", settings.User, false); err == nil {
		t.Error("a project-defined server cannot be edited at user scope")
	}
	if _, err := PlanEnabled(set, srv, "nope", settings.User, false); err == nil {
		t.Error("unknown server")
	}
	if _, err := PlanExposure(set, srv, "echo", settings.User, "wide-open"); err == nil {
		t.Error("bad exposure value")
	}
	agent := t.TempDir()
	untrusted := settings.Load(agent, t.TempDir())
	if _, err := PlanEnabled(untrusted, srv, "echo", settings.Project, false); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Errorf("%v", err)
	}
}

const statusText = `broken: failed (codemode)
    ENOENT: no such file or directory, posix_spawn '/nonexistent/binary'
echo: connected, 2 tools (codemode)
off: disabled (direct)
needy: needs sign-in (deferred)
remote: failed (codemode)
    Unable to connect to https://u:pw@h.example.com/mcp?token=abc123 with Bearer sekretvalue
`

func TestParseStatusTextFromPi(t *testing.T) {
	st := ParseStatus(statusText)
	if len(st) != 5 {
		t.Fatalf("%v", st)
	}
	if e := st["echo"]; e.State != "connected" || e.Tools != 2 || e.Exposure != "codemode" {
		t.Fatalf("%+v", e)
	}
	if b := st["broken"]; b.State != "failed" || len(b.Detail) != 1 || !strings.Contains(b.Detail[0], "ENOENT") {
		t.Fatalf("%+v", b)
	}
	if !st["needy"].NeedsSignIn() || st["echo"].NeedsSignIn() || st["off"].State != "disabled" {
		t.Fatalf("%+v", st)
	}
	// the start-up warning repeats the failures and is not a status report
	if got := ParseStatus("MCP servers need attention:\n  broken: failed: ENOENT\nRun /mcp to fix."); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	d := Scrub(strings.Join(st["remote"].Detail, " "))
	for _, secret := range []string{"pw@", "token=abc123", "sekretvalue"} {
		if strings.Contains(d, secret) {
			t.Errorf("%q survived: %s", secret, d)
		}
	}
	if !strings.Contains(d, "https://h.example.com/mcp") {
		t.Errorf("host lost: %s", d)
	}
}
