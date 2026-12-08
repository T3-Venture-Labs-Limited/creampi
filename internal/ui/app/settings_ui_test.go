package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// setRig is a model whose agent dir and project exist, with the project trusted
// (or not).
type setRig struct {
	m              *Model
	be             *fakeBackend
	agent, project string
}

func newSetRig(t *testing.T, trusted bool, user, project string) *setRig {
	t.Helper()
	r := &setRig{agent: fixedTemp(t), project: fixedTemp(t), be: &fakeBackend{canReload: true}}
	if user != "" {
		putFile(t, filepath.Join(r.agent, "settings.json"), user)
	}
	if project != "" {
		putFile(t, filepath.Join(r.project, ".pi", "settings.json"), project)
	}
	if trusted {
		putFile(t, filepath.Join(r.agent, "trust.json"), `{"`+r.project+`": true}`)
	}
	r.m = newModel(r.be)
	r.m.Resize(140, 45)
	r.m.agentDir, r.m.cwd = r.agent, r.project
	return r
}

func (r *setRig) dialogText(t *testing.T) string {
	t.Helper()
	return ansi.Strip(dialog.RenderBox(r.m.dialogs.Top(), r.m.w, r.m.h, &r.m.styles))
}

func TestSettingsOpensFromF2AsOneWindowWithItsSections(t *testing.T) {
	r := newSetRig(t, true, "", "")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	run(r.m, cmd)
	if r.m.picker != "settings" || r.m.set.win.title != "Settings" || r.m.set.tab != setSession {
		t.Fatalf("picker %q window %q tab %d", r.m.picker, r.m.set.win.title, r.m.set.tab)
	}
	out := r.dialogText(t)
	for _, section := range []string{"Session", "Models", "Thinking level", "Default model"} {
		if !strings.Contains(out, section) {
			t.Fatalf("%q missing from the one Settings list:\n%s", section, out)
		}
	}
	if len(r.m.dialogs.Top().Tabs) != 0 {
		t.Fatal("Settings is one list, not tabs")
	}
	if !r.m.dialogs.Top().Large {
		t.Fatal("Settings is a large window")
	}
}

func TestSettingsOpensFromThePaletteAndTheSlashCommand(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.openPalette()
	searchText(r.m, "Settings")
	pressRun(r.m, "enter")
	if r.m.picker != "settings" {
		t.Fatalf("palette: picker %q", r.m.picker)
	}
	pressRun(r.m, "esc")
	if r.m.dialogs.Len() != 0 || r.m.set.open {
		t.Fatalf("esc: dialogs %d open %v", r.m.dialogs.Len(), r.m.set.open)
	}
	typeCmd(r.m, "/settings")
	pressRun(r.m, "enter")
	if r.m.picker != "settings" || r.m.ed.Value() != "" {
		t.Fatalf("slash command: picker %q editor %q", r.m.picker, r.m.ed.Value())
	}
}

func TestArrowsWalkTheExtensionsTabsAndStopAtTheEnds(t *testing.T) {
	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setSkills))
	var seen []string
	for i := 0; i < 3; i++ {
		pressRun(r.m, "right")
		seen = append(seen, settingsTabNames[r.m.set.tab])
	}
	if strings.Join(seen, ",") != "Packages,MCP,Tools" {
		t.Fatalf("%v", seen)
	}
	pressRun(r.m, "right")
	if r.m.set.tab != setTools {
		t.Fatal("went past the last tab")
	}
	for i := 0; i < 5; i++ {
		pressRun(r.m, "left")
	}
	if r.m.set.tab != setSkills {
		t.Fatal("went before the first tab")
	}
	pressRun(r.m, "l") // vim keys work too, there is no text field
	if r.m.set.tab != setPackages {
		t.Fatal("l did not move right")
	}
}

func TestF2AlwaysOpensSettingsEvenAfterAnotherWindow(t *testing.T) {
	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setSkills))
	pressRun(r.m, "esc")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	run(r.m, cmd)
	if r.m.set.win.title != "Settings" {
		t.Fatalf("F2 opened %q", r.m.set.win.title)
	}
}

