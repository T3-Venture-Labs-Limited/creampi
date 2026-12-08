package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/health"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

// pi-memory 0.4.2's notice when qmd is missing, as Pi sends it: level info.
const qmdNoticeText = "memory_search requires qmd.\n\nInstall qmd (either works):\n  npm install -g @tobilu/qmd        # no Bun needed\n  bun install -g https://github.com/tobi/qmd   # ensure ~/.bun/bin is on PATH\n\nThe extension auto-creates the collection on next session start."

func sendNotice(m *Model, level, text string) {
	b, _ := json.Marshal(map[string]any{"id": "n", "method": "notify", "message": text, "notifyType": level})
	m.Update(ev("extension_ui_request", string(b)))
}

// healthRig is a conversation whose checks find nothing until a test adds something.
func healthRig(t *testing.T) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(140, 45)
	m.agentDir, m.cwd, m.home = t.TempDir(), t.TempDir(), t.TempDir()
	conversation(m, 2)
	return m
}

func check(m *Model) { run(m, m.runHealth()) }

func findingIDs(m *Model) string {
	var out []string
	for _, f := range m.hth.findings {
		out = append(out, f.ID)
	}
	return strings.Join(out, ",")
}

func TestNothingWrongShowsEveryAreaAsFineAndNoFinding(t *testing.T) {
	m := healthRig(t)
	check(m)
	if len(m.hth.findings) != 0 || !m.hth.checked {
		t.Fatalf("checked %v findings %v", m.hth.checked, m.hth.findings)
	}
	run(m, m.openHealth())
	out := screen(m)
	for _, area := range health.Areas {
		if !strings.Contains(out, "✓ "+area) {
			t.Errorf("%s is listed as fine:\n%s", area, out)
		}
	}
	if strings.Contains(out, "attention") || strings.Contains(out, "broken") {
		t.Errorf("no finding:\n%s", out)
	}
}

func TestPiMemorysQmdNoticeAtStartIsAnExtensionsFindingWhoseEnterCopiesTheInstallCommand(t *testing.T) {
	m := healthRig(t)
	sendNotice(m, "info", qmdNoticeText)
	check(m)
	if findingIDs(m) != "notice.requires qmd" {
		t.Fatalf("findings %s", findingIDs(m))
	}
	run(m, m.openHealth())
	out := screen(m)
	if !strings.Contains(out, "Extensions") || !strings.Contains(out, "pi-memory needs qmd for its search") || !strings.Contains(out, "attention") {
		t.Fatalf("listed under Extensions as attention:\n%s", out)
	}
	if prev := strings.Join(m.dialogs.Top().Preview, "\n"); !strings.Contains(prev, "Install qmd (either works)") || !strings.Contains(prev, "Enter copies: npm install -g @tobilu/qmd") {
		t.Fatalf("pi-memory's own text and the command:\n%s", prev)
	}
	var copied string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/bin/wl-copy", nil }, Run: func(_ string, _ []string, in string) error { copied = in; return nil }}
	pressRun(m, "enter")
	if copied != "npm install -g @tobilu/qmd" || m.picker == "health" {
		t.Errorf("copied %q picker %q", copied, m.picker)
	}
}

func TestNoticesAfterTheFirstTurnAreNotStartUpFindings(t *testing.T) {
	m := healthRig(t)
	m.Update(ev("agent_start", `{}`))
	sendNotice(m, "warning", "something said mid-session")
	check(m)
	if len(m.hth.findings) != 0 {
		t.Errorf("a notice from a turn is not what Pi said when it started: %+v", m.hth.findings)
	}
}

func TestAnExtensionThatFailedToLoadIsBroken(t *testing.T) {
	m := healthRig(t)
	m.exts = nil
	m.Update(ev("extension_error", `{"extensionPath":"/x/pi-broken/index.ts","event":"session_start","error":"boom"}`))
	m.exts = append(m.exts, piExt("pi-broken", "/x/pi-broken"))
	check(m)
	if findingIDs(m) != "ext.pi-broken" || m.hth.findings[0].State != health.Broken {
		t.Fatalf("%+v", m.hth.findings)
	}
}

