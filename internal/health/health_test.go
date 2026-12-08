package health

import (
	"strings"
	"testing"
)

func ids(fs []Finding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return strings.Join(out, ",")
}

func TestDoctorFindingsKeepTheProfilesProblemsAndLeaveTheMachinesOut(t *testing.T) {
	fs := FromDoctor([]DoctorFinding{
		{0, "creampi", "0.1.0"},
		{2, "pi", "not found on PATH: creampi needs Pi to run"},
		{1, "settings", "no settings.json"},
		{2, "settings", "settings.json is not valid JSON"},
		{1, "extension", "not installed (run `creampi install`); creampi uses its built-in copy"},
		{1, "extension", "/x/creampi-bridge.ts differs from this build (run `creampi install`)"},
		{1, "wl-copy", "not found (copy)"},
		{1, "terminal", "TERM=xterm without truecolor"},
		{2, "config", "~/.config/creampi/config.json is not valid JSON"},
	})
	want := "doctor.pi,doctor.settings,doctor.settings,doctor.extension,doctor.config"
	if got := ids(fs); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	if fs[0].State != Broken || fs[1].State != Attention || fs[2].State != Broken {
		t.Errorf("states %v %v %v", fs[0].State, fs[1].State, fs[2].State)
	}
	if fs[3].Go.Kind != "copy" || fs[3].Go.Arg != "creampi install" {
		t.Errorf("a mismatched companion is fixed by a command that can be copied: %+v", fs[3].Go)
	}
	for _, f := range fs {
		if f.Why == "" || f.Fix == "" || f.Area != "Profile" {
			t.Errorf("every finding says why and how: %+v", f)
		}
	}
}

// pi-memory 0.4.2's notice when qmd is missing, as it is sent: level info
const qmdNotice = "memory_search requires qmd.\n\nInstall qmd (either works):\n  npm install -g @tobilu/qmd        # no Bun needed\n  bun install -g https://github.com/tobi/qmd   # ensure ~/.bun/bin is on PATH\n\nThe extension auto-creates the collection on next session start.\nTo set it up manually instead:\n  qmd collection add /m --name pi-memory\n  qmd embed"

func TestPiMemorysQmdNoticeIsAnAttentionFindingWithTheInstallCommandToCopy(t *testing.T) {
	fs := FromNotices([]Notice{{Level: "info", Text: qmdNotice}, {Level: "info", Text: "7 extension updates available"}})
	if len(fs) != 1 {
		t.Fatalf("%d findings: %+v", len(fs), fs)
	}
	f := fs[0]
	if f.Area != "Extensions" || f.State != Attention || !strings.Contains(f.Found, "pi-memory") || !strings.Contains(f.Found, "qmd") {
		t.Errorf("%+v", f)
	}
	if f.Go.Kind != "copy" || f.Go.Arg != "npm install -g @tobilu/qmd" {
		t.Errorf("Enter copies the install command, without its comment: %+v", f.Go)
	}
	if !strings.Contains(f.Fix, "Install qmd (either works)") {
		t.Errorf("pi-memory's own text is the fix: %q", f.Fix)
	}
}

func TestWarningsAndErrorsAtStartAreFindingsAndInformationIsNot(t *testing.T) {
	fs := FromNotices([]Notice{
		{"info", "all good"}, {"warning", "ext-a: the model for summaries is not set\nit will use the default"}, {"error", "ext-b: could not read its config"},
		{"warning", "ext-a: the model for summaries is not set\nit will use the default"}, // the same twice
	})
	if len(fs) != 2 || fs[0].State != Attention || fs[1].State != Broken {
		t.Fatalf("%+v", fs)
	}
	if fs[0].Found != "ext-a: the model for summaries is not set" {
		t.Errorf("the first line is what was found: %q", fs[0].Found)
	}
	// a first line that only introduces the rest is joined to the line after it
	got := FromNotices([]Notice{{"warning", "MCP servers need attention:\n  railway: failed: ENOENT\nRun /mcp to fix."}})
	if len(got) != 1 || got[0].Found != "MCP servers need attention: railway: failed: ENOENT" {
		t.Errorf("%+v", got)
	}
}

func TestExtensionsThatFailedToLoadAreBroken(t *testing.T) {
	fs := FromExtensionErrors(map[string]string{"pi-x": "TypeError: x is not a function\n  at ...", "pi-a": ""})
	if ids(fs) != "ext.pi-a,ext.pi-x" || fs[1].State != Broken || !strings.Contains(fs[1].Fix, "TypeError: x is not a function") {
		t.Fatalf("%+v", fs)
	}
}

