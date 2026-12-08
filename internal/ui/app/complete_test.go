package app

import (
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func TestFileCompletionIsFuzzyMarksImagesAndCapsAtTen(t *testing.T) {
	files := []string{"internal/rpc/client.go", "README.md", "assets/logo.png"}
	for i := 0; i < 20; i++ {
		files = append(files, "file"+string(rune('a'+i%26))+".txt")
	}
	got := fileItems(files, "rpccli")
	if len(got) == 0 || got[0].label != "internal/rpc/client.go" {
		t.Fatalf("fuzzy %+v", got)
	}
	imgs := fileItems([]string{"assets/logo.png", "a.go"}, "")
	if !imgs[0].image || imgs[1].image {
		t.Fatalf("image marks %+v", imgs)
	}
	if n := len(fileItems(files, "")); n != 10 {
		t.Fatalf("cap %d", n)
	}
}

func TestAtInsertsTheRelativePath(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.filesCache = []string{"internal/rpc/client.go", "README.md"}
	m.filesFor = m.cwd
	typeText(m, "see @rpccli")
	if !m.compl.open || m.compl.items[0].label != "internal/rpc/client.go" {
		t.Fatalf("offered %+v", m.compl.items)
	}
	pressRun(m, "enter")
	if m.ed.Value() != "see @internal/rpc/client.go " {
		t.Fatalf("inserted %q", m.ed.Value())
	}
}

func TestCompletionGolden(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.compl = completion{open: true, kind: "file", items: []complItem{
		{label: "internal/rpc/client.go"},
		{label: "assets/logo.png", image: true},
	}}
	golden.RequireEqual(t, []byte(ansi.Strip(m.complView(48))+"\n"))
}

// typeCmd puts a whole "/command args" in the prompt, as a paste or the dialog's hand-over does.
func typeCmd(m *Model, text string) {
	m.ed.SetValue(text)
	m.syncCompl()
}

// ---- command argument suggestions ----

type fakeArgs map[string][]ArgSuggestion

func (f fakeArgs) Complete(command, _ string) []ArgSuggestion { return f[command] }

func argModel(t *testing.T, src CompletionSource) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.commands = []pi.Command{
		{Name: "review", Source: "prompt", ArgumentHint: "[focus]"},
		{Name: "ponytail", Source: "extension"},
		{Name: "plain", Source: "extension"},
	}
	m.SetCompletionSource(src)
	return m
}

// typedPrompt puts text in the prompt as the commands dialog does, then lets the popup react.
func typedPrompt(m *Model, text string) {
	m.ed.SetValue(text)
	m.syncCompl()
}

func TestATemplatesArgumentHintShowsAboveThePromptAndGoesOnceArgumentsAreTyped(t *testing.T) {
	m := argModel(t, nil)
	typedPrompt(m, "/review ")
	if got := ansi.Strip(m.complView(60)); got != "[focus]" {
		t.Fatalf("hint %q", got)
	}
	if m.compl.open {
		t.Fatal("a hint is not a list: the keys must reach the prompt")
	}
	typedPrompt(m, "/review auth")
	if m.complView(60) != "" {
		t.Fatalf("the hint stays after arguments are typed: %q", m.complView(60))
	}
	typedPrompt(m, "/review")
	if m.complView(60) != "" {
		t.Fatal("no hint before the space")
	}
}

func TestASourceListIsFilteredByWhatIsTypedAndTabInsertsTheChoice(t *testing.T) {
	src := fakeArgs{"ponytail": {{Value: "lite"}, {Value: "full", Desc: "the default"}, {Value: "ultra"}}}
	m := argModel(t, src)
	typedPrompt(m, "/ponytail ")
	if !m.compl.open || len(m.compl.items) != 3 {
		t.Fatalf("offered %+v", m.compl.items)
	}
	typedPrompt(m, "/ponytail f")
	if len(m.compl.items) != 1 || m.compl.items[0].label != "full" {
		t.Fatalf("filtered %+v", m.compl.items)
	}
	pressRun(m, "tab")
	if m.ed.Value() != "/ponytail full" {
		t.Fatalf("inserted %q", m.ed.Value())
	}
	if m.compl.open {
		t.Fatal("a finished argument must not offer itself again")
	}
	if m.working {
		t.Fatal("choosing a suggestion must not send")
	}
}

func TestUpDownChooseAndEnterOnASuggestionInsertsWithoutSending(t *testing.T) {
	m := argModel(t, fakeArgs{"ponytail": {{Value: "lite"}, {Value: "full"}, {Value: "ultra"}}})
	typedPrompt(m, "/ponytail ")
	pressRun(m, "down")
	pressRun(m, "down")
	pressRun(m, "enter")
	if m.ed.Value() != "/ponytail ultra" || m.working {
		t.Fatalf("prompt %q working %v", m.ed.Value(), m.working)
	}
}

func TestEscClosesTheListAndLeavesTheTextAlone(t *testing.T) {
	m := argModel(t, fakeArgs{"ponytail": {{Value: "lite"}}})
	typedPrompt(m, "/ponytail l")
	pressRun(m, "esc")
	if m.compl.open || m.ed.Value() != "/ponytail l" {
		t.Fatalf("open %v prompt %q", m.compl.open, m.ed.Value())
	}
}

func TestWithNoSourceNoListAppearsAndEnterSendsTheText(t *testing.T) {
	be := &fakeBackend{}
	m := argModel(t, nil)
	m.be = be
	typedPrompt(m, "/ponytail ")
	if m.compl.open || m.complView(60) != "" {
		t.Fatalf("a list with nothing to offer: %+v", m.compl)
	}
	pressRun(m, "enter")
	if m.ed.Value() != "" {
		t.Fatalf("Enter should have sent the prompt, it holds %q", m.ed.Value())
	}
}

func TestNeitherLocalCommandsNorUnknownNamesGetSuggestions(t *testing.T) {
	m := argModel(t, fakeArgs{"settings": {{Value: "x"}}, "nosuch": {{Value: "y"}}})
	typedPrompt(m, "/settings ")
	if m.compl.open {
		t.Fatal("creampi's own command")
	}
	typedPrompt(m, "/nosuch ")
	if m.compl.open {
		t.Fatal("not a Pi command")
	}
	typedPrompt(m, "/ponytail f\nsecond line")
	if m.compl.open {
		t.Fatal("only a one-line prompt is a command line")
	}
}

func TestChoosingATemplateInTheCommandsDialogShowsItsHintAtOnce(t *testing.T) {
	m := argModel(t, nil)
	m.typeCommand("review")
	if got := ansi.Strip(m.complView(60)); got != "[focus]" {
		t.Fatalf("hint %q", got)
	}
}

func TestTabAcceptsAFileSuggestionAndEscClosesItInsteadOfMovingFocus(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.filesCache = []string{"internal/rpc/client.go"}
	m.filesFor = m.cwd
	typeText(m, "see @rpccli")
	pressRun(m, "tab")
	if m.ed.Value() != "see @internal/rpc/client.go " || m.focus != keys.Editor {
		t.Fatalf("prompt %q focus %v", m.ed.Value(), m.focus)
	}
	typeText(m, "@rpccli")
	pressRun(m, "esc")
	if m.compl.open || m.focus != keys.Editor {
		t.Fatalf("open %v focus %v", m.compl.open, m.focus)
	}
}