func TestScopeChipsOfferProjectOnlyWhenTrusted(t *testing.T) {
	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setSession))
	out := r.dialogText(t)
	if !strings.Contains(out, "[User]") || !strings.Contains(out, "Project") || strings.Contains(out, "not trusted") {
		t.Fatalf("\n%s", out)
	}
	pressRun(r.m, "s")
	if r.m.set.scope != settings.Project || !strings.Contains(r.dialogText(t), "[Project]") {
		t.Fatalf("scope %q\n%s", r.m.set.scope, r.dialogText(t))
	}
	pressRun(r.m, "s")
	if r.m.set.scope != settings.User {
		t.Fatal("did not toggle back")
	}

	u := newSetRig(t, false, "", "")
	run(u.m, u.m.openSettings(setSession))
	if !strings.Contains(u.dialogText(t), "project not trusted") {
		t.Fatalf("\n%s", u.dialogText(t))
	}
	pressRun(u.m, "s")
	if u.m.set.scope != settings.User || !strings.Contains(u.m.toast, "trusted project") {
		t.Fatalf("scope %q toast %q", u.m.set.scope, u.m.toast)
	}
}

func TestPendingFooterAndApplyKey(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.addPending("skill langfuse off", settings.ApplyReload)
	r.m.addPending("tools: bash removed", settings.ApplyRestart)
	run(r.m, r.m.openSettings(setSession))
	if out := r.dialogText(t); !strings.Contains(out, "2 changes pending (1 need a restart): skill langfuse off, tools: bash removed · a Apply") {
		t.Fatalf("\n%s", out)
	}
	pressRun(r.m, "a")
	if r.be.restarts != 1 || len(r.m.applying.pending) != 0 {
		t.Fatalf("restarts %d pending %v", r.be.restarts, r.m.applying.pending)
	}
	if strings.Contains(r.dialogText(t), "pending") {
		t.Fatal("the footer must clear after Apply")
	}
}

func TestApplyPromptReturnsToTheSettingsScreen(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.working = true
	r.m.addPending("x", settings.ApplyReload)
	run(r.m, r.m.openSettings(setSkills))
	pressRun(r.m, "a")
	if r.m.picker != "applywait" {
		t.Fatalf("picker %q", r.m.picker)
	}
	pressRun(r.m, "esc")
	if r.m.picker != "settings" || r.m.dialogs.Len() != 1 || r.m.set.tab != setSkills {
		t.Fatalf("picker %q dialogs %d", r.m.picker, r.m.dialogs.Len())
	}
	pressRun(r.m, "a")
	pressRun(r.m, "down")
	pressRun(r.m, "down")
	pressRun(r.m, "enter") // Cancel
	if r.m.picker != "settings" {
		t.Fatalf("after Cancel picker %q", r.m.picker)
	}
}

func TestReloadCommandApplies(t *testing.T) {
	r := newSetRig(t, true, "", "")
	typeCmd(r.m, "/reload")
	pressRun(r.m, "enter")
	if r.be.reloads != 1 || r.m.ed.Value() != "" {
		t.Fatalf("reloads %d editor %q", r.be.reloads, r.m.ed.Value())
	}
}

