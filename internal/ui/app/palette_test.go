package app

import (
	"image"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

func TestPaletteListsActionsAndShadowsLocalCommands(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.commands = []pi.Command{
		{Name: "compact", Description: "pi compact", Source: "extension"},
		{Name: "fix-tests", Description: "Fix tests", Source: "extension"},
		{Name: "skill:ponytail", Source: "skill"},
		{Name: "review", Source: "prompt", ArgumentHint: "what to review"},
	}
	m.openPalette()
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "Commands") || !strings.Contains(out, "Skills") {
		t.Fatalf("palette:\n%s", out)
	}
	entries := m.paletteEntries(0, "")
	var sawCompact bool
	for _, e := range entries { // the list scrolls: look at the entries, not the 8 visible rows
		if e.label == "Compact session" {
			sawCompact = true
		}
	}
	if !sawCompact {
		t.Fatal("Compact session is missing from the palette")
	}
	var sawPiCompact, sawFix bool
	for _, e := range entries {
		if e.kind == "command" && e.command == "compact" {
			sawPiCompact = true
		}
		if e.command == "fix-tests" {
			sawFix = true
		}
	}
	if !sawFix {
		t.Fatal("extension command missing from the command tab")
	}
	if sawPiCompact {
		t.Fatal("local compact did not shadow Pi's command")
	}
	skills := m.paletteEntries(1, "")
	if len(skills) != 1 || skills[0].label != "ponytail" {
		t.Fatalf("skills %+v", skills)
	}
}

func TestPaletteFilterAndCompactStartsCompaction(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	pressRun(m, "ctrl+p")
	if !strings.Contains(screen(m), "Commands") {
		t.Fatal("ctrl+p did not open the palette")
	}
	pressRun(m, "/") // the search is idle until "/" starts it
	for _, r := range "comp" {
		pressRun(m, string(r))
	}
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "Compact session") || strings.Contains(out, "Quit") {
		t.Fatalf("filter:\n%s", out)
	}
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "optional instructions") {
		t.Fatalf("compact should ask for instructions:\n%s", screen(m))
	}
	pressRun(m, "f")
	pressRun(m, "enter")
	got := be.types()
	var instr string
	be.mu.Lock()
	for _, c := range be.calls {
		if c["type"] == "compact" {
			instr, _ = c["customInstructions"].(string)
		}
	}
	be.mu.Unlock()
	if !contains(got, "compact") || instr != "f" {
		t.Fatalf("calls %v instructions %q", got, instr)
	}
}

func TestArgumentCommandPrefillsTheEditor(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.commands = []pi.Command{{Name: "review", Source: "prompt", ArgumentHint: "what"}}
	m.openPalette()
	top := m.dialogs.Top()
	top.SetTab(2)
	m.refreshPalette()
	pressRun(m, "enter")
	if m.dialogs.Len() != 0 || m.ed.Value() != "/review " {
		t.Fatalf("dialog %d editor %q", m.dialogs.Len(), m.ed.Value())
	}
}

func TestPaletteGolden(t *testing.T) {
	m := newModel(&fakeBackend{})
	f := m.paletteFrame("comp", 0, 0)
	f.Items = []dialog.Item{{Label: "Compact session", Hint: "creampi"}, {Label: "Copy last reply", Hint: "creampi"}}
	got := ansi.Strip(dialog.Render(f, 48, &m.styles))
	golden.RequireEqual(t, []byte(got))
}

// ---- keys on rows, every command listed, up to 14 rows --

func TestEveryRowShowsItsKeyFromTheKeyTableNotThePlaceName(t *testing.T) {
	want := map[string]string{"Resume": "ctrl+s", "Subagent fleet": "ctrl+f", "Model": "ctrl+l", "Thinking": "ctrl+t",
		"Toggle sidebar / header": "ctrl+b", "Settings": "f2", "Keyboard shortcuts": "f1", "Ask a side question": "alt+b"}
	m := newModel(&fakeBackend{})
	got := map[string]string{}
	for _, e := range m.paletteEntries(0, "") {
		got[e.label] = e.hint
		if e.hint == "creampi" {
			t.Errorf("%q still shows the place name", e.label)
		}
	}
	for label, key := range want {
		if got[label] != key {
			t.Errorf("%s shows %q, want %q", label, got[label], key)
		}
	}
	for _, c := range commandTable() {
		if c.keyID != "" && keyFor(c.keyID) == "" {
			t.Errorf("%s names key %q, which is not in the key table", c.label, c.keyID)
		}
	}
}