func TestSkillCollisionsNotLoadedAndDescriptions(t *testing.T) {
	long := strings.Repeat("x", 1025)
	fs := FromSkills([]Skill{
		{Name: "review", File: "/b/review/SKILL.md", Collision: "/a/review/SKILL.md", Description: "d", Enabled: true, KnownLoaded: true, Loaded: false},
		{Name: "off", File: "/c/off/SKILL.md", Description: "d", Enabled: true, KnownLoaded: true, Loaded: false},
		{Name: "fine", File: "/c/fine/SKILL.md", Description: "d", Enabled: true, KnownLoaded: true, Loaded: true},
		{Name: "nodesc", File: "/c/nodesc/SKILL.md", Description: "  ", Enabled: true},
		{Name: "wordy", File: "/c/wordy/SKILL.md", Description: long, Enabled: true},
		{Name: "unknown", File: "/c/u/SKILL.md", Description: "d", Enabled: true, KnownLoaded: false},
	})
	if got := ids(fs); got != "skill.collision.review,skill.notloaded.off,skill.nodesc.nodesc,skill.longdesc.wordy" {
		t.Fatalf("%s", got)
	}
	c := fs[0]
	if !strings.Contains(c.Fix, "/a/review/SKILL.md") || !strings.Contains(c.Fix, "/b/review/SKILL.md") || !strings.Contains(c.Fix, "loaded") {
		t.Errorf("both paths and which one Pi loaded: %q", c.Fix)
	}
	if !strings.Contains(fs[3].Found, "1025") {
		t.Errorf("%q", fs[3].Found)
	}
}

func TestMCPServersThatAreOnButNotConnected(t *testing.T) {
	fs := FromMCP([]MCPServer{
		{Name: "up", Enabled: true, ToolsKnown: true, Tools: 4},
		{Name: "silent", Enabled: true, ToolsKnown: true, Tools: 0},
		{Name: "off", Enabled: false, ToolsKnown: true, Tools: 0},
		{Name: "bad", Enabled: true, Invalid: "a stdio server needs a command"},
		{Name: "checked", Enabled: true, ToolsKnown: true, Tools: 0, CheckState: "failed", CheckDetail: "connection refused\nmore"},
		{Name: "unknown", Enabled: true, ToolsKnown: false},
	})
	if got := ids(fs); got != "mcp.notools.silent,mcp.invalid.bad,mcp.down.checked" {
		t.Fatalf("%s", got)
	}
	if fs[1].State != Broken || fs[2].State != Broken || fs[0].State != Attention {
		t.Errorf("states %v %v %v", fs[0].State, fs[1].State, fs[2].State)
	}
	if !strings.Contains(fs[2].Found, "connection refused") || strings.Contains(fs[2].Found, "more") {
		t.Errorf("the first line of the error: %q", fs[2].Found)
	}
}

func TestAToolThatFailedFourOfFiveIsFoundWithItsLastError(t *testing.T) {
	fs := FromTools([]ToolStat{
		{Name: "mcp__x__search", OK: 1, Fail: 4, LastError: "HTTP 401 unauthorized\ndetails"},
		{Name: "read", OK: 9, Fail: 3}, // failed often, but succeeded more
		{Name: "bash", OK: 0, Fail: 2}, // not three yet
		{Name: "edit", OK: 2, Fail: 2}, // not more often than it succeeded
		{Name: "grep", OK: 0, Fail: 3},
	})
	if got := ids(fs); got != "tool.mcp__x__search,tool.grep" {
		t.Fatalf("%s", got)
	}
	if fs[0].Found != "mcp__x__search failed 4 of 5: HTTP 401 unauthorized" || fs[0].State != Attention {
		t.Errorf("%+v", fs[0])
	}
}

func TestAHeavyFixedContextIsFoundFromThirtyPercent(t *testing.T) {
	// about 70k tokens of a 200k window: 280,000 characters
	fs := FromContext(200_000, 80_000, 200_000)
	if len(fs) != 1 || !strings.Contains(fs[0].Found, "35%") || fs[0].Go.Arg != "context" {
		t.Fatalf("%+v", fs)
	}
	if FromContext(100_000, 40_000, 200_000) != nil { // 35k of 200k: 17%
		t.Error("17% is not worth a finding")
	}
	if FromContext(240_000, 0, 200_000) == nil || FromContext(236_000, 0, 200_000) != nil { // exactly at 30% and just under
		t.Error("the threshold is 30%")
	}
	if FromContext(900_000, 900_000, 0) != nil {
		t.Error("without the window's size nothing is found")
	}
}

func TestUpdatesAreInformationAndNeverFindings(t *testing.T) {
	info := Info(2, "1.6.0")
	if len(info) != 2 || !strings.Contains(info[0], "2 extension updates available") || !strings.Contains(info[1], "Pi 1.6.0 is available") {
		t.Fatalf("%v", info)
	}
	if len(Info(0, "")) != 0 || !strings.Contains(Info(1, "")[0], "1 extension update available") {
		t.Errorf("%v %v", Info(0, ""), Info(1, ""))
	}
}