func TestSettingsReadsTheFilesEachTimeItOpens(t *testing.T) {
	r := newSetRig(t, true, `{"steeringMode":"all"}`, "")
	run(r.m, r.m.openSettings(setSession))
	if r.m.set.set.Get("steeringMode").String() != "all" {
		t.Fatal("not read")
	}
	pressRun(r.m, "esc")
	if err := os.WriteFile(filepath.Join(r.agent, "settings.json"), []byte(`{"steeringMode":"one-at-a-time"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(r.m, r.m.openSettings(setSession))
	if r.m.set.set.Get("steeringMode").String() != "one-at-a-time" {
		t.Fatal("stale settings after reopening")
	}
}

func TestSettingsShellGolden(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.addPending("model patterns", settings.ApplyReload)
	run(r.m, r.m.openSettings(setSession))
	golden.RequireEqual(t, []byte(r.dialogText(t)))
}

func TestSettingsShellUntrustedGolden(t *testing.T) {
	r := newSetRig(t, false, "", "")
	run(r.m, r.m.openSettings(setSession))
	golden.RequireEqual(t, []byte(r.dialogText(t)))
}

// readStr returns a file's text; a missing file fails the test.
func readStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ---- Keys tab and command routing (task 2.4) ----

func TestKeysTabListsEveryActionGroupedByFocus(t *testing.T) {
	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setKeys))
	var text []string
	for _, it := range r.m.dialogs.Top().Items {
		text = append(text, it.Label+" | "+it.Hint)
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{"Everywhere", "Editor", "Chat", "Sidebar", "Dialogs", "commands | ctrl+p", "subagent fleet | ctrl+f", "settings | f2", "send | enter"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if r.m.dialogs.Top().Help == "" || !strings.Contains(r.m.dialogs.Top().Help, "fold") {
		t.Fatalf("help %q", r.m.dialogs.Top().Help)
	}
}

func TestTabCommandsOpenTheMatchingTab(t *testing.T) {
	cases := map[string]int{
		"/settings": setSession, "/scoped-models": setModels, "/skills": setSkills, "/extensions": setPackages,
		"/mcp": setMCP, "/memory": setMemory, "/hotkeys": setKeys,
	}
	for cmd, tab := range cases {
		r := newSetRig(t, true, "", "")
		typeText(r.m, "/"+cmd) // the first / opens the commands dialog, the second starts its search
		pressRun(r.m, "enter")
		if r.m.picker != "settings" || r.m.set.tab != tab || r.m.ed.Value() != "" {
			t.Errorf("%s: picker %q tab %d editor %q", cmd, r.m.picker, r.m.set.tab, r.m.ed.Value())
		}
	}
}

func TestCreampiCommandsShadowAnExtensionManagersExtensionsCommand(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.commands = append(r.m.commands, pi.Command{Name: "extensions", Source: "extension"}, pi.Command{Name: "skills", Source: "extension"})
	typeCmd(r.m, "/extensions")
	pressRun(r.m, "enter")
	if r.m.picker != "settings" || r.m.set.tab != setPackages {
		t.Fatalf("the extension's /extensions won: picker %q", r.m.picker)
	}
	if got := strings.Join(r.be.types(), ","); strings.Contains(got, "prompt") {
		t.Fatalf("/extensions was sent to Pi: %s", got)
	}
	for _, e := range r.m.paletteEntries(0, "") { // and it is listed once, as ours
		if e.kind == "command" && (e.command == "extensions" || e.command == "skills") {
			t.Errorf("Pi's /%s is still in the palette", e.command)
		}
	}
}

func TestLoginHandsOverToPlainPiThenRestartsOnTheSameSession(t *testing.T) {
	r := newSetRig(t, true, "", "")
	var got []string
	r.m.execPi = func(args []string, what string) tea.Cmd {
		got = append(args, what)
		return func() tea.Msg { return loginDoneMsg{what: what} }
	}
	typeCmd(r.m, "/login")
	pressRun(r.m, "enter")
	pressRun(r.m, "enter") // the explanation first; the first choice hands the terminal over
	if strings.Join(got, " ") != "--no-session login" {
		t.Fatalf("hand-over %v", got)
	}
	if r.be.restarts != 1 || !strings.Contains(r.m.toast, "restarted") {
		t.Fatalf("restarts %d toast %q", r.be.restarts, r.m.toast)
	}
	typeCmd(r.m, "/logout")
	pressRun(r.m, "enter")
	pressRun(r.m, "enter")
	if r.be.restarts != 2 {
		t.Fatalf("logout restarts %d", r.be.restarts)
	}
}

func TestLoginWaitsForIdle(t *testing.T) {
	r := newSetRig(t, true, "", "")
	called := false
	r.m.execPi = func([]string, string) tea.Cmd { called = true; return nil }
	r.m.working = true
	typeCmd(r.m, "/login")
	pressRun(r.m, "enter")
	pressRun(r.m, "enter")
	if called || !strings.Contains(r.m.toast, "idle") {
		t.Fatalf("called %v toast %q", called, r.m.toast)
	}
}

func TestFailedLoginStillRestartsSoCredentialsAreReread(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.execPi = func(_ []string, what string) tea.Cmd {
		return func() tea.Msg { return loginDoneMsg{what: what, err: errors.New("exit status 1")} }
	}
	typeCmd(r.m, "/login")
	pressRun(r.m, "enter")
	pressRun(r.m, "enter")
	if r.be.restarts != 1 {
		t.Fatalf("restarts %d", r.be.restarts)
	}
}

func TestPlainPiHintsOfferToCopyTheCommand(t *testing.T) {
	for _, name := range []string{"share", "bug"} {
		r := newSetRig(t, true, "", "")
		r.be.file = "/sessions/my session.jsonl"
		typeCmd(r.m, "/"+name)
		pressRun(r.m, "enter")
		out := screen(r.m)
		if r.m.picker != "plainpi" || !strings.Contains(out, "/"+name+" needs plain pi") || !strings.Contains(out, "pi --session '/sessions/my session.jsonl'") {
			t.Fatalf("/%s: picker %q\n%s", name, r.m.picker, out)
		}
		if got := strings.Join(r.be.types(), ","); strings.Contains(got, "prompt") {
			t.Fatalf("/%s was sent to Pi: %s", name, got)
		}
		pressRun(r.m, "esc")
		if r.m.dialogs.Len() != 0 {
			t.Fatal("hint did not close")
		}
	}
}

func TestPlainPiHintCopyAction(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.be.file = "/s/a.jsonl"
	run(r.m, r.m.usePlainPi("share"))
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("copy is not offered")
	}
	if msg, ok := cmd().(copiedMsg); !ok || msg.text != "pi --session /s/a.jsonl" {
		t.Fatalf("%+v", msg)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"/a/b.jsonl": "/a/b.jsonl", "a b": "'a b'", "it's": `'it'\''s'`, "": "''"} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

// ---- search and sections ------------------------

func settingsItems(r *setRig) string {
	var b []string
	for _, it := range r.m.dialogs.Top().Items {
		mark := ""
		if it.Header {
			mark = "# "
		}
		b = append(b, mark+it.Label)
	}
	return strings.Join(b, "|")
}

func TestSlashSearchFiltersRowsKeepingTheirSectionsAndEscClearsIt(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.model, r.m.thinking = "fake/fake-1", "medium"
	run(r.m, r.m.openSettings(setSession))
	all := settingsItems(r)
	if !strings.Contains(all, "# Session") || !strings.Contains(all, "# Models") || !strings.Contains(all, "Thinking level") || !strings.Contains(all, "Default model") {
		t.Fatalf("setup: %s", all)
	}
	pressRun(r.m, "/")
	if top := r.m.dialogs.Top(); !top.Searching {
		t.Fatal("/ should start a search")
	}
	typeText(r.m, "thinking")
	got := settingsItems(r)
	if !strings.Contains(got, "Thinking level") || !strings.Contains(got, "Default thinking level") {
		t.Fatalf("both thinking rows should match: %s", got)
	}
	for _, gone := range []string{"Steering mode", "Auto-compaction", "View models.json", "Default model"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q should be filtered out: %s", gone, got)
		}
	}
	if !strings.Contains(got, "# Session") || !strings.Contains(got, "# Models") {
		t.Fatalf("the sections of the matching rows stay: %s", got)
	}
	if strings.Contains(got, "# Defaults") && !strings.Contains(got, "Default thinking level") {
		t.Fatalf("a sub-header with nothing under it must go: %s", got)
	}
	if !strings.Contains(r.dialogText(t), "/ thinking▌") {
		t.Fatalf("the search text should be shown with a cursor:\n%s", r.dialogText(t))
	}
	// letters typed while searching are text, not keys (j, s, a would otherwise act)
	typeText(r.m, "jsa")
	if got := r.m.dialogs.Top().Filter; got != "thinkingjsa" || r.m.set.scope != settings.User {
		t.Fatalf("search %q scope %q", got, r.m.set.scope)
	}
	pressRun(r.m, "backspace")
	pressRun(r.m, "backspace")
	pressRun(r.m, "backspace")
	pressRun(r.m, "esc") // leaves the search and keeps the filter: the keys are keys again
	if top := r.m.dialogs.Top(); top.Searching || top.Filter != "thinking" || r.m.picker != "settings" {
		t.Fatalf("esc should keep the filter: searching=%v %q picker %q", top.Searching, top.Filter, r.m.picker)
	}
	pressRun(r.m, "esc") // the next esc clears the filter, it does not close the window
	if top := r.m.dialogs.Top(); top.Filter != "" || r.m.picker != "settings" {
		t.Fatalf("esc: search %q picker %q", top.Filter, r.m.picker)
	}
	if settingsItems(r) != all {
		t.Fatal("clearing the search should bring every row back")
	}
	pressRun(r.m, "esc")
	if r.m.set.open {
		t.Fatal("the second esc closes the window")
	}
}

func TestAKeyInASectionWorksThroughTheComposedList(t *testing.T) {
	r := newSetRig(t, true, `{"enabledModels":["gpt-5"]}`, "")
	r.m.model, r.m.thinking = "fake/fake-1", "medium"
	run(r.m, r.m.openSettings(setModels))
	// the highlight starts at the Models section, and its row keys work: n adds a pattern
	if r.m.set.tab != setModels {
		t.Fatalf("opened on tab %d", r.m.set.tab)
	}
	pressRun(r.m, "n")
	if r.m.followUp != "setpattern" {
		t.Fatalf("n in the Models section did nothing: followUp %q", r.m.followUp)
	}
	pressRun(r.m, "esc")
	// moving to a Session row makes the Session keys active (d saves as default)
	r.selectRowLabel(t, "Thinking level")
	pressRun(r.m, "d")
	if r.m.picker != "setsave" {
		t.Fatalf("d on a Session row should preview a save, picker %q", r.m.picker)
	}
	pressRun(r.m, "esc")
	if r.m.dialogs.Top().Cursor == 0 {
		t.Fatal("the highlight should be back where it was after the key")
	}
}

func TestSettingsWindowsAreLargeAndDetailPaneFollowsTheHighlight(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.model, r.m.thinking = "fake/fake-1", "medium"
	r.m.Resize(150, 46)
	run(r.m, r.m.openSettings(setSession))
	w, h := dialog.Size(*r.m.dialogs.Top(), 150, 46)
	if w < 100 || h < 30 {
		t.Fatalf("window %dx%d", w, h)
	}
	r.selectRowLabel(t, "Thinking level")
	if !strings.Contains(strings.Join(r.m.dialogs.Top().Preview, " "), "this session only") {
		t.Fatalf("detail %v", r.m.dialogs.Top().Preview)
	}
}

// ---- Appearance and the layout switch ------------

func cfgRig(t *testing.T) (*setRig, string) {
	t.Helper()
	r := newSetRig(t, true, `{"keep":1}`, "")
	cfg := filepath.Join(t.TempDir(), "creampi", "config.json")
	r.m.configFile = cfg
	r.m.Resize(150, 46)
	r.m.notifyOn = true
	r.m.themeName = "charm"
	// the Omarchy theme reads a colour file; use the fixture so the test does not need Omarchy installed
	r.m.omarchyFile, _ = filepath.Abs(filepath.Join("..", "theme", "testdata", "omarchy-colors.toml"))
	inChat(r.m) // the layout tests need a conversation: the start screen has no sidebar
	return r, cfg
}

func (r *setRig) drainCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if msg := cmd(); msg != nil {
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				r.drainCmd(c)
			}
			return
		}
		r.m.Update(msg)
	}
}