func TestPaletteHasTheLayoutAndAppActions(t *testing.T) {
	m := newModel(&fakeBackend{})
	have := map[string]string{}
	for _, e := range m.paletteEntries(0, "") {
		have[e.label] = e.action
	}
	for label, action := range map[string]string{"Toggle sidebar / header": "toggle", "Themes": "theme", "Keyboard shortcuts": "local", "Quit": "quit"} {
		if have[label] != action {
			t.Errorf("%q: action %q, want %q", label, have[label], action)
		}
	}
}

func TestToggleFromThePaletteSwitchesTheLayoutLikeCtrlB(t *testing.T) {
	r, _ := cfgRig(t)
	before := r.m.layoutName()
	r.m.openPalette()
	searchText(r.m, "toggle")
	run(r.m, r.m.runPalette())
	if r.m.layoutName() == before {
		t.Fatalf("still %s", before)
	}
}

func TestPaletteListsUpToFourteenRowsOnATallScreenAndEightOnASmallOne(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	m.openPalette()
	rows := func() int {
		n := 0
		for _, ln := range strings.Split(screen(m), "\n") {
			for _, c := range commandTable() {
				if strings.Contains(ln, "│ "+c.label) {
					n++
					break
				}
			}
		}
		return n
	}
	if got := rows(); got != 14 {
		t.Fatalf("%d rows at 140x50, want 14", got)
	}
	m.Resize(100, 24)
	if got := rows(); got < 8 || got > 12 {
		t.Fatalf("%d rows at 100x24", got)
	}
}

func TestPaletteSaysWhatTheHighlightedCommandDoesAndHowItIsTyped(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	m.openPalette()
	searchText(m, "memory")
	if out := screen(m); !strings.Contains(out, "/memory · memory files and what is injected") {
		t.Fatalf("\n%s", out)
	}
}

func TestEveryCreampiCommandIsInTheCommandsTabOnce(t *testing.T) {
	m := newModel(&fakeBackend{})
	count := map[string]int{}
	for _, e := range m.paletteEntries(0, "") {
		if e.command != "" {
			count[e.command]++
		}
		for _, n := range e.names[min(1, len(e.names)):] { // the other slash names of an action
			count[n]++
		}
	}
	for name := range localCommands {
		if name == "exit" { // an alias of quit
			continue
		}
		if count[name] != 1 {
			t.Errorf("/%s is in the Commands tab %d times", name, count[name])
		}
	}
}

func TestEveryPiCommandThatIsNotASkillOrPromptIsListedOnceWithItsDescription(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.commands = []pi.Command{
		{Name: "review", Description: "review the diff", Source: "extension"},
		{Name: "deploy", Description: "ship it", Source: "extension"},
		{Name: "skill:ponytail", Description: "keep it small", Source: "skill"},
		{Name: "weekly", Description: "weekly report", Source: "prompt"},
		{Name: "model", Description: "Pi's own model command", Source: "builtin"}, // creampi has its own
	}
	count, desc := map[string]int{}, map[string]string{}
	for _, e := range m.paletteEntries(0, "") {
		if e.kind == "command" {
			count[e.command]++
			desc[e.command] = e.desc
		}
	}
	for _, name := range []string{"review", "deploy"} {
		if count[name] != 1 || desc[name] == "" {
			t.Errorf("/%s listed %d times with description %q", name, count[name], desc[name])
		}
	}
	for _, name := range []string{"skill:ponytail", "weekly", "model"} {
		if count[name] != 0 {
			t.Errorf("%s must not be in the Commands tab", name)
		}
	}
}

// ---- / opens the commands dialog; skills are typed, not run --

func slashModel(t *testing.T) (*Model, *fakeBackend) {
	t.Helper()
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(140, 50)
	m.commands = []pi.Command{
		{Name: "skill:ponytail", Description: "keep it small", Source: "skill"},
		{Name: "skill:diagnose-crash", Description: "why did it crash", Source: "skill", ArgumentHint: "<program>"},
		{Name: "weekly", Description: "weekly report", Source: "prompt"},
		{Name: "review", Description: "review the diff", Source: "extension"},
	}
	return m, be
}

