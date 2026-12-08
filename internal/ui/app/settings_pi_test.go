package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func piRig(t *testing.T, user string) *setRig {
	t.Helper()
	r := modelsRig(t, true, user, ``)
	r.m.Resize(150, 50)
	return r
}

// searchFor types a search into the open Settings window and keeps the filter: Esc leaves
// the search and the keys are keys again (Enter would act on the highlighted row).
func (r *setRig) searchFor(text string) {
	r.press("/")
	typeText(r.m, text)
	r.press("esc")
}

// clearInput empties the text field of an open input dialog.
func (r *setRig) clearInput() {
	for i := 0; i < 40; i++ {
		r.press("backspace")
	}
}

func (r *setRig) saveAtPreview(t *testing.T) {
	t.Helper()
	if r.m.picker != "setsave" {
		t.Fatalf("no save preview (picker %q):\n%s", r.m.picker, screen(r.m))
	}
	r.press("down", "enter")
}

func TestPiSettingsSectionsAreCollapsedUntilOpenedAndNameTheirSettingCount(t *testing.T) {
	r := piRig(t, `{}`)
	var labels []string
	for _, it := range r.m.dialogs.Top().Items {
		labels = append(labels, it.Label)
	}
	all := strings.Join(labels, "|")
	if !strings.Contains(all, "▸ Reasoning and notices") || !strings.Contains(all, "▸ Context and compaction") {
		t.Fatalf("sections:\n%s", all)
	}
	if strings.Contains(all, "Compaction: reserved tokens") {
		t.Fatal("a closed section shows no rows")
	}
	r.selectRow(t, "pisection", settings.SecContext)
	r.press("enter")
	var open []string
	for _, it := range r.m.dialogs.Top().Items {
		open = append(open, it.Label)
	}
	if got := strings.Join(open, "|"); !strings.Contains(got, "▾ Context and compaction") || !strings.Contains(got, "Compaction: reserved tokens") {
		t.Fatalf("opened:\n%s", got)
	}
	r.selectRow(t, "pisection", settings.SecContext)
	r.press("enter")
	for _, it := range r.m.dialogs.Top().Items {
		if strings.Contains(it.Label, "Compaction: reserved tokens") {
			t.Fatal("it closes again")
		}
	}
}

func TestSearchingFindsASettingInsideAClosedSectionByItsLabelOrItsKey(t *testing.T) {
	r := piRig(t, `{}`)
	r.searchFor("reserve")
	out := screen(r.m)
	if !strings.Contains(out, "Compaction: reserved tokens") || !strings.Contains(out, "Branch summary: reserved tokens") {
		t.Fatalf("search by label:\n%s", out)
	}
	if strings.Contains(out, "Retries") {
		t.Fatal("the search should hide what does not match")
	}
	r2 := piRig(t, `{}`)
	r2.searchFor("retry.maxRetries")
	if out := screen(r2.m); !strings.Contains(out, "Retries") {
		t.Fatalf("search by key:\n%s", out)
	}
}

func TestSettingCompactionReserveWritesItAtUserScopeAndShowsItsSource(t *testing.T) {
	r := piRig(t, `{"keep":1}`)
	r.searchFor("reserve")
	r.selectRow(t, "pikey", "compaction.reserveTokens")
	if !strings.Contains(screen(r.m), "16384 · default") {
		t.Fatalf("the row should show the default first:\n%s", screen(r.m))
	}
	r.press("enter")
	r.clearInput()
	typeText(r.m, "32768")
	r.press("enter")
	if !strings.Contains(screen(r.m), "32768") || !strings.Contains(screen(r.m), "compaction.reserveTokens") {
		t.Fatalf("the preview must show the key and the value, not hide a token count:\n%s", screen(r.m))
	}
	if strings.Contains(r.userFile(t), "reserveTokens") {
		t.Fatal("written before Save")
	}
	r.saveAtPreview(t)
	got := r.userFile(t)
	if !strings.Contains(got, `"reserveTokens":32768`) || !strings.Contains(got, `"keep":1`) {
		t.Fatalf("file:\n%s", got)
	}
	r.selectRow(t, "pikey", "compaction.reserveTokens")
	if !strings.Contains(screen(r.m), "32768 · user") {
		t.Fatalf("the row shows the new value and its source:\n%s", screen(r.m))
	}
	if len(r.m.applying.pending) != 1 || r.m.applying.pending[0].Needs != settings.ApplyRestart {
		t.Fatalf("pending %+v", r.m.applying.pending)
	}
}