func TestAppearanceRowsTakeEffectAtOnceAndAreSavedToCreampisConfigOnly(t *testing.T) {
	r, cfg := cfgRig(t)
	settingsBefore := r.userFile(t)
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Notifications")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if r.m.notifyOn {
		t.Fatal("notifications should be off at once")
	}
	r.selectRowLabel(t, "Reduced motion")
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if !r.m.reduced {
		t.Fatal("reduced motion should be on at once")
	}
	r.selectRowLabel(t, "Images")
	pressRun(r.m, "enter")
	pressRun(r.m, "down") // auto -> on
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.selectRowLabel(t, "Theme")
	pressRun(r.m, "enter")
	pressRun(r.m, "down") // charm -> omarchy
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if r.m.themeName != "omarchy" {
		t.Fatalf("theme %q", r.m.themeName)
	}
	saved := config.Load(cfg)
	if saved.NotifyOn() || !saved.ReducedMotion || saved.Images != "on" || saved.Theme != "omarchy" {
		t.Fatalf("config %+v", saved)
	}
	if r.userFile(t) != settingsBefore || len(r.m.applying.pending) != 0 {
		t.Fatal("Appearance must not touch Pi's settings or need Apply")
	}
	if got := r.dialogText(t); !strings.Contains(got, "Notifications") || !strings.Contains(got, "off") {
		t.Fatalf("the row should show the new value:\n%s", got)
	}
}