func TestSlashOnAnEmptyPromptOpensTheCommandsDialogAndIsNotTyped(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	if !m.palette || m.dialogs.Top() == nil || m.dialogs.Top().Tab != 0 {
		t.Fatalf("palette %v", m.palette)
	}
	if m.ed.Value() != "" {
		t.Fatalf("the / must not be typed: %q", m.ed.Value())
	}
	if m.compl.open {
		t.Fatal("no inline list any more")
	}
	pressRun(m, "esc")
	if m.dialogs.Top() != nil || m.ed.Value() != "" {
		t.Fatalf("esc leaves the prompt empty: %q", m.ed.Value())
	}
}

func TestSlashAfterOtherTextAndInAPasteIsOrdinaryText(t *testing.T) {
	m, _ := slashModel(t)
	typeText(m, "see ")
	pressRun(m, "/")
	if m.dialogs.Top() != nil || m.ed.Value() != "see /" {
		t.Fatalf("dialog %v value %q", m.dialogs.Top() != nil, m.ed.Value())
	}
	m2, _ := slashModel(t)
	m2.Update(tea.PasteMsg{Content: "/tmp/some/file"})
	if m2.dialogs.Top() != nil || m2.ed.Value() == "" {
		t.Fatalf("a paste is text: dialog %v value %q", m2.dialogs.Top() != nil, m2.ed.Value())
	}
}

func TestSkillsAreNotInTheCommandsTabButAreInTheSkillsTab(t *testing.T) {
	m, _ := slashModel(t)
	for _, e := range m.paletteEntries(0, "") {
		if e.kind == "skill" {
			t.Fatalf("a skill is in the Commands tab: %+v", e)
		}
	}
	if got := m.paletteEntries(1, "ponytail"); len(got) != 1 || got[0].desc != "keep it small" {
		t.Fatalf("%+v", got)
	}
}

func TestSearchFindsSkillsPromptsAndCommandsFromAnyTab(t *testing.T) {
	m, _ := slashModel(t)
	for tab := 0; tab < 3; tab++ {
		got := m.paletteEntries(tab, "ponytail")
		if len(got) != 1 || got[0].kind != "skill" {
			t.Fatalf("tab %d: searching a skill finds %+v", tab, got)
		}
		found := false
		for _, e := range m.paletteEntries(tab, "resume") {
			found = found || e.label == "Resume"
		}
		if !found {
			t.Fatalf("tab %d: searching a command does not find Resume", tab)
		}
	}
	// the showing tab's matches come first: "review" is an extension command and a skill
	m.commands = append(m.commands, pi.Command{Name: "skill:review-code", Source: "skill"})
	if got := m.paletteEntries(1, "review"); len(got) != 2 || got[0].kind != "skill" || got[1].kind != "command" {
		t.Fatalf("from Skills: %+v", got)
	}
	if got := m.paletteEntries(0, "review"); len(got) != 2 || got[0].kind != "command" || got[1].kind != "skill" {
		t.Fatalf("from Commands: %+v", got)
	}
	for _, e := range m.paletteEntries(1, "new session") { // an action with no key still says where it is from
		if e.hint == "" {
			t.Fatalf("a row from another tab has no hint: %+v", e)
		}
	}
}

func TestChoosingASkillFoundFromTheCommandsTabTypesIt(t *testing.T) {
	m, be := slashModel(t)
	m.openPalette()
	searchText(m, "ponytail")
	pressRun(m, "enter")
	if m.ed.Value() != "/skill:ponytail " || len(sentToPi(be)) != 0 {
		t.Fatalf("prompt %q sent %v", m.ed.Value(), sentToPi(be))
	}
}

func TestChoosingASkillTypesItAndSendsNothingWhetherOrNotItTakesAnArgument(t *testing.T) {
	for _, name := range []string{"ponytail", "diagnose-crash"} {
		m, be := slashModel(t)
		pressRun(m, "/")
		pressRun(m, "tab") // the Skills tab
		searchText(m, name)
		pressRun(m, "enter")
		if m.ed.Value() != "/skill:"+name+" " {
			t.Fatalf("%s: prompt %q", name, m.ed.Value())
		}
		if m.focus != keys.Editor || m.dialogs.Top() != nil {
			t.Fatalf("%s: the prompt should have focus and the dialog be closed", name)
		}
		if got := be.types(); len(got) != 0 {
			t.Fatalf("%s: something was sent to Pi: %v", name, got)
		}
		typeText(m, "extra words")
		if m.ed.Value() != "/skill:"+name+" extra words" {
			t.Fatalf("typing continues after the skill: %q", m.ed.Value())
		}
	}
}

