package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func agentFile(name, desc string, extra ...string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n" + strings.Join(extra, "") + "---\nYou are " + name + ".\n"
}

// agRig is a profile with pi-subagents installed (builtin reviewer, scout, worker), a user
// agent, and the Agents window open on it.
func agRig(t *testing.T, user, project string, install bool) *setRig {
	t.Helper()
	pk := `"npm:pi-subagents"`
	if !install {
		pk = ""
	}
	if user == "" {
		user = `{"packages":[` + pk + `]}`
	} else {
		user = strings.Replace(user, "%PKGS%", pk, 1)
	}
	r := newSetRig(t, true, user, project)
	r.m.Resize(160, 50)
	r.m.home = t.TempDir()
	if install {
		dir := filepath.Join(r.agent, "npm", "node_modules", "pi-subagents")
		putFile(t, filepath.Join(dir, "package.json"), `{"name":"pi-subagents","version":"0.73.1"}`)
		putFile(t, filepath.Join(dir, "agents", "reviewer.md"), agentFile("reviewer", "Code review specialist", "model: claude-haiku-4-5\n", "thinking: high\n", "tools: read, grep\n"))
		putFile(t, filepath.Join(dir, "agents", "scout.md"), agentFile("scout", "Fast recon"))
		putFile(t, filepath.Join(dir, "agents", "worker.md"), agentFile("worker", "Implements"))
		putFile(t, filepath.Join(r.agent, "agents", "planner.md"), agentFile("planner", "Plans work", "async: false\n"))
	}
	r.drainAll(t, r.m.openSettings(setAgents))
	return r
}

func (r *setRig) selectAgent(t *testing.T, name string) {
	t.Helper()
	for i, row := range r.m.ag.rows {
		if row.kind == "agent" && row.agent == name {
			r.m.dialogs.Top().Cursor = i
			r.m.refreshSettings()
			return
		}
	}
	t.Fatalf("no agent row %q in %+v", name, r.m.ag.rows)
}

func (r *setRig) selectField(t *testing.T, key string) {
	t.Helper()
	for i, row := range r.m.ag.rows {
		if row.kind == "field" && row.key == key {
			r.m.dialogs.Top().Cursor = i
			r.m.refreshSettings()
			return
		}
	}
	t.Fatalf("no field row %q", key)
}

func (r *setRig) rowsText() string {
	var b []string
	for _, it := range r.m.dialogs.Top().Items {
		b = append(b, it.Label+" | "+it.Hint)
	}
	return strings.Join(b, "\n")
}

func TestTheAgentsWindowListsEveryAgentGroupedBySourceWithItsModel(t *testing.T) {
	r := agRig(t, "", ``, true)
	got := r.rowsText()
	for _, want := range []string{"pi-subagents 0.73.1 · 4 agents", "Subagent settings", "User agents", "planner | inherits", "Builtin agents", "reviewer | claude-haiku-4-5 · high", "scout | inherits", "worker | inherits"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Index(got, "User agents") > strings.Index(got, "Builtin agents") {
		t.Errorf("higher-priority sources first:\n%s", got)
	}
}

func TestAnAgentThatHidesAnotherSaysSo(t *testing.T) {
	r := agRig(t, "", ``, true)
	putFile(t, filepath.Join(r.agent, "agents", "reviewer.md"), agentFile("reviewer", "my reviewer"))
	r.m.reloadAgentsNow()
	if got := r.rowsText(); !strings.Contains(got, "reviewer | inherits · hides 1") || !strings.Contains(got, "User agents") {
		t.Fatalf("%s", got)
	}
	r.selectAgent(t, "reviewer")
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, "hides  ") || !strings.Contains(pv, "pi-subagents/agents/reviewer.md") {
		t.Fatalf("the details name the file it hides:\n%s", pv)
	}
}

func TestWithoutPiSubagentsTheWindowSaysSo(t *testing.T) {
	r := agRig(t, "", ``, false)
	if got := r.rowsText(); !strings.Contains(got, "pi-subagents is not installed") || strings.Contains(got, "Builtin agents") {
		t.Fatalf("%s", got)
	}
}