func TestAToolThatFailedFourOfFiveIsFoundUnderTools(t *testing.T) {
	m := healthRig(t)
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("c%d", i)
		m.Update(ev("tool_execution_start", `{"toolCallId":"`+id+`","toolName":"mcp__docs__search","args":{"q":"x"}}`))
		isErr := i != 3
		text := "HTTP 401 unauthorized"
		if !isErr {
			text = "ok"
		}
		m.Update(ev("tool_execution_end", fmt.Sprintf(`{"toolCallId":%q,"toolName":"mcp__docs__search","result":{"content":[{"type":"text","text":%q}]},"isError":%v}`, id, text, isErr)))
	}
	check(m)
	if findingIDs(m) != "tool.mcp__docs__search" {
		t.Fatalf("findings %s", findingIDs(m))
	}
	f := m.hth.findings[0]
	if f.Found != "mcp__docs__search failed 4 of 5: HTTP 401 unauthorized" || f.Area != "Tools" || f.State != health.Attention {
		t.Errorf("%+v", f)
	}
}

func TestAHeavyFixedContextIsFoundWhenTheCompanionHasSizes(t *testing.T) {
	be := &fakeBackend{ctxSupport: ContextReady}
	be.ctxSizes = ContextSizes{Seen: true, Shape: "chat-messages", System: 200_000, Tools: []Sized{{Name: "t", Chars: 80_000}}}
	be.respond = func(cmd map[string]any) (rpc.Response, error) {
		if cmd["type"] == "get_session_stats" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"contextUsage":{"tokens":70000,"contextWindow":200000,"percent":35}}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}
	m := newModel(be)
	m.agentDir, m.cwd = t.TempDir(), t.TempDir()
	conversation(m, 1)
	check(m)
	if findingIDs(m) != "context.fixed" || !strings.Contains(m.hth.findings[0].Found, "35%") {
		t.Fatalf("%+v", m.hth.findings)
	}
}

func TestWithoutSizesTheContextCheckSaysItWasNotCheckedAndFindsNothing(t *testing.T) {
	for name, be := range map[string]*fakeBackend{
		"no companion":    {ctxSupport: ContextNoBridge},
		"no request yet":  {ctxSupport: ContextReady, ctxSizes: ContextSizes{Seen: false}},
		"an older bridge": {ctxSupport: ContextOldBridge},
	} {
		m := newModel(be)
		m.agentDir, m.cwd = t.TempDir(), t.TempDir()
		conversation(m, 1)
		check(m)
		if len(m.hth.findings) != 0 || len(m.hth.notes) != 1 || !strings.Contains(m.hth.notes[0], "fixed context was not checked") {
			t.Errorf("%s: findings %v notes %v", name, m.hth.findings, m.hth.notes)
		}
		run(m, m.openHealth())
		if !strings.Contains(screen(m), "fixed context was not checked") {
			t.Errorf("%s: the window says so:\n%s", name, screen(m))
		}
	}
}

func TestASkillCollisionIsListedWithBothPathsAndWhichOnePiLoaded(t *testing.T) {
	m := healthRig(t)
	m.skillInv, m.skillInvOK = skills.Inventory{Skills: []skills.Skill{
		{Name: "review", File: "/b/review/SKILL.md", Description: "d", Enabled: true, Collision: "/a/review/SKILL.md"},
	}}, true
	check(m)
	if findingIDs(m) != "skill.collision.review" {
		t.Fatalf("%s", findingIDs(m))
	}
	run(m, m.openHealth())
	prev := strings.Join(m.dialogs.Top().Preview, "\n")
	if !strings.Contains(prev, "/a/review/SKILL.md") || !strings.Contains(prev, "/b/review/SKILL.md") || !strings.Contains(prev, "loaded") {
		t.Errorf("\n%s", prev)
	}
	pressRun(m, "enter")
	if m.picker != "settings" || m.set.tab != setSkills {
		t.Errorf("Enter opens the Skills tab: picker %q tab %d", m.picker, m.set.tab)
	}
}