func TestChoosingAPromptTemplateAlsoOnlyTypesIt(t *testing.T) {
	m, be := slashModel(t)
	pressRun(m, "/")
	pressRun(m, "tab")
	pressRun(m, "tab")
	pressRun(m, "enter")
	if m.ed.Value() != "/weekly " || len(be.types()) != 0 {
		t.Fatalf("prompt %q sent %v", m.ed.Value(), be.types())
	}
}

func TestSpaceAfterACompleteNameHandsOverToThePrompt(t *testing.T) {
	cases := []struct{ typed, want string }{
		{"compact", "/compact "},
		{"sessions", "/sessions "},       // another slash name of the Resume action
		{"ponytail", "/skill:ponytail "}, // a skill, from the Commands tab
		{"weekly", "/weekly "},           // a prompt template
		{"review", "/review "},           // a Pi command
		{"PONYTAIL", "/skill:ponytail "}, // case does not matter
	}
	for _, c := range cases {
		m, _ := slashModel(t)
		pressRun(m, "/")
		searchText(m, c.typed)
		pressRun(m, "space")
		if m.ed.Value() != c.want || m.dialogs.Top() != nil || m.focus != keys.Editor {
			t.Errorf("%q: prompt %q dialog open %v focus %v", c.typed, m.ed.Value(), m.dialogs.Top() != nil, m.focus)
		}
	}
}

func TestSpaceInsideAnIncompleteNameJustFiltersAndAnActionNameHandsNothingOver(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	searchText(m, "pony")
	pressRun(m, "space")
	if m.dialogs.Top() == nil || m.ed.Value() != "" {
		t.Fatalf("an incomplete name stays in the dialog: prompt %q", m.ed.Value())
	}
	m2, _ := slashModel(t)
	pressRun(m2, "/")
	searchText(m2, "Themes") // a command with no typed form
	pressRun(m2, "space")
	if m2.dialogs.Top() == nil || m2.ed.Value() != "" {
		t.Fatalf("Themes cannot be typed: prompt %q", m2.ed.Value())
	}
}

// ---- the mode line fits the width in every state -----

func modeLineOf(m *Model) string {
	lines := strings.Split(screen(m), "\n")
	return strings.TrimRight(lines[len(lines)-1], " ")
}

func TestModeLineIsOneRowThatNeverWrapsOrExceedsTheWidthInEitherGlyphStyle(t *testing.T) {
	for _, powerline := range []bool{true, false} {
		for _, w := range []int{60, 80, 100, 160} {
			for _, working := range []bool{false, true} {
				m := newModel(&fakeBackend{})
				m.powerline = powerline
				m.Resize(w, 30)
				m.list.Append(chat.NewUser("u", "hi")) // a session: not the start screen
				m.working, m.runStart = working, time.Now()
				m.cwd, m.branch, m.model, m.modelName, m.thinking = "/home/u/some/long/folder/name/here", "feature/a-long-branch-name", "p/m", "A Rather Long Model Name", "high"
				m.rate.has, m.rate.tps, m.compactions = true, 48.7, 2
				p := 23.0
				m.percent = &p
				lines := strings.Split(screen(m), "\n")
				if len(lines) != 30 {
					t.Fatalf("%d cols: %d rows", w, len(lines))
				}
				if got := ansi.StringWidth(lines[len(lines)-1]); got > w {
					t.Errorf("powerline=%v %d cols working=%v: %d wide", powerline, w, working, got)
				}
				line := modeLineOf(m)
				for _, must := range []string{map[bool]string{true: "INSERT", false: "INSERT"}[powerline], "23%"} {
					if !strings.Contains(line, must) {
						t.Errorf("powerline=%v %d cols working=%v: %q lacks %q", powerline, w, working, line, must)
					}
				}
				if working && !strings.Contains(line, "s") { // the turn's time is kept at every width
					t.Errorf("%d cols: no elapsed time in %q", w, line)
				}
			}
		}
	}
}