func TestEnterOpensTheFieldsWithWhereEachValueComesFromAndEscGoesBack(t *testing.T) {
	r := agRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"openai/gpt-5.6-luna"}}}}`, ``, true)
	r.selectAgent(t, "reviewer")
	r.press("enter")
	got := r.rowsText()
	for _, want := range []string{"reviewer · builtin", "Model | openai/gpt-5.6-luna · user override", "Tools | read, grep · agent file", "Prompt mode | replace · default", "System prompt |"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	r.press("esc")
	if r.m.ag.open != "" || !strings.Contains(r.rowsText(), "Builtin agents") {
		t.Fatalf("esc returns to the list:\n%s", r.rowsText())
	}
	if r.m.picker != "settings" {
		t.Fatalf("the window stays open: %q", r.m.picker)
	}
}

func TestChangingAModelOnTheFlyWritesOneOverrideAndLeavesTheFileAlone(t *testing.T) {
	r := agRig(t, `{"packages":[%PKGS%],"theme":"dark"}`, ``, true)
	builtin := filepath.Join(r.agent, "npm", "node_modules", "pi-subagents", "agents", "reviewer.md")
	before := readStr(t, builtin)
	r.selectAgent(t, "reviewer")
	r.press("enter")
	r.selectField(t, "model")
	r.press("enter")
	r.clearInput()
	typeText(r.m, "anthropic/claude-opus-5-5")
	r.press("enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "subagents.agentOverrides.reviewer.model") || !strings.Contains(screen(r.m), "claude-opus-5-5") {
		t.Fatalf("the preview shows the key and value (picker %q):\n%s", r.m.picker, screen(r.m))
	}
	if strings.Contains(r.userFile(t), "agentOverrides") {
		t.Fatal("written before Save")
	}
	r.press("down", "enter")
	got := r.userFile(t)
	if !strings.Contains(got, `"reviewer":{"model":"anthropic/claude-opus-5-5"}`) || !strings.Contains(got, `"theme":"dark"`) {
		t.Fatalf("file:\n%s", got)
	}
	if readStr(t, builtin) != before {
		t.Fatal("the builtin agent's own file must not change")
	}
	if len(r.m.applying.pending) != 0 {
		t.Fatalf("an agent change needs no Apply: %+v", r.m.applying.pending)
	}
	if !strings.Contains(r.m.toast, "applies to the next subagent run") {
		t.Fatalf("toast %q", r.m.toast)
	}
	if got := r.rowsText(); !strings.Contains(got, "Model | anthropic/claude-opus-5-5 · user override") {
		t.Fatalf("the row shows the override and what it replaced:\n%s", got)
	}
}

func TestResetRemovesTheOverrideAtThatScopeAndTheFilesValueShowsAgain(t *testing.T) {
	r := agRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"a/b","tools":["read"]},"scout":{"model":"c/d"}}}}`, ``, true)
	r.selectAgent(t, "reviewer")
	r.press("enter")
	r.press("R")
	r.press("down", "enter")
	got := r.userFile(t)
	if strings.Contains(got, `"reviewer"`) || !strings.Contains(got, `"scout":{"model":"c/d"}`) {
		t.Fatalf("only reviewer's overrides go:\n%s", got)
	}
	if !strings.Contains(r.rowsText(), "Model | claude-haiku-4-5 · agent file") {
		t.Fatalf("the file's value shows again:\n%s", r.rowsText())
	}
	r.press("R") // nothing left at this scope
	if r.m.picker == "setsave" || !strings.Contains(screen(r.m), "no overrides") {
		t.Fatalf("a reset with nothing to reset says so:\n%s", screen(r.m))
	}
}