func TestWorstAndSortPutTheWorstFirst(t *testing.T) {
	fs := []Finding{
		{ID: "a", Area: "Tools", State: Attention, Found: "z"},
		{ID: "b", Area: "Profile", State: Broken, Found: "y"},
		{ID: "c", Area: "Skills", State: Attention, Found: "a"},
		{ID: "d", Area: "Tools", State: Attention, Found: "a"},
	}
	Sort(fs)
	if ids(fs) != "b,c,d,a" {
		t.Errorf("%s", ids(fs))
	}
	if w, n := Worst(fs); w != Broken || n != 4 {
		t.Errorf("%v %d", w, n)
	}
	if w, n := Worst(nil); w != OK || n != 0 {
		t.Errorf("%v %d", w, n)
	}
}

// The plugin's own status lines (@langfuse/pi-observability-plugin 0.1.2, read from its source: src/index.ts sets
// "langfuse: off (no keys)" when it has no keys or the kill switch is on, "langfuse ✓" when it is tracing, and
// "langfuse ✓ (trace sent)" after a trace went out).
func TestTracingThatIsInstalledAndReportsItIsOffIsAFinding(t *testing.T) {
	fs := FromTracing("langfuse: off (no keys)")
	if len(fs) != 1 || fs[0].ID != "tracing.off" || fs[0].State != Attention || fs[0].Area != "Extensions" {
		t.Fatalf("%+v", fs)
	}
	for _, want := range []string{"switched off", "LANGFUSE_PUBLIC_KEY", "langfuse.json", "/reload"} {
		if !strings.Contains(fs[0].Found+fs[0].Why+fs[0].Fix, want) {
			t.Errorf("the finding lacks %q: %+v", want, fs[0])
		}
	}
	if fs[0].Go != (Go{"window", "secrets"}) {
		t.Errorf("Enter goes to the secrets window: %+v", fs[0].Go)
	}
	for _, ok := range []string{"", "langfuse ✓", "langfuse ✓ (trace sent)", "something else"} {
		if got := FromTracing(ok); len(got) != 0 {
			t.Errorf("%q is not a finding: %+v", ok, got)
		}
	}
}

func TestFromPackagesFindsALocalFolderThatIsGone(t *testing.T) {
	fs := FromPackages([]PackageEntry{
		{Source: "../../repos/some-extension", Dir: "/home/u/repos/some-extension"},
		{Source: "/opt/here", Dir: "/opt/here", Exists: true},
		{Source: "npm:not-installed", Dir: "/x/npm/node_modules/not-installed"},
		{Source: "git@github.com:o/r", Dir: "/x/git@github.com:o/r"},
		{Source: "ssh://git@host/o/r", Dir: "/x/git/host/o/r"},
	})
	if len(fs) != 1 || fs[0].State != Broken || fs[0].Area != "Profile" || !strings.Contains(fs[0].Found, "../../repos/some-extension") || !strings.Contains(fs[0].Found, "/home/u/repos/some-extension") {
		t.Fatalf("%+v", fs)
	}
	if fs[0].Go != (Go{"settings", "packages"}) {
		t.Fatal(fs[0].Go)
	}
}

func TestFromChildExtensions(t *testing.T) {
	parent := []ChildPkg{
		{Name: "pi-anthropic-auth", Source: "npm:pi-anthropic-auth", Dir: "/a/npm/node_modules/pi-anthropic-auth"},
		{Name: "pi-lens", Source: "npm:pi-lens", Dir: "/a/npm/node_modules/pi-lens"},
	}
	if fs := FromChildExtensions(parent, nil, false); fs != nil {
		t.Fatal("no list: no finding")
	}
	fs := FromChildExtensions(parent, []string{"/a/npm/node_modules/pi-lens/dist/index.js"}, true)
	if len(fs) != 1 || fs[0].State != Attention || !strings.Contains(fs[0].Found, "pi-anthropic-auth") || !strings.Contains(fs[0].Fix, "own extensions list is not checked") {
		t.Fatalf("%+v", fs)
	}
	if fs := FromChildExtensions(parent, []string{"/a/npm/node_modules/pi-anthropic-auth/src/index.ts"}, true); len(fs) != 0 {
		t.Fatalf("a file inside the package counts: %+v", fs)
	}
	if fs := FromChildExtensions(parent, []string{"npm:pi-anthropic-auth"}, true); len(fs) != 0 {
		t.Fatalf("the source counts: %+v", fs)
	}
	// a folder whose name only starts the same is not the package
	if fs := FromChildExtensions(parent, []string{"/a/npm/node_modules/pi-anthropic-auth-old/index.ts"}, true); len(fs) != 1 {
		t.Fatalf("%+v", fs)
	}
}

func TestTracingInfo(t *testing.T) {
	if TracingInfo(true) != nil || len(TracingInfo(false)) != 1 {
		t.Fatal("tracing info")
	}
}