func TestANumberOutsideItsRangeIsRefusedWithTheRangeAndNothingIsSaved(t *testing.T) {
	r := piRig(t, `{"keep":1}`)
	r.searchFor("autocomplete")
	r.selectRow(t, "pikey", "autocompleteMaxVisible")
	before := r.userFile(t)
	for _, bad := range []string{"200", "2", "many", "7.5"} {
		r.press("enter")
		r.clearInput()
		typeText(r.m, bad)
		r.press("enter")
		if r.m.picker == "setsave" {
			t.Fatalf("%q reached the save preview", bad)
		}
		out := screen(r.m)
		want := "must be from 3 to 20"
		if bad == "many" || bad == "7.5" {
			want = "enter a whole number"
		}
		if !strings.Contains(out, want) || !strings.Contains(out, "nothing saved") {
			t.Fatalf("%q: expected %q:\n%s", bad, want, out)
		}
		if r.userFile(t) != before {
			t.Fatalf("%q changed the file", bad)
		}
	}
	r.press("enter")
	r.clearInput()
	typeText(r.m, "12")
	r.press("enter")
	r.saveAtPreview(t)
	if !strings.Contains(r.userFile(t), `"autocompleteMaxVisible":12`) {
		t.Fatalf("a number in range is saved:\n%s", r.userFile(t))
	}
}