func TestCtrlBSwitchesSidebarAndHeaderAtAnyWideWidthAndRemembersIt(t *testing.T) {
	r, cfg := cfgRig(t)
	m := r.m
	if m.layoutName() != "sidebar" {
		t.Fatalf("starts as %s", m.layoutName())
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.drainCmd(cmd)
	if m.layoutName() != "header" || !strings.Contains(screen(m), "ctrl+d") || strings.Contains(screen(m), "folder") {
		t.Fatalf("header expected:\n%s", screen(m))
	}
	if !config.Load(cfg).Compact {
		t.Fatal("the choice is not saved")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.drainCmd(cmd)
	if m.layoutName() != "sidebar" || config.Load(cfg).Compact {
		t.Fatalf("back to the sidebar: %s compact=%v", m.layoutName(), config.Load(cfg).Compact)
	}
	// a restart keeps it
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.drainCmd(cmd)
	m2 := newModel(&fakeBackend{})
	m2.configFile = cfg
	m2.Resize(150, 46)
	m2.loadConfigFrom(cfg)
	if m2.layoutName() != "header" {
		t.Fatalf("after a restart: %s", m2.layoutName())
	}
}

func TestCtrlBInANarrowWindowSaysWhyNothingChanges(t *testing.T) {
	r, cfg := cfgRig(t)
	r.m.Resize(100, 40)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.drainCmd(cmd)
	if !strings.Contains(r.m.toast, "at least 120") || r.m.layoutName() != "header" {
		t.Fatalf("toast %q layout %s", r.m.toast, r.m.layoutName())
	}
	if _, err := os.Stat(cfg); err == nil {
		t.Fatal("a refused switch must not write the config")
	}
}

func TestCtrlDOpensDetailsOnlyUnderTheHeader(t *testing.T) {
	r, _ := cfgRig(t)
	m := r.m
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.detailsOpen || !strings.Contains(m.toast, "ctrl+b") {
		t.Fatalf("with the sidebar showing ctrl+d only explains: details=%v toast=%q", m.detailsOpen, m.toast)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.drainCmd(cmd)
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if !m.detailsOpen {
		t.Fatal("ctrl+d should open the details under the header")
	}
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.detailsOpen {
		t.Fatal("and close them again")
	}
}

func TestAltBOpensBtwAndCtrlBDoesNot(t *testing.T) {
	r, _ := cfgRig(t)
	r.m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if r.m.btw != nil {
		t.Fatal("ctrl+b must not open the /btw dialog any more")
	}
	r.m.SetBtwStarter(func(btw.Options) (side, error) { return &fakeSide{}, nil })
	r.m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if r.m.btw == nil {
		t.Fatal("alt+b opens it")
	}
}

// ---- the Shortcuts window: folding groups and finding a key -

func TestShortcutsGroupsFoldAndUnfoldWithEnter(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.Resize(150, 46)
	run(r.m, r.m.openSettings(setKeys))
	if txt := r.dialogText(t); !strings.Contains(txt, "▾ Everywhere") || !strings.Contains(txt, "▾ Editor") {
		t.Fatalf("groups should start open:\n%s", txt)
	}
	// the cursor starts on the first group row: enter folds it
	pressRun(r.m, "enter")
	txt := r.dialogText(t)
	if !strings.Contains(txt, "▸ Everywhere") {
		t.Fatalf("the group did not fold:\n%s", txt)
	}
	if strings.Contains(txt, "toggle sidebar") && strings.Contains(txt, "ctrl+b") {
		t.Fatalf("a folded group should hide its keys:\n%s", txt)
	}
	if !strings.Contains(txt, "▾ Editor") {
		t.Fatal("other groups stay open")
	}
	pressRun(r.m, "enter")
	if !strings.Contains(r.dialogText(t), "▾ Everywhere") {
		t.Fatal("a second enter unfolds")
	}
}

func TestShortcutsSearchFindsTheSidebarKeyEvenInAFoldedGroup(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.Resize(150, 46)
	run(r.m, r.m.openSettings(setKeys))
	pressRun(r.m, "enter") // fold Everywhere
	typeText(r.m, "/")
	typeText(r.m, "sidebar")
	txt := r.dialogText(t)
	if !strings.Contains(txt, "ctrl+b") {
		t.Fatalf("the key that switches the sidebar should be listed:\n%s", txt)
	}
	pressRun(r.m, "esc") // leaves the search
	pressRun(r.m, "esc") // clears the filter
	if !strings.Contains(r.dialogText(t), "▸ Everywhere") {
		t.Fatalf("the fold survives a search:\n%s", r.dialogText(t))
	}
}

func TestShortcutsWindowGolden(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.Resize(130, 40)
	run(r.m, r.m.openSettings(setKeys))
	pressRun(r.m, "down")
	pressRun(r.m, "down") // somewhere inside the first group
	golden.RequireEqual(t, []byte(maskPathLines(screen(r.m))))
}

// ---- the scope line only where it applies --------------

func TestScopeLineShowsOnlyWhereItAppliesAndAppearanceSaysWhereItIsSaved(t *testing.T) {
	r, _ := cfgRig(t)
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Theme")
	out := r.dialogText(t)
	if strings.Contains(out, "save to") || !strings.Contains(out, "saved in creampi's config") {
		t.Fatalf("Appearance row:\n%s", out)
	}
	if strings.Contains(out, "s scope") {
		t.Fatalf("no scope key on an Appearance row:\n%s", out)
	}
	r.selectRowLabel(t, "Steering mode")
	out = r.dialogText(t)
	if !strings.Contains(out, "save to") || !strings.Contains(out, "s scope") || strings.Contains(out, "saved in creampi's config") {
		t.Fatalf("Session row:\n%s", out)
	}
}

func TestScopeKeyOnAnAppearanceRowDoesNotSwitchTheScope(t *testing.T) {
	r, _ := cfgRig(t)
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Theme")
	before := r.m.set.scope
	r.press("s")
	if r.m.set.scope != before || !strings.Contains(r.m.toast, "scope applies") {
		t.Fatalf("scope %v toast %q", r.m.set.scope, r.m.toast)
	}
}

func TestMemoryAndShortcutsWindowsShowNoScope(t *testing.T) {
	r, _ := cfgRig(t)
	for _, tab := range []int{setMemory, setKeys} {
		run(r.m, r.m.openSettings(tab))
		if out := r.dialogText(t); strings.Contains(out, "save to") || strings.Contains(out, "s scope") {
			t.Fatalf("tab %d shows a scope:\n%s", tab, out)
		}
		r.press("esc")
	}
}

func TestModeLineGlyphsRowSwitchesAtOnceAndIsSavedToCreampisConfigOnly(t *testing.T) {
	r, cfg := cfgRig(t)
	settingsBefore := r.userFile(t)
	if !r.m.powerline {
		t.Fatal("powerline glyphs are the default")
	}
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Mode line glyphs")
	if !strings.Contains(r.dialogText(t), "powerline") {
		t.Fatalf("the row should show the current style:\n%s", r.dialogText(t))
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.press("down", "enter") // powerline, plain: choose plain
	if r.m.powerline {
		t.Fatal("the mode line should switch to plain at once")
	}
	for i := 0; i < 5 && !strings.Contains(readStr(t, cfg), "plain"); i++ {
		r.drainCmd(r.m.saveConfig(func(*config.File) {}))
	}
	if got := config.Load(cfg); got.ModeLineGlyphs != "plain" || got.PowerlineOn() {
		t.Fatalf("config %+v", got)
	}
	if r.userFile(t) != settingsBefore {
		t.Fatal("Pi's settings.json must not change")
	}
}

func TestOpenRowsAreSavedToCreampisConfigAndAnUnknownKeySurvivesTheSave(t *testing.T) {
	r, cfg := cfgRig(t)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(`{"someFutureKey":{"a":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Links open in")
	if out := r.dialogText(t); !strings.Contains(out, "system") {
		t.Fatalf("the row shows the default:\n%s", out)
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.press("down", "enter") // system, terminal-browser
	for i := 0; i < 5 && config.Load(cfg).Open.URLs == ""; i++ {
		r.drainCmd(r.m.saveConfig(func(*config.File) {}))
	}
	got := config.Load(cfg)
	if got.Open.URLs != "terminal-browser" || !got.Open.TerminalBrowser() {
		t.Fatalf("config %+v", got)
	}
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Panes open")
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	r.press("down", "enter") // right, down
	for i := 0; i < 5 && config.Load(cfg).Open.Split == ""; i++ {
		r.drainCmd(r.m.saveConfig(func(*config.File) {}))
	}
	if got := config.Load(cfg); !got.Open.Below() {
		t.Fatalf("config %+v", got)
	}
	if b := readStr(t, cfg); !strings.Contains(b, "someFutureKey") {
		t.Fatalf("a key this build does not know was removed by a save from Settings:\n%s", b)
	}
}

func TestAgentGuideRowIsSavedToCreampisConfigAndIsOnByDefault(t *testing.T) {
	r, cfg := cfgRig(t)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	run(r.m, r.m.openSettings(setAppearance))
	r.selectRowLabel(t, "Agent guide")
	if out := r.dialogText(t); !strings.Contains(out, "Agent guide") || !strings.Contains(out, "on") || !strings.Contains(out, "creampi") {
		t.Fatalf("the row shows on by default:\n%s", out)
	}
	if !config.Load(cfg).AgentGuideOn() {
		t.Fatal("on without the key")
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if got := config.Load(cfg); got.AgentGuideOn() || got.AgentGuide == nil {
		t.Fatalf("one press switches it off and saves false: %+v", got)
	}
	b, _ := os.ReadFile(cfg)
	if !strings.Contains(string(b), `"agentGuide": false`) {
		t.Errorf("the file says %s", b)
	}
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drainCmd(cmd)
	if !config.Load(cfg).AgentGuideOn() {
		t.Fatal("a second press switches it on")
	}
}
