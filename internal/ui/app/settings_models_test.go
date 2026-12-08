package app

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func modelsRig(t *testing.T, trusted bool, user, project string) *setRig {
	t.Helper()
	r := newSetRig(t, trusted, user, project)
	r.m.models = []modelInfo{
		{ID: "claude-sonnet-4", Name: "Claude Sonnet 4", Provider: "anthropic"},
		{ID: "claude-opus-4", Name: "Claude Opus 4", Provider: "anthropic"},
		{ID: "gpt-5", Name: "GPT-5", Provider: "openai"},
		{ID: "fake-1", Name: "fake-1", Provider: "fake"},
	}
	run(r.m, r.m.openSettings(setModels))
	return r
}

func (r *setRig) press(keys ...string) {
	for _, k := range keys {
		pressRun(r.m, k)
	}
}

// rowIndex finds a row by kind (and text) in whichever section of the open window has it
// and returns its index in the composed list.
func (r *setRig) rowIndex(t *testing.T, kind string, text string) int {
	t.Helper()
	for si, sec := range r.m.set.secs {
		for ri, row := range sec.rows {
			if row.kind != kind || (text != "" && row.text != text) {
				continue
			}
			for i, e := range r.m.set.entries {
				if e.sec == si && e.rel == ri {
					return i
				}
			}
		}
	}
	t.Fatalf("no %s row %q in the open window", kind, text)
	return -1
}

func (r *setRig) selectRow(t *testing.T, kind, text string) {
	t.Helper()
	r.m.dialogs.Top().Cursor = r.rowIndex(t, kind, text)
	r.m.refreshSettings()
}

func (r *setRig) userFile(t *testing.T) string {
	return readStr(t, filepath.Join(r.agent, "settings.json"))
}