func TestOneFieldResetClearsJustThatOverrideAndAFileOnlyFieldIsNotAnOverride(t *testing.T) {
	r := agRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"a/b","tools":["read"]}}}}`, ``, true)
	r.selectAgent(t, "reviewer")
	r.press("enter")
	r.selectField(t, "model")
	r.press("r")
	r.press("down", "enter")
	got := r.userFile(t)
	if strings.Contains(got, `"model":"a/b"`) || !strings.Contains(got, `"tools":["read"]`) {
		t.Fatalf("%s", got)
	}
	// async lives only in the file: a builtin cannot change it without ejecting
	r.selectField(t, "async")
	r.press("enter")
	if r.m.picker == "setsave" || !strings.Contains(r.m.toast, "eject reviewer first") {
		t.Fatalf("toast %q picker %q", r.m.toast, r.m.picker)
	}
}

func TestASwitchTogglesAndAListIsEditedAsCommaSeparatedWords(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.selectAgent(t, "scout")
	r.press("enter")
	r.selectField(t, "inheritSkills")
	r.press("enter") // false -> true
	r.press("down", "enter")
	if !strings.Contains(r.userFile(t), `"scout":{"inheritSkills":true}`) {
		t.Fatalf("%s", r.userFile(t))
	}
	r.selectField(t, "excludeTools")
	r.press("enter")
	r.clearInput()
	typeText(r.m, "bash, write")
	r.press("enter")
	r.press("down", "enter")
	if !strings.Contains(r.userFile(t), `"excludeTools":["bash","write"]`) {
		t.Fatalf("%s", r.userFile(t))
	}
	r.selectField(t, "defaultContext")
	r.press("enter", "down", "enter") // fresh -> fork
	r.press("down", "enter")
	if !strings.Contains(r.userFile(t), `"defaultContext":"fork"`) {
		t.Fatalf("%s", r.userFile(t))
	}
}

func TestProjectScopeWritesTheProjectsOverridesOnly(t *testing.T) {
	r := agRig(t, "", `{}`, true)
	userBefore := r.userFile(t)
	r.press("s") // project scope: the project is trusted
	r.selectAgent(t, "scout")
	r.press("enter")
	r.selectField(t, "thinking")
	r.press("enter")
	r.clearInput()
	typeText(r.m, "low")
	r.press("enter")
	r.press("down", "enter")
	if proj := readStr(t, filepath.Join(r.project, ".pi", "settings.json")); !strings.Contains(strings.Join(strings.Fields(proj), ""), `"scout":{"thinking":"low"}`) {
		t.Fatalf("project file:\n%s", proj)
	}
	if r.userFile(t) != userBefore {
		t.Fatal("the user file changed")
	}
}

// ---- the agent's own file ----

func TestAFileOnlyFieldOfYourOwnAgentEditsThatOneLineAfterAPreview(t *testing.T) {
	r := agRig(t, "", ``, true)
	p := filepath.Join(r.agent, "agents", "planner.md")
	before := readStr(t, p)
	r.selectAgent(t, "planner")
	r.press("enter")
	r.selectField(t, "async")
	r.press("enter") // false -> true: an edit of the file
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "async: false") || !strings.Contains(screen(r.m), "async: true") {
		t.Fatalf("a preview of the line (picker %q):\n%s", r.m.picker, screen(r.m))
	}
	if readStr(t, p) != before {
		t.Fatal("written before Save")
	}
	r.press("down", "enter")
	if got, want := readStr(t, p), strings.Replace(before, "async: false", "async: true", 1); got != want {
		t.Fatalf("only that line changes:\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(r.rowsText(), "Runs in the background | true · agent file") {
		t.Fatalf("%s", r.rowsText())
	}
}

func TestAnAgentFileChangedMeanwhileIsNotOverwritten(t *testing.T) {
	r := agRig(t, "", ``, true)
	p := filepath.Join(r.agent, "agents", "planner.md")
	r.selectAgent(t, "planner")
	r.press("enter")
	r.selectField(t, "async")
	r.press("enter") // preview opens
	putFile(t, p, agentFile("planner", "edited elsewhere"))
	elsewhere := readStr(t, p)
	r.press("down", "enter")
	if readStr(t, p) != elsewhere || !strings.Contains(r.m.toast, "changed on disk") {
		t.Fatalf("toast %q file %q", r.m.toast, readStr(t, p))
	}
}

func TestEjectCopiesABuiltinToYourFolderAndItThenWinsAndCanBeEdited(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.selectAgent(t, "worker")
	r.press("E")
	r.press("down", "enter")
	dest := filepath.Join(r.agent, "agents", "worker.md")
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("not ejected: %v (toast %q)", err, r.m.toast)
	}
	if got := r.rowsText(); !strings.Contains(got, "worker | inherits · hides 1") {
		t.Fatalf("it is now a user agent that hides the builtin:\n%s", got)
	}
	r.selectAgent(t, "worker")
	r.press("E")
	if !strings.Contains(r.m.toast, "already your own file") {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestDeleteAsksAndRemovesOnlyYourOwnFile(t *testing.T) {
	r := agRig(t, "", ``, true)
	p := filepath.Join(r.agent, "agents", "planner.md")
	r.selectAgent(t, "planner")
	r.press("D")
	r.press("enter") // Cancel is the default
	if _, err := os.Stat(p); err != nil {
		t.Fatal("cancel must keep the file")
	}
	r.selectAgent(t, "planner")
	r.press("D")
	r.press("down", "enter")
	if _, err := os.Stat(p); err == nil {
		t.Fatal("not deleted")
	}
	r.selectAgent(t, "scout")
	r.press("D")
	if !strings.Contains(r.m.toast, "only your own") {
		t.Fatalf("a builtin cannot be deleted: %q", r.m.toast)
	}
}

func TestNewAgentAsksInTurnAndWritesAFile(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.press("n")
	for _, answer := range []string{"security-review", "Reads diffs for holes", "openai/gpt-5.6-luna", "read, grep", "You review code for security holes."} {
		typeText(r.m, answer)
		r.press("enter")
	}
	p := filepath.Join(r.agent, "agents", "security-review.md")
	want := "---\nname: security-review\ndescription: Reads diffs for holes\nmodel: openai/gpt-5.6-luna\ntools: read, grep\n---\nYou review code for security holes.\n"
	if readStr(t, p) != want {
		t.Fatalf("file:\n%q", readStr(t, p))
	}
	if !strings.Contains(r.rowsText(), "security-review | openai/gpt-5.6-luna") {
		t.Fatalf("it shows in the list:\n%s", r.rowsText())
	}
	r.press("n")
	typeText(r.m, "Bad Name!")
	r.press("enter")
	for i := 0; i < 4; i++ {
		typeText(r.m, "x")
		r.press("enter")
	}
	if !strings.Contains(r.m.toast, "lowercase") {
		t.Fatalf("a bad name is refused: %q", r.m.toast)
	}
}

func TestThePromptOpensTheAgentFileInTheEditorForYourOwnAgentsOnly(t *testing.T) {
	r := agRig(t, "", ``, true)
	var opened []string
	r.m.execEditor = func(path string) tea.Cmd { opened = append(opened, path); return nil }
	r.selectAgent(t, "planner")
	r.press("p")
	r.selectAgent(t, "scout")
	r.press("p")
	if len(opened) != 1 || !strings.HasSuffix(opened[0], "agents/planner.md") {
		t.Fatalf("opened %v", opened)
	}
	if !strings.Contains(r.m.toast, "eject scout") {
		t.Fatalf("toast %q", r.m.toast)
	}
	// editing the file in the editor re-reads the agents
	putFile(t, filepath.Join(r.agent, "agents", "planner.md"), agentFile("planner", "after the editor"))
	r.m.Update(editorDoneMsg{path: filepath.Join(r.agent, "agents", "planner.md")})
	if a := r.m.agentNamed("planner"); a == nil || a.Description != "after the editor" {
		t.Fatalf("%+v", a)
	}
}

// ---- subagent settings and the model allow-list ----

func TestSubagentSettingsAreEditedLikeAnyOtherSettingAndAnAgentHasItsOwnModelAllowList(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.selectRow(t, "agsettings", "")
	r.press("enter")
	if got := r.rowsText(); !strings.Contains(got, "Default model | not set") || !strings.Contains(got, "Model scope: enforce |") {
		t.Fatalf("%s", got)
	}
	r.selectRow(t, "agglobal", "subagents.defaultModel")
	r.press("enter")
	typeText(r.m, "openai-codex/gpt-5.6-luna")
	r.press("enter")
	r.press("down", "enter")
	if !strings.Contains(r.userFile(t), `"defaultModel":"openai-codex/gpt-5.6-luna"`) {
		t.Fatalf("%s", r.userFile(t))
	}
	r.press("esc")
	r.selectAgent(t, "worker")
	r.press("enter")
	r.selectRow(t, "agscope", "allow")
	r.press("enter")
	typeText(r.m, "openai-codex/gpt-5.6-luna, anthropic/*")
	r.press("enter")
	r.press("down", "enter")
	got := strings.Join(strings.Fields(r.userFile(t)), "")
	if !strings.Contains(got, `"modelScope":{"agents":{"worker":{"allow":["openai-codex/gpt-5.6-luna","anthropic/*"]}}}`) {
		t.Fatalf("%s", r.userFile(t))
	}
}

func TestTheAgentsWindowOpensFromTheCommandsDialogTheSlashCommandAndTheFleet(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.press("esc")
	if r.m.picker != "" {
		t.Fatalf("closed: %q", r.m.picker)
	}
	for _, name := range []string{"agents"} {
		if !isLocalCommand(name) {
			t.Errorf("/%s is not a local command", name)
		}
	}
	found := false
	for _, e := range commandTable() {
		if e.label == "Subagent agents" && len(e.slashes) > 0 && e.slashes[0] == "agents" {
			found = true
		}
	}
	if !found {
		t.Error("the commands dialog has no Subagent agents entry")
	}
}

// agentsScreen is what a person reads in the window: the sub line, the list rows and the
// details pane, with the random test folder replaced so the text is the same on every run.
func (r *setRig) agentsScreen() string {
	top := r.m.dialogs.Top()
	var b strings.Builder
	b.WriteString(ansi.Strip(top.Sub) + "\n" + r.rowsText() + "\n--- details\n")
	b.WriteString(strings.Join(top.Preview, "\n") + "\n--- help\n" + top.Help + "\n")
	return strings.ReplaceAll(strings.ReplaceAll(b.String(), r.agent, "<agent>"), r.m.home, "~")
}

func TestAgentsWindowGoldenListAndFieldsAt160x50And100x30(t *testing.T) {
	for _, sz := range [][2]int{{160, 50}, {100, 30}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			r := agRig(t, `{"packages":[%PKGS%],"subagents":{"agentOverrides":{"reviewer":{"model":"openai/gpt-5.6-luna"}},"modelScope":{"allow":["openai/*"]}}}`, ``, true)
			r.m.Resize(sz[0], sz[1])
			r.selectAgent(t, "reviewer")
			list := r.agentsScreen()
			r.press("enter")
			r.selectField(t, "model")
			fields := r.agentsScreen()
			// the whole dialog never exceeds the terminal
			for i, ln := range strings.Split(r.dialogText(t), "\n") {
				if ansi.StringWidth(ln) > sz[0] {
					t.Fatalf("row %d is %d wide at %d", i, ansi.StringWidth(ln), sz[0])
				}
			}
			golden.RequireEqual(t, []byte("== list\n"+list+"\n== fields\n"+fields))
		})
	}
}

// Task 6.5: pi-subagents re-reads agent files and settings by fingerprint before each run, so
// nothing needs Apply: the window says the change applies to the next run, for an override,
// a file edit and a global setting alike, and never adds a pending Apply.
func TestEveryKindOfAgentChangeSaysItAppliesToTheNextRunAndNeedsNoApply(t *testing.T) {
	r := agRig(t, "", ``, true)
	check := func(what string) {
		t.Helper()
		if !strings.Contains(r.m.toast, "applies to the next subagent run") {
			t.Errorf("%s: toast %q", what, r.m.toast)
		}
		if len(r.m.applying.pending) != 0 || strings.Contains(r.m.pendingFooter(), "Apply") && len(r.m.applying.pending) > 0 {
			t.Errorf("%s: pending %+v", what, r.m.applying.pending)
		}
	}
	// an override
	r.selectAgent(t, "scout")
	r.press("enter")
	r.selectField(t, "disabled")
	r.press("enter")
	r.press("down", "enter")
	check("override")
	// a file edit
	r.press("esc")
	r.selectAgent(t, "planner")
	r.press("enter")
	r.selectField(t, "async")
	r.press("enter")
	r.press("down", "enter")
	check("file edit")
	// a global setting
	r.press("esc")
	r.selectRow(t, "agsettings", "")
	r.press("enter")
	r.selectRow(t, "agglobal", "subagents.disableThinking")
	r.press("enter")
	r.press("down", "enter")
	check("global setting")
	// and the field's details say so before it is changed
	r.press("esc")
	r.selectAgent(t, "scout")
	r.press("enter")
	r.selectField(t, "model")
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, "applies to the next subagent run") {
		t.Errorf("details:\n%s", pv)
	}
}

// Found in a live look: a long description or tool list pushed the row past its column and
// over the divider. Rows must stay short; the details pane has the whole value.
func TestLongFieldValuesStayInsideTheirRowAndAreWholeInTheDetails(t *testing.T) {
	r := agRig(t, "", ``, true)
	long := strings.Repeat("a very long description ", 6)
	putFile(t, filepath.Join(r.agent, "agents", "planner.md"), agentFile("planner", long, "tools: read, grep, find, ls, bash, write, contact_supervisor, another_tool\n"))
	r.m.reloadAgentsNow()
	r.selectAgent(t, "planner")
	r.press("enter")
	for _, it := range r.m.dialogs.Top().Items {
		if w := ansi.StringWidth(it.Label + " " + it.Hint); !it.Header && w > 60 {
			t.Errorf("row %q is %d wide", it.Label+" | "+it.Hint, w)
		}
	}
	r.selectField(t, "description")
	if pv := strings.Join(r.m.dialogs.Top().Preview, "\n"); !strings.Contains(pv, strings.TrimSpace(long)) {
		t.Fatalf("the details lose the value:\n%s", pv)
	}
}

// Found in a live look: opening an agent kept the highlight at the list's row number, so the
// first keys landed on the wrong field.
func TestOpeningAnAgentOrGoingBackPutsTheHighlightAtTheTop(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.selectAgent(t, "worker")
	r.press("enter")
	if row, _ := r.m.currentAgRow(); r.m.dialogs.Top().Cursor != 0 || row.key != "description" {
		t.Fatalf("cursor %d row %+v", r.m.dialogs.Top().Cursor, row)
	}
	r.press("down")
	if row, _ := r.m.currentAgRow(); row.key != "model" {
		t.Fatalf("one down from the top is Model: %+v", row)
	}
	r.press("esc")
	if r.m.dialogs.Top().Cursor != 0 || r.m.ag.open != "" {
		t.Fatalf("back on the list: cursor %d", r.m.dialogs.Top().Cursor)
	}
}

func TestNewAgentRefusesABadOrTakenNameAtOnce(t *testing.T) {
	r := agRig(t, "", ``, true)
	r.press("n")
	typeText(r.m, "Bad Name!")
	r.press("enter")
	if !strings.Contains(r.m.toast, "lowercase") || strings.Contains(screen(r.m), "Description (what it is for)") {
		t.Fatalf("toast %q\n%s", r.m.toast, screen(r.m))
	}
	r.press("n")
	typeText(r.m, "planner")
	r.press("enter")
	if !strings.Contains(r.m.toast, "already") {
		t.Fatalf("a name in use: toast %q", r.m.toast)
	}
}