func TestModeLineDropsTheLeastImportantSegmentsFirst(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.powerline = false
	m.list.Append(chat.NewUser("u", "hi"))
	m.cwd, m.branch, m.model, m.modelName = "/home/u/creampi", "main", "p/m", "Fake One"
	m.rate.has, m.rate.tps, m.compactions = true, 48.7, 2
	p := 23.0
	m.percent = &p
	m.Resize(160, 30)
	full := modeLineOf(m)
	for _, want := range []string{"INSERT", "creampi", "main", "Fake One", "↻ 2", "tok/s", "23%"} {
		if !strings.Contains(full, want) {
			t.Fatalf("a wide line has everything, missing %q: %q", want, full)
		}
	}
	order := []string{"tok/s", "↻ 2", "creampi", "main", "Fake One"} // the order they go in
	for _, w := range []int{70, 55, 45, 30, 22} {
		m.Resize(max(w, 60), 30)
		// a smaller width than the minimum screen: ask the line directly
		line := ansi.Strip(m.modeLine(image.Rect(0, 0, w, 1)))
		if ansi.StringWidth(line) > w {
			t.Fatalf("%d wide: %q", w, line)
		}
		if !strings.Contains(line, "INSERT") || !strings.Contains(line, "23%") {
			t.Fatalf("%d wide: the mode block and the context use stay: %q", w, line)
		}
		kept := false // order runs from the first to go to the last: once one is kept, so are the rest
		for _, seg := range order {
			here := strings.Contains(line, seg)
			if kept && !here {
				t.Fatalf("%d wide: %q went while a less important segment stayed: %q", w, seg, line)
			}
			kept = kept || here
		}
	}
}

func TestModeLineSaysMemoryIsSavingAndTheStartScreenIsNotRepeated(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewUser("u", "hi"))
	m.saving = true
	if !strings.Contains(modeLineOf(m), "saving memory…") {
		t.Fatalf("%q", modeLineOf(m))
	}
	l := landingModel(140, 40)
	line := modeLineOf(l)
	if strings.Contains(line, "/home/u/creampi") || strings.Contains(line, "Fake One") || strings.Contains(line, "⎇") {
		t.Fatalf("the start screen already says folder, branch and model: %q", line)
	}
	if !strings.Contains(line, "INSERT") {
		t.Fatalf("the mode block stays on the start screen: %q", line)
	}
}

func TestModeLineBlockFollowsFocusAndTheContextColourFollowsUse(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.list.Append(chat.NewUser("u", "hi"))
	m.Resize(120, 30)
	if !strings.Contains(modeLineOf(m), "INSERT") {
		t.Fatal(modeLineOf(m))
	}
	pressRun(m, "tab")
	if !strings.Contains(modeLineOf(m), "NORMAL") {
		t.Fatal(modeLineOf(m))
	}
	hi := 92.0
	m.percent = &hi
	raw := strings.Split(m.Render(), "\n")
	if last := raw[len(raw)-1]; !strings.Contains(last, "\x1b[") || !strings.Contains(ansi.Strip(last), "92%") {
		t.Fatalf("%q", last)
	}
}

func TestCtrlGOpensNoHelpAnyMore(t *testing.T) {
	for _, focus := range []keys.Focus{keys.Editor, keys.Chat} {
		m := newModel(&fakeBackend{})
		m.Resize(140, 40)
		m.list.Append(chat.NewUser("u", "hi"))
		m.setFocus(focus)
		m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		if m.helpFull || m.dialogs.Len() != 0 {
			t.Fatalf("focus %v: ctrl+g opened something", focus)
		}
	}
}

// The three names a terminal can give ctrl+/ all open the overlay, from the prompt, the chat
// and over an open panel, and the same key (or esc) closes it.
func TestCtrlSlashInAnyOfItsNamesOpensTheOverlayEverywhereAndClosesIt(t *testing.T) {
	names := []tea.KeyPressMsg{
		{Code: '/', Mod: tea.ModCtrl}, // kitty keyboard protocol and modifyOtherKeys
		{Code: '_', Mod: tea.ModCtrl}, // the legacy byte 0x1f
		{Code: '7', Mod: tea.ModCtrl},
	}
	for _, k := range names {
		for _, place := range []string{"prompt", "chat", "panel"} {
			m := newModel(&fakeBackend{})
			m.Resize(140, 40)
			m.list.Append(chat.NewUser("u", "hi"))
			switch place {
			case "chat":
				pressRun(m, "tab")
			case "panel":
				m.openPalette()
			}
			m.Update(k)
			if !m.helpFull {
				t.Fatalf("%s over the %s did not open the overlay", k.String(), place)
			}
			if place == "panel" {
				if out := screen(m); !strings.Contains(out, "COMMANDS") || !regexp.MustCompile(`/\s+search`).MatchString(out) {
					t.Fatalf("the overlay over a panel lists the panel's keys:\n%s", out)
				}
			}
			m.Update(k)
			if m.helpFull {
				t.Fatalf("%s did not close the overlay", k.String())
			}
			if place == "panel" && m.dialogs.Len() != 1 {
				t.Fatal("closing the overlay must leave the panel open")
			}
		}
	}
}