func TestModelsTabShowsDefaultsPatternsAndSources(t *testing.T) {
	r := modelsRig(t, true,
		`{"defaultProvider":"anthropic","defaultModel":"claude-sonnet-4","enabledModels":["anthropic/*sonnet*","gpt-5","nothing-here-at-all"]}`,
		`{"defaultThinkingLevel":"high"}`)
	var all []string
	for _, it := range r.m.dialogs.Top().Items { // the list scrolls: read every item
		all = append(all, it.Label+" "+it.Hint)
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"anthropic/claude-sonnet-4 · user", "high · project", "anthropic/*sonnet*", "1 model", "no models match", "+ add a pattern", "View models.json"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
}

func TestPatternPreviewListsMatchesBeforeSaving(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	if r.m.followUp != "setpattern" {
		t.Fatalf("follow %q", r.m.followUp)
	}
	typeText(r.m, "anthropic/*sonnet*")
	out := screen(r.m)
	if !strings.Contains(out, "matches 1 of 4 available") || !strings.Contains(out, "anthropic/claude-sonnet-4") {
		t.Fatalf("no live preview:\n%s", out)
	}
	if strings.Contains(out, "claude-opus-4") {
		t.Fatal("the preview lists a model the pattern does not match")
	}
	if got := r.userFile(t); got != `{}` {
		t.Fatalf("typing wrote the file: %s", got)
	}
	// the preview follows the text
	for i := 0; i < len("anthropic/*sonnet*"); i++ {
		r.m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	typeText(r.m, "anthropic/*")
	if out := screen(r.m); !strings.Contains(out, "matches 2 of 4") {
		t.Fatalf("\n%s", out)
	}
}

func TestAddingAPatternPreviewsThenSavesAndNeedsARestart(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels":["gpt-5"],"keep":{"a":1}}`, ``)
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "anthropic/*sonnet*")
	r.press("enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "enabledModels") || !strings.Contains(screen(r.m), "anthropic/*sonnet*") {
		t.Fatalf("no save preview, picker %q:\n%s", r.m.picker, screen(r.m))
	}
	if strings.Contains(r.userFile(t), "sonnet") {
		t.Fatal("written before the user chose Save")
	}
	r.press("down", "enter")
	got := r.userFile(t)
	if !strings.Contains(got, `"enabledModels":["gpt-5","anthropic/*sonnet*"]`) || !strings.Contains(got, `"keep":{"a":1}`) {
		t.Fatalf("file:\n%s", got)
	}
	if len(r.m.applying.pending) != 1 || r.m.applying.pending[0].Needs != settings.ApplyRestart {
		t.Fatalf("pending %+v", r.m.applying.pending)
	}
	if !strings.Contains(screen(r.m), "model patterns") || !strings.Contains(screen(r.m), "need a restart") {
		t.Fatalf("footer missing:\n%s", screen(r.m))
	}
	if r.m.picker != "settings" {
		t.Fatalf("picker %q", r.m.picker)
	}
}

func TestCancelAtThePreviewWritesNothing(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels":["gpt-5"]}`, ``)
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "x")
	r.press("enter", "enter") // Cancel is first
	if r.userFile(t) != `{"enabledModels":["gpt-5"]}` || len(r.m.applying.pending) != 0 || r.m.picker != "settings" {
		t.Fatalf("file %s pending %v picker %q", r.userFile(t), r.m.applying.pending, r.m.picker)
	}
}

func TestEditAndRemoveAPattern(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels":["gpt-5","fake/fake-1"]}`, ``)
	r.selectRow(t, "pattern", "gpt-5")
	r.press("enter")
	if top := r.m.dialogs.Top(); top.Text != "gpt-5" {
		t.Fatalf("not prefilled: %q", top.Text)
	}
	r.m.dialogs.Top().Text = "gpt-*"
	r.press("enter", "down", "enter")
	if got := r.userFile(t); !strings.Contains(got, `"enabledModels":["gpt-*","fake/fake-1"]`) {
		t.Fatalf("edit: %s", got)
	}
	r.selectRow(t, "pattern", "fake/fake-1")
	r.press("d", "down", "enter")
	if got := r.userFile(t); !strings.Contains(got, `"enabledModels":["gpt-*"]`) {
		t.Fatalf("remove: %s", got)
	}
	r.selectRow(t, "pattern", "gpt-*")
	r.press("d", "down", "enter")
	if got := r.userFile(t); strings.Contains(got, "enabledModels") {
		t.Fatalf("removing the last pattern should remove the key (all models): %s", got)
	}
}

func TestProjectScopeWritesTheProjectFileAndResetRemovesTheKey(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels":["gpt-5"]}`, ``)
	r.press("s") // project scope
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "fake-1")
	r.press("enter", "down", "enter")
	if got := r.userFile(t); got != `{"enabledModels":["gpt-5"]}` {
		t.Fatalf("the user file changed: %s", got)
	}
	proj := readStr(t, filepath.Join(r.project, ".pi", "settings.json"))
	if !strings.Contains(proj, `"enabledModels"`) || !strings.Contains(proj, "gpt-5") || !strings.Contains(proj, "fake-1") {
		t.Fatalf("project file: %s", proj)
	}
	if !strings.Contains(screen(r.m), "project") {
		t.Fatalf("the source label must say project:\n%s", screen(r.m))
	}
	r.selectRow(t, "pattern", "fake-1")
	r.press("r", "down", "enter") // reset at project scope
	proj = readStr(t, filepath.Join(r.project, ".pi", "settings.json"))
	if strings.Contains(proj, "enabledModels") {
		t.Fatalf("reset did not remove the key: %s", proj)
	}
	if r.m.set.set.Get("enabledModels").Source.Layer != settings.User {
		t.Fatal("the row must show the inherited user value after a reset")
	}
}

func TestDefaultModelPickerSavesTheDefaultWithoutSwitchingTheSession(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	r.selectRow(t, "defmodel", "")
	r.press("enter")
	if r.m.picker != "model" || r.m.modelPickFor != "default" {
		t.Fatalf("picker %q for %q", r.m.picker, r.m.modelPickFor)
	}
	searchText(r.m, "gpt")
	r.press("enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "defaultModel") {
		t.Fatalf("picker %q:\n%s", r.m.picker, screen(r.m))
	}
	r.press("down", "enter")
	got := r.userFile(t)
	if !strings.Contains(got, `"defaultProvider":"openai"`) || !strings.Contains(got, `"defaultModel":"gpt-5"`) {
		t.Fatalf("file: %s", got)
	}
	for _, c := range r.be.types() {
		if c == "set_model" {
			t.Fatal("choosing a default must not switch this session's model")
		}
	}
	if len(r.m.applying.pending) != 0 {
		t.Fatalf("a default for new sessions needs no Apply: %v", r.m.applying.pending)
	}
	if r.m.modelPickFor != "" {
		t.Fatal("the picker mode leaked")
	}
}

func TestEscFromTheDefaultModelPickerReturnsToSettings(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	r.selectRow(t, "defmodel", "")
	r.press("enter", "esc")
	if r.m.picker != "settings" || r.m.modelPickFor != "" || r.m.dialogs.Len() != 1 {
		t.Fatalf("picker %q for %q dialogs %d", r.m.picker, r.m.modelPickFor, r.m.dialogs.Len())
	}
}

func TestDefaultThinkingLevelIsChosenFromTheList(t *testing.T) {
	r := modelsRig(t, true, `{"defaultThinkingLevel":"low"}`, ``)
	r.selectRow(t, "defthinking", "")
	r.press("enter")
	if r.m.picker != "setenum" || !strings.Contains(screen(r.m), "current") {
		t.Fatalf("picker %q", r.m.picker)
	}
	r.press("down", "down", "enter")
	r.press("down", "enter")
	if got := r.userFile(t); !strings.Contains(got, `"defaultThinkingLevel":"high"`) {
		t.Fatalf("file: %s", got)
	}
}

func TestModelsJSONViewHidesSecretsAndNeverShowsAuth(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	putFile(t, filepath.Join(r.agent, "models.json"), `{"providers":{"x":{"baseUrl":"https://u:p4ss@h/v1","apiKey":"sk-REAL-KEY-999","headers":{"Authorization":"Bearer tok123"},"models":[{"id":"m1"}]}}}`)
	putFile(t, filepath.Join(r.agent, "auth.json"), `{"anthropic":{"access":"AUTH-SECRET-TOKEN"}}`)
	r.selectRow(t, "viewmodels", "")
	r.press("enter")
	var lines []string // the dialog scrolls: read every line, not just the 8 visible
	for _, it := range r.m.dialogs.Top().Items {
		lines = append(lines, it.Label)
	}
	out := screen(r.m) + "\n" + strings.Join(lines, "\n")
	for _, secret := range []string{"sk-REAL-KEY-999", "p4ss", "tok123", "AUTH-SECRET-TOKEN"} {
		if strings.Contains(out, secret) {
			t.Fatalf("leaked %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, settings.Hidden) || !strings.Contains(out, `"id": "m1"`) {
		t.Fatalf("the structure should be visible:\n%s", out)
	}
	r.press("esc")
	if r.m.picker != "settings" {
		t.Fatalf("picker %q", r.m.picker)
	}
}

func TestModelsJSONMissingOrBrokenIsExplained(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	r.selectRow(t, "viewmodels", "")
	r.press("enter")
	if !strings.Contains(r.m.toast, "no models.json") {
		t.Fatalf("toast %q", r.m.toast)
	}
	putFile(t, filepath.Join(r.agent, "models.json"), `{broken`)
	r.press("enter")
	if !strings.Contains(r.m.toast, "does not parse") {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestOpenInEditorUsesTheEditorWhileIdleAndOffersApply(t *testing.T) {
	r := modelsRig(t, true, `{}`, ``)
	var opened string
	r.m.execEditor = func(p string) tea.Cmd { opened = p; return func() tea.Msg { return editorDoneMsg{path: p} } }
	putFile(t, filepath.Join(r.agent, "models.json"), `{"providers":{}}`)
	r.selectRow(t, "editmodels", "")
	r.m.working = true
	r.press("enter")
	if opened != "" || !strings.Contains(r.m.toast, "idle") {
		t.Fatalf("opened %q toast %q", opened, r.m.toast)
	}
	r.m.working = false
	r.press("enter")
	if opened != filepath.Join(r.agent, "models.json") {
		t.Fatalf("opened %q", opened)
	}
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "models.json") {
		t.Fatalf("pending %v", r.m.applying.pending)
	}
	// a file the user left broken is flagged
	putFile(t, filepath.Join(r.agent, "models.json"), `{oops`)
	r.m.Update(editorDoneMsg{path: filepath.Join(r.agent, "models.json")})
	if !strings.Contains(r.m.toast, "no longer parses") {
		t.Fatalf("toast %q", r.m.toast)
	}
}

func TestModelsTabGolden(t *testing.T) {
	r := modelsRig(t, true,
		`{"defaultProvider":"anthropic","defaultModel":"claude-sonnet-4","enabledModels":["anthropic/*sonnet*","gpt-5"]}`, ``)
	r.selectRow(t, "pattern", "anthropic/*sonnet*")
	golden.RequireEqual(t, []byte(r.dialogText(t)))
}

func TestBrokenSettingsFileIsReportedNotOverwritten(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels": [`, ``)
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "x")
	r.press("enter")
	if r.m.picker == "setsave" || !strings.Contains(r.m.toast, "can't save") || !strings.Contains(r.m.toast, "line") {
		t.Fatalf("picker %q toast %q", r.m.picker, r.m.toast)
	}
	if r.userFile(t) != `{"enabledModels": [` {
		t.Fatal("the broken file was touched")
	}
}

func TestChangedOnDiskAsksAgainFromTheScreen(t *testing.T) {
	r := modelsRig(t, true, `{"enabledModels":["gpt-5"]}`, ``)
	r.selectRow(t, "addpattern", "")
	r.press("enter")
	typeText(r.m, "fake-1")
	r.press("enter")
	// plain Pi edits the file while the preview is open
	putFile(t, filepath.Join(r.agent, "settings.json"), `{"enabledModels":["gpt-5","openai/*"],"theme":"dark"}`)
	r.press("down", "enter")
	if r.m.picker != "setsave" || !strings.Contains(screen(r.m), "Changed on disk") || !strings.Contains(screen(r.m), "openai/*") {
		t.Fatalf("no second question, picker %q:\n%s", r.m.picker, screen(r.m))
	}
	if strings.Contains(r.userFile(t), "fake-1") {
		t.Fatal("saved without asking again")
	}
	r.press("down", "enter")
	got := r.userFile(t)
	if !strings.Contains(got, `"theme":"dark"`) || !strings.Contains(got, "fake-1") {
		t.Fatalf("file: %s", got)
	}
}