func TestUpdatesAreInformationAndNotFindings(t *testing.T) {
	m := healthRig(t)
	m.upd.res = map[string]packages.Status{"a": {Kind: "npm", Latest: "2", Newer: true}, "b": {Kind: "npm", Latest: "3", Newer: true}}
	m.piNewer = "1.6.0"
	check(m)
	if len(m.hth.findings) != 0 {
		t.Fatalf("updates are not findings: %+v", m.hth.findings)
	}
	run(m, m.openHealth())
	out := screen(m)
	if !strings.Contains(out, "2 extension updates available") || !strings.Contains(out, "Pi 1.6.0 is available") {
		t.Errorf("\n%s", out)
	}
	if _, n := health.Worst(m.hth.findings); n != 0 {
		t.Error("the sidebar and header count no finding")
	}
}

func TestADoctorFindingFromTheProfileIsListedAndTheMachineIsNot(t *testing.T) {
	m := healthRig(t)
	m.healthDoctor = func(agent string) []doctor.Finding {
		return []doctor.Finding{{Level: doctor.Fail, Name: "settings", Text: "settings.json is not valid JSON"}, {Level: doctor.Warn, Name: "wl-copy", Text: "not found (copy)"}}
	}
	check(m)
	if findingIDs(m) != "doctor.settings" || m.hth.findings[0].State != health.Broken {
		t.Fatalf("%+v", m.hth.findings)
	}
}

// ---- the window's shape ----

func TestHealthWindowGoldensAt100x30And40x10(t *testing.T) {
	m := healthRig(t)
	sendNotice(m, "info", qmdNoticeText)
	m.healthDoctor = func(string) []doctor.Finding {
		return []doctor.Finding{{Level: doctor.Fail, Name: "settings", Text: "settings.json is not valid JSON"}}
	}
	m.skillInv, m.skillInvOK = skills.Inventory{Skills: []skills.Skill{{Name: "x", File: "/s/x/SKILL.md", Description: "", Enabled: true}}}, true
	check(m)
	run(m, m.openHealth())
	m.cwd = "/work/proj" // the mode line shows the folder, and a temp folder is different on every machine
	for _, sz := range [][2]int{{100, 30}, {40, 10}} {
		m.Resize(sz[0], sz[1])
		rows := strings.Split(m.Render(), "\n")
		if len(rows) != sz[1] {
			t.Fatalf("%v: %d rows", sz, len(rows))
		}
		for i, r := range rows {
			if w := ansi.StringWidth(r); w > sz[0] {
				t.Errorf("%v: row %d is %d wide", sz, i, w)
			}
		}
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) { golden.RequireEqual(t, []byte(screen(m))) })
	}
}

// ---- at a glance ----

func glanceModel(t *testing.T, w, h int, findings ...health.Finding) *Model {
	t.Helper()
	m := healthRig(t)
	m.Resize(w, h)
	m.sessionName = "a session"
	m.hth = healthState{checked: true, findings: findings}
	return m
}

var (
	oneAttention = health.Finding{ID: "a", Area: "Skills", State: health.Attention, Found: "a skill has no description"}
	oneBroken    = health.Finding{ID: "b", Area: "Profile", State: health.Broken, Found: "settings.json is not valid JSON"}
)