func TestCtrlSlashAsTerminalsReallySendIt(t *testing.T) {
	// the bytes and sequences a terminal sends, through Bubble Tea's own decoder
	for name, seq := range map[string]string{
		"legacy byte 0x1f": "\x1f", "kitty CSI 47;5u": "\x1b[47;5u", "modifyOtherKeys": "\x1b[27;5;47~",
	} {
		var d uv.EventDecoder
		_, ev := d.Decode([]byte(seq))
		kp, ok := ev.(uv.KeyPressEvent)
		if !ok {
			t.Fatalf("%s: decoded as %T", name, ev)
		}
		if !isOverlayKey(kp.String()) {
			t.Errorf("%s arrives as %q, which does not open the overlay", name, kp.String())
		}
	}
}

func TestOverlayAtTheMinimumSizeFitsTheScreen(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(60, 15)
	m.list.Append(chat.NewUser("u", "hi"))
	pressRun(m, "ctrl+/")
	lines := strings.Split(m.Render(), "\n")
	if len(lines) != 15 {
		t.Fatalf("%d rows", len(lines))
	}
	if out := ansi.Strip(m.Render()); !strings.Contains(out, "╰") || !strings.Contains(out, "INSERT  esc close") {
		t.Fatalf("the overlay must keep its title and its bottom border:\n%s", out)
	}
	for _, ln := range lines {
		if ansi.StringWidth(ln) > 60 {
			t.Fatalf("a row is %d wide: %q", ansi.StringWidth(ln), ansi.Strip(ln))
		}
	}
}

func TestTheInsertOverlayNamesShiftEnterOnlyWhereTheTerminalCanSendIt(t *testing.T) {
	for _, enh := range []bool{false, true} {
		m := newModel(&fakeBackend{})
		m.Resize(140, 40)
		m.kbdEnh = enh
		pressRun(m, "ctrl+/")
		out := screen(m)
		want, not := "ctrl+j", "shift+enter"
		if enh {
			want, not = not, want
		}
		if !regexp.MustCompile(regexp.QuoteMeta(want)+`\s+newline`).MatchString(out) || regexp.MustCompile(regexp.QuoteMeta(not)+`\s+newline`).MatchString(out) {
			t.Fatalf("kbdEnh=%v:\n%s", enh, out)
		}
	}
}