func TestAPerModelCompactionOverrideIsWrittenUnderItsModelAndLeavesOthersAlone(t *testing.T) {
	r := piRig(t, `{"compaction":{"reserveTokens":20000,"modelOverrides":{"openai/gpt-5":{"keepRecentTokens":5000}}}}`)
	r.searchFor("per model")
	r.selectRow(t, "piadd", "compaction.modelOverrides")
	r.press("enter")
	typeText(r.m, "anthropic/claude-opus-5-5")
	r.press("enter") // the model is chosen: now which number
	r.press("enter") // reserveTokens, the first field
	r.clearInput()
	typeText(r.m, "400000")
	r.press("enter")
	r.saveAtPreview(t)
	got := r.userFile(t)
	if strings.Contains(got, `"compaction.modelOverrides"`) {
		t.Fatalf("a dotted key was written as one name instead of nested objects:\n%s", got)
	}
	for _, want := range []string{`"anthropic/claude-opus-5-5":{"reserveTokens":400000}`, `"openai/gpt-5":{"keepRecentTokens":5000}`, `"reserveTokens":20000`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	r.selectRow(t, "pientry", "compaction.modelOverrides")
	if out := screen(r.m); !strings.Contains(out, "anthropic/claude-opus-5-5") || !strings.Contains(out, "reserveTokens 400000") {
		t.Fatalf("the entry row:\n%s", out)
	}
}

func TestAModelNameWithADotIsOneKeyAndRemovingAnEntryLeavesTheRest(t *testing.T) {
	r := piRig(t, `{"modelThinkingLevels":{"openai-codex/gpt-5.6-luna":"high","anthropic/claude-opus-5-5":"low"}}`)
	r.searchFor("thinking level per model")
	for i, row := range r.m.set.rows {
		if row.kind == "pientry" && row.sub == "openai-codex/gpt-5.6-luna" {
			r.m.dialogs.Top().Cursor = i
		}
	}
	r.m.refreshSettings()
	r.press("d")
	r.saveAtPreview(t)
	got := r.userFile(t)
	if strings.Contains(got, "gpt-5.6-luna") || !strings.Contains(got, `"anthropic/claude-opus-5-5":"low"`) {
		t.Fatalf("removing the dotted entry:\n%s", got)
	}
}

func TestASecretSettingShowsOnlyThatItIsSet(t *testing.T) {
	r := piRig(t, `{"httpProxy":"http://user:hunter2@proxy.local:3128"}`)
	r.searchFor("proxy")
	r.selectRow(t, "pikey", "httpProxy")
	out := screen(r.m)
	if !strings.Contains(out, "HTTP proxy") || !strings.Contains(out, "set · user") || strings.Contains(out, "hunter2") || strings.Contains(out, "proxy.local") {
		t.Fatalf("the proxy:\n%s", out)
	}
	r2 := piRig(t, `{}`)
	r2.searchFor("proxy")
	if out := screen(r2.m); !strings.Contains(out, "not set") {
		t.Fatalf("unset:\n%s", out)
	}
	// the preview of a save never prints the value either
	r.selectRow(t, "pikey", "httpProxy")
	r.press("enter")
	r.clearInput()
	typeText(r.m, "http://other:pw2@proxy.local:3128")
	r.press("enter")
	if out := screen(r.m); strings.Contains(out, "pw2") || strings.Contains(out, "hunter2") {
		t.Fatalf("the save preview leaks the proxy:\n%s", out)
	}
}

func TestEnumsBoolsAndMixedEnumsAreWrittenAsTheTypesPiReads(t *testing.T) {
	r := piRig(t, `{}`)
	r.searchFor("hide reasoning")
	r.selectRow(t, "pikey", "hideThinkingBlock")
	r.press("enter") // a switch toggles at once
	r.saveAtPreview(t)
	if !strings.Contains(r.userFile(t), `"hideThinkingBlock":true`) {
		t.Fatalf("bool:\n%s", r.userFile(t))
	}
	r.press("esc") // clears the earlier search
	r.searchFor("hyperlinks")
	r.selectRow(t, "pikey", "terminal.hyperlinks")
	r.press("enter", "down", "down", "enter") // auto, true, false: false
	r.saveAtPreview(t)
	if got := r.userFile(t); !strings.Contains(got, `"hyperlinks":false`) {
		t.Fatalf("a Mixed enum writes a JSON boolean, not the string:\n%s", got)
	}
}

func TestAProjectScopeIsRefusedForASettingPiReadsFromUserSettingsOnly(t *testing.T) {
	r := piRig(t, `{}`)
	r.press("s") // project scope (the project is trusted)
	r.searchFor("proxy")
	r.selectRow(t, "pikey", "httpProxy")
	r.press("enter")
	if out := screen(r.m); !strings.Contains(out, "user settings only") {
		t.Fatalf("expected the refusal:\n%s", out)
	}
}

func TestResetRemovesTheKeyFromThatScopeOnly(t *testing.T) {
	r := piRig(t, `{"retry":{"maxRetries":9},"keep":1}`)
	r.searchFor("retries")
	r.selectRow(t, "pikey", "retry.maxRetries")
	r.press("r")
	r.saveAtPreview(t)
	got := r.userFile(t)
	if strings.Contains(got, "maxRetries") || !strings.Contains(got, `"keep":1`) {
		t.Fatalf("reset:\n%s", got)
	}
}

func TestSettingsGoldenWithTheContextAndNetworkSectionsOpenAt120x40(t *testing.T) {
	r := modelsRig(t, true, `{"compaction":{"reserveTokens":32768},"retry":{"maxRetries":5},"httpProxy":"http://u:p@proxy:3128"}`, ``)
	r.m.Resize(120, 40)
	run(r.m, r.m.openSettings(setPi))
	for _, sec := range []string{settings.SecContext, settings.SecNetwork} {
		r.selectRow(t, "pisection", sec)
		r.press("enter")
	}
	r.selectRow(t, "pikey", "compaction.reserveTokens")
	out := r.dialogText(t)
	if strings.Contains(out, "u:p") {
		t.Fatal("the proxy credentials are on screen")
	}
	golden.RequireEqual(t, []byte(out))
}

// ---- code mode and tool search (task 4.4) ----

func (r *setRig) projectFile(t *testing.T) string {
	t.Helper()
	return readStr(t, filepath.Join(r.project, ".pi", "settings.json"))
}

func toolRig(t *testing.T, user, project string, active ...string) *setRig {
	t.Helper()
	r := newSetRig(t, true, user, project)
	r.m.Resize(150, 50)
	r.be.canSetTools = true
	for _, n := range []string{"codemode", "tool_search", "read", "bash"} {
		on := false
		for _, a := range active {
			on = on || a == n
		}
		// the window reads the inventory from the backend when it opens
		r.be.inventory.ToolInfo = append(r.be.inventory.ToolInfo, ToolInfo{Name: n, Active: on})
	}
	run(r.m, r.m.openSettings(setPi))
	return r
}

func TestTurningCodeModeOffAtProjectScopeWritesMinusCodemodeToTheProjectOnly(t *testing.T) {
	r := toolRig(t, `{"defaultTools":["+codemode","+tool_search"],"keep":1}`, ``, "codemode", "tool_search", "read")
	userBefore := r.userFile(t)
	r.searchFor("code mode")
	r.press("s") // project scope
	r.selectRow(t, "pitool", "codemode")
	if out := screen(r.m); !strings.Contains(out, "Code mode") || !strings.Contains(out, "on · user") {
		t.Fatalf("the row shows the saved state and where it comes from:\n%s", out)
	}
	r.press("enter")
	r.saveAtPreview(t)
	if got := r.projectFile(t); !strings.Contains(strings.Join(strings.Fields(got), ""), `"defaultTools":["-codemode"]`) {
		t.Fatalf("project file:\n%s", got)
	}
	if r.userFile(t) != userBefore {
		t.Fatalf("the user file changed:\n%s", r.userFile(t))
	}
	if len(r.be.toolsSet) == 0 || containsStr(r.be.toolsSet[len(r.be.toolsSet)-1], "codemode") {
		t.Fatalf("the running session still has code mode: %v", r.be.toolsSet)
	}
	if !containsStr(r.be.toolsSet[len(r.be.toolsSet)-1], "tool_search") {
		t.Fatalf("turning one tool off must leave the others: %v", r.be.toolsSet)
	}
	// the project now says off, the user said on
	r.selectRow(t, "pitool", "codemode")
	if out := screen(r.m); !strings.Contains(out, "off · project") {
		t.Fatalf("the row after:\n%s", out)
	}
}

func TestAPlainNameListGainsAndLosesTheToolByName(t *testing.T) {
	r := toolRig(t, `{"defaultTools":["read","bash"]}`, ``, "read", "bash")
	r.searchFor("tool search")
	r.selectRow(t, "pitool", "tool_search")
	if out := screen(r.m); !strings.Contains(out, "off") {
		t.Fatalf("off to start with:\n%s", out)
	}
	r.press("enter")
	r.saveAtPreview(t)
	if got := r.userFile(t); !strings.Contains(got, `"defaultTools":["read","bash","tool_search"]`) {
		t.Fatalf("a plain list gains the plain name:\n%s", got)
	}
	r.selectRow(t, "pitool", "tool_search")
	r.press("enter")
	r.saveAtPreview(t)
	if got := r.userFile(t); !strings.Contains(got, `"defaultTools":["read","bash"]`) || strings.Contains(got, "+tool_search") {
		t.Fatalf("and loses it again:\n%s", got)
	}
}

func TestTheCodeModeRowSaysWhatTheRunningSessionHasAndTheChangeIsPendingUntilApply(t *testing.T) {
	// saved as on, but the running session does not have it yet
	r := toolRig(t, `{"defaultTools":["+codemode"]}`, ``, "read")
	r.searchFor("code mode")
	r.selectRow(t, "pitool", "codemode")
	if out := screen(r.m); !strings.Contains(out, "on · user · now off") {
		t.Fatalf("the live state differs from the saved one:\n%s", out)
	}
	// without a bridge that can switch tools, the change waits for Apply
	r.be.canSetTools = false
	r.press("enter") // turn it off
	r.saveAtPreview(t)
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "codemode") {
		t.Fatalf("pending %+v", r.m.applying.pending)
	}
}

func TestResetClearsThisScopesChoiceAndNothingMoreWhenThereIsNoneItSaysSo(t *testing.T) {
	r := toolRig(t, `{"defaultTools":["+codemode","+tool_search"]}`, ``, "codemode", "tool_search")
	r.searchFor("code mode")
	r.selectRow(t, "pitool", "codemode")
	r.press("r")
	r.saveAtPreview(t)
	got := r.userFile(t)
	if strings.Contains(got, "+codemode") || !strings.Contains(got, "+tool_search") {
		t.Fatalf("reset removed the wrong entry:\n%s", got)
	}
	r.selectRow(t, "pitool", "codemode")
	r.press("r") // there is nothing left to clear at this scope
	if r.m.picker == "setsave" || !strings.Contains(screen(r.m), "nothing to change") {
		t.Fatalf("a reset with nothing to reset must say so, not open a preview:\n%s", screen(r.m))
	}
}

func TestCodeModeBudgetAndModeAreRowsOfTheSameSection(t *testing.T) {
	r := toolRig(t, `{"codemode":{"mode":"only"}}`, ``)
	r.searchFor("code mode")
	out := screen(r.m)
	for _, want := range []string{"Code mode: how tools show", "only · user", "Code mode: description budget", "3000 · default"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}