func TestTheSidebarsHealthLineIsQuietWithNothingAndShowsTheMarkAndCountOtherwise(t *testing.T) {
	cases := map[string][]health.Finding{"none": nil, "one attention": {oneAttention}, "broken and attention": {oneBroken, oneAttention}}
	for name, fs := range cases {
		m := glanceModel(t, 160, 45, fs...)
		out := sideText(m)
		switch name {
		case "none":
			if !strings.Contains(out, "✓ profile healthy") {
				t.Errorf("%s: a quiet line:\n%s", name, out)
			}
		case "one attention":
			if !strings.Contains(out, "! 1 finding") {
				t.Errorf("%s:\n%s", name, out)
			}
		default:
			if !strings.Contains(out, "✗ 2 findings") {
				t.Errorf("%s:\n%s", name, out)
			}
		}
		t.Run(name, func(t *testing.T) { golden.RequireEqual(t, []byte(out)) })
	}
	// the line is coloured by the worst state
	m := glanceModel(t, 160, 45, oneBroken, oneAttention)
	lines := m.sidebarRegion(m.Layout().Sidebar)
	if !strings.Contains(lines, m.styles.Err.Render("✗ 2 findings")) {
		t.Errorf("a broken finding colours the line in the error colour")
	}
	if line, _ := glanceModel(t, 160, 45, oneAttention).healthLine(); line.Kind.Style(&m.styles).GetForeground() == m.styles.Err.GetForeground() {
		t.Error("attention is not the error colour")
	}
}

func TestNoHealthLineUntilTheChecksHaveRun(t *testing.T) {
	m := healthRig(t)
	if _, ok := m.healthLine(); ok || strings.Contains(sideText(m), "healthy") {
		t.Error("a quiet line before anything was checked would be a claim nobody made")
	}
}

func TestEnterOnTheHealthLineOpensTheWindow(t *testing.T) {
	m := glanceModel(t, 160, 45, oneBroken, oneAttention)
	m.Render()
	pressRun(m, "alt+d")
	if flat := sidebarFlat(m); len(flat) == 0 || flat[0].Ref != "view:health" {
		t.Fatalf("the health line is the first selectable entry: %+v", flat)
	}
	pressRun(m, "enter")
	if m.picker != "health" {
		t.Fatalf("picker %q", m.picker)
	}
}

func TestTheHeaderShowsABadgeBeforeTheDetailsHintWithoutOpeningTheWindow(t *testing.T) {
	m := glanceModel(t, 100, 30, oneBroken, oneAttention)
	m.sidebarShown = false
	first := strings.Split(screen(m), "\n")[0]
	if i, j := strings.Index(first, "✗ 2"), strings.Index(first, "ctrl+d open"); i < 0 || j < i {
		t.Fatalf("the badge is left of the hint: %q", first)
	}
	if m.picker == "health" {
		t.Error("the window is not open")
	}
	clean := glanceModel(t, 100, 30)
	clean.sidebarShown = false
	if first := strings.Split(screen(clean), "\n")[0]; strings.Contains(first, "✗") || strings.Contains(first, "!") {
		t.Errorf("no badge with nothing wrong: %q", first)
	}
	// and in the details panel's upper band
	m.detailsOpen = true
	if band := strings.Split(screen(m), "\n")[0]; !strings.Contains(band, "✗ 2") {
		t.Errorf("the panel's band carries it too: %q", band)
	}
}

func TestClickingTheBadgeOpensTheHealthWindow(t *testing.T) {
	m := glanceModel(t, 100, 30, oneAttention)
	m.sidebarShown = false
	first := strings.Split(screen(m), "\n")[0]
	x := ansi.StringWidth(first[:strings.Index(first, "! 1")]) + 1
	clickAt(m, x, 0)
	if m.picker != "health" {
		t.Errorf("picker %q toast %q", m.picker, m.toast)
	}
}

func TestTheChecksAreRunAtStartAfterTheSkillScanAndWhenATurnEnds(t *testing.T) {
	m := healthRig(t)
	m.healthDoctor = func(string) []doctor.Finding {
		return []doctor.Finding{{Level: doctor.Warn, Name: "pi", Text: "pi is 1.0.0, older than 1.4.0"}}
	}
	run(m, func() tea.Msg { return skillsScanMsg{inv: skills.Inventory{}} })
	if !m.hth.checked || len(m.hth.findings) != 1 {
		t.Fatalf("checked %v findings %d: after the start-up scan", m.hth.checked, len(m.hth.findings))
	}
	m.hth = healthState{}
	_, cmd := m.Update(ev("agent_settled", `{}`))
	run(m, cmd)
	if !m.hth.checked {
		t.Error("a finished turn runs the checks again (tool failures accrue)")
	}
}