func TestPanelOverlayListsThePickersOwnLetters(t *testing.T) {
	m := mgrFixture(t)
	pressRun(m, "ctrl+/")
	out := screen(m)
	for _, want := range []string{"SESSIONS", "rename", "delete", "named sessions only", "j/k"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestQuestionMarkOpensTheOverlayInTheChatAndSidebarButIsTextInThePrompt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.list.Append(chat.NewUser("u", "hi"))
	typeText(m, "?")
	if m.helpFull || m.ed.Value() != "?" {
		t.Fatalf("in the prompt ? is text: overlay %v value %q", m.helpFull, m.ed.Value())
	}
	m.ed.Clear()
	for _, f := range []keys.Focus{keys.Chat, keys.Sidebar} {
		m.setFocus(f)
		typeText(m, "?")
		if !m.helpFull {
			t.Fatalf("? did not open the overlay in %v", f)
		}
		typeText(m, "?")
		if m.helpFull {
			t.Fatalf("? did not close it in %v", f)
		}
	}
}

func TestSettingsKeysTabStillListsEveryBinding(t *testing.T) {
	r := newSetRig(t, true, "", "")
	r.m.Resize(150, 46)
	run(r.m, r.m.openSettings(setKeys))
	var labels []string
	for _, it := range r.m.dialogs.Top().Items {
		labels = append(labels, it.Hint+" "+it.Label)
	}
	all := strings.Join(labels, "\n")
	for _, a := range keys.Table() {
		if !strings.Contains(all, a.Key) {
			t.Errorf("the Keys tab misses %s (%s)", a.Key, a.ID)
		}
	}
}

func TestWhileTheSessionChangedOutsideCtrlGStillForksAndOpensNoHelp(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.outside = []string{"foreign-entry"}
	if out := screen(m); !strings.Contains(out, "ctrl+g fork") {
		t.Fatalf("the status line should still offer the fork:\n%s", out)
	}
	m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	if m.helpFull {
		t.Fatal("ctrl+g must fork here, not open the help")
	}
}

func TestChoosingAnExtensionCommandTypesItAndTheSecondEnterSendsItWithTheArgument(t *testing.T) {
	m, be := slashModel(t)
	pressRun(m, "/")
	searchText(m, "review")
	pressRun(m, "enter")
	if m.ed.Value() != "/review " {
		t.Fatalf("prompt %q", m.ed.Value())
	}
	if m.focus != keys.Editor || m.dialogs.Top() != nil {
		t.Fatal("the prompt should have focus and the dialog be closed")
	}
	if got := be.types(); len(got) != 0 {
		t.Fatalf("choosing the command sent %v", got)
	}
	typeText(m, "full")
	pressRun(m, "enter")
	be.mu.Lock()
	defer be.mu.Unlock()
	var sent string
	for _, c := range be.calls {
		if c["type"] == "prompt" {
			sent, _ = c["message"].(string)
		}
	}
	if sent != "/review full" {
		t.Fatalf("Pi received %q (calls %v)", sent, be.calls)
	}
}

func TestACreampiCommandStillRunsAtOnceAndTheHelpLineSaysWhichRowDoesWhat(t *testing.T) {
	m, _ := slashModel(t)
	pressRun(m, "/")
	searchText(m, "themes")
	if h := m.dialogs.Top().Help; !strings.Contains(h, "enter run") {
		t.Fatalf("help on a creampi row: %q", h)
	}
	pressRun(m, "enter")
	if m.ed.Value() != "" {
		t.Fatalf("a creampi command must not be typed: %q", m.ed.Value())
	}
	if !strings.Contains(ansi.Strip(screen(m)), "Theme") {
		t.Fatalf("the theme picker did not open:\n%s", screen(m))
	}

	m2, _ := slashModel(t)
	pressRun(m2, "/")
	searchText(m2, "review")
	if h := m2.dialogs.Top().Help; !strings.Contains(h, "enter type") {
		t.Fatalf("help on a Pi row: %q", h)
	}
}

func TestOverlayListsReopenAndForkOnlyAfterAnOutsideChange(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	pressRun(m, "ctrl+/")
	if out := screen(m); strings.Contains(out, "re-open session") || strings.Contains(out, "fork session") {
		t.Fatalf("not relevant yet:\n%s", out)
	}
	pressRun(m, "esc")
	m.outside = []string{"x"}
	pressRun(m, "ctrl+/")
	if out := screen(m); !strings.Contains(out, "re-open session") || !strings.Contains(out, "fork session") {
		t.Fatalf("after an outside change they apply:\n%s", out)
	}
}

func TestOverlayKeepsItsBorderAtTheMinimumSizeInEveryPlace(t *testing.T) {
	for _, place := range []string{"prompt", "chat", "panel", "sessions"} {
		m := newModel(&fakeBackend{})
		m.Resize(60, 15)
		m.list.Append(chat.NewUser("u", "hi"))
		switch place {
		case "chat":
			pressRun(m, "tab")
		case "panel":
			m.openPalette()
		case "sessions":
			m = mgrFixture(t)
			m.Resize(60, 15)
		}
		pressRun(m, "ctrl+/")
		out := ansi.Strip(m.Render())
		if strings.Count(out, "\n")+1 != 15 {
			t.Fatalf("%s: %d rows", place, strings.Count(out, "\n")+1)
		}
		top, bottom := strings.Count(out, "╭"), strings.Count(out, "╰")
		if bottom < 1 || top < 1 {
			t.Fatalf("%s: the overlay lost a border:\n%s", place, out)
		}
		for _, ln := range strings.Split(m.Render(), "\n") {
			if ansi.StringWidth(ln) > 60 {
				t.Fatalf("%s: a row is too wide", place)
			}
		}
	}
}