// ---- the checks only read ----

func snapshotDir(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, _ := d.Info()
		c, _ := os.ReadFile(p)
		b.WriteString(p + "|" + info.ModTime().String() + "|" + info.Mode().String() + "|" + string(c) + "\n")
		return nil
	})
	return b.String()
}

func TestRunningEveryCheckChangesNothingStartsNoProcessAndMakesNoRequest(t *testing.T) {
	be := &fakeBackend{ctxSupport: ContextReady, ctxSizes: ContextSizes{Seen: true, Shape: "chat-messages", System: 1000}}
	m := newModel(be)
	agent := t.TempDir()
	putFile(t, filepath.Join(agent, "settings.json"), `{"packages":[]}`)
	putFile(t, filepath.Join(agent, "skills", "a", "SKILL.md"), skillMD("a", "d"))
	putFile(t, filepath.Join(agent, "mcp.json"), `{"mcpServers":{"x":{"command":"true"}}}`)
	m.agentDir, m.cwd, m.home = agent, t.TempDir(), t.TempDir()
	m.healthDoctor = nil // the real doctor: it reads files and looks things up on PATH
	conversation(m, 2)
	sendNotice(m, "info", qmdNoticeText)
	// a launcher on PATH that would leave a mark if anything ran it
	bin := t.TempDir()
	marker := filepath.Join(bin, "ran")
	for _, n := range []string{"pi", "git", "wl-copy", "xdg-open", "notify-send"} {
		putFileExec(t, filepath.Join(bin, n), "#!/bin/sh\ntouch "+marker+"\n")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	m.pkgStart = func(op packages.Op) (*packages.Run, error) {
		t.Fatalf("a package command was started: %v", op.Label())
		return nil, nil
	}
	before := snapshotDir(t, agent)
	check(m)
	run(m, m.openHealth())
	check(m)
	if !m.hth.checked {
		t.Fatal("the checks did not run")
	}
	if after := snapshotDir(t, agent); after != before {
		t.Errorf("the profile's folder changed:\n%s\n---\n%s", before, after)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a program was started")
	}
	be.mu.Lock()
	defer be.mu.Unlock()
	for _, c := range be.calls {
		switch c["type"] {
		case "prompt", "steer", "follow_up", "bash", "compact", "set_model", "new_session", "switch_session", "fork", "clone":
			t.Errorf("a check sent %v to Pi", c["type"])
		}
	}
	if len(be.writes) != 0 {
		t.Errorf("a check wrote to Pi: %v", be.writes)
	}
}

func putFileExec(t *testing.T, p, text string) {
	t.Helper()
	putFile(t, p, text)
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func piExt(name, path string) pi.Extension { return pi.Extension{Name: name, Path: path} }

func TestClickingTheBadgeInTheDetailsPanelsBandOpensTheWindowToo(t *testing.T) {
	m := glanceModel(t, 100, 30, oneBroken)
	m.sidebarShown, m.detailsOpen = false, true
	band := strings.Split(screen(m), "\n")[0]
	clickAt(m, ansi.StringWidth(band[:strings.Index(band, "✗ 1")])+1, 0)
	if m.picker != "health" {
		t.Errorf("picker %q", m.picker)
	}
}

func TestTheTracingStatusFeedsTheHealthWindow(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.statuses[health.TracingStatusKey] = "langfuse: off (no keys)"
	if got := m.healthInputs().tracing; got != "langfuse: off (no keys)" {
		t.Fatalf("the status line is an input: %q", got)
	}
	m.statuses[health.TracingStatusKey] = "langfuse ✓"
	if got := health.FromTracing(m.healthInputs().tracing); len(got) != 0 {
		t.Errorf("a plugin that is tracing is fine: %+v", got)
	}
}
