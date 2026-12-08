package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/editor"
)

// submitLine types a line into the prompt and presses Enter, running what it returns.
func submitLine(m *Model, line string) {
	m.ed.SetValue(line)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, cmd)
}

// searchText starts the open dialog's search with "/" and types text into it.
func searchText(m *Model, text string) {
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	typeText(m, text)
}

// sentToPi lists every call that reached the fake backend as a prompt, steer or follow-up.
func sentToPi(be *fakeBackend) []string {
	be.mu.Lock()
	defer be.mu.Unlock()
	var out []string
	for _, c := range be.calls {
		switch c["type"] {
		case "prompt", "steer", "follow_up":
			out = append(out, c["type"].(string)+": "+c["message"].(string))
		}
	}
	return out
}

func TestSlashSessionsAndResumeOpenTheSessionBrowserAndSendNothingToPi(t *testing.T) {
	for _, name := range []string{"/sessions", "/resume"} {
		be := &fakeBackend{}
		m := newModel(be)
		m.agentDir, m.cwd = t.TempDir(), "/work"
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
		submitLine(m, name)
		if m.picker != "sessions" {
			t.Fatalf("%s: picker %q, want the session browser", name, m.picker)
		}
		if m.ed.Value() != "" {
			t.Errorf("%s: the prompt still holds %q", name, m.ed.Value())
		}
		if got := sentToPi(be); len(got) != 0 {
			t.Errorf("%s was sent to Pi: %v", name, got)
		}
	}
}

func TestSlashNameWithTextRenamesWithoutADialogAndWithoutTextAsks(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	submitLine(m, "/name refactor auth")
	be.mu.Lock()
	renames := append([]string(nil), be.renames...)
	be.mu.Unlock()
	if len(renames) != 1 || renames[0] != "refactor auth" {
		t.Fatalf("renames %v", renames)
	}
	if m.dialogs.Len() != 0 {
		t.Errorf("a dialog opened")
	}
	submitLine(m, "/name")
	if m.followUp != "rename" || m.dialogs.Len() != 1 {
		t.Errorf("/name alone should ask: followUp %q, %d dialogs", m.followUp, m.dialogs.Len())
	}
	if got := sentToPi(be); len(got) != 0 {
		t.Errorf("sent to Pi: %v", got)
	}
}

func TestSlashCompactWithTextStartsAtOnceAndWithoutTextAsksForInstructions(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	submitLine(m, "/compact keep tests")
	var got map[string]any
	be.mu.Lock()
	for _, c := range be.calls {
		if c["type"] == "compact" {
			got = c
		}
	}
	be.mu.Unlock()
	if got == nil || got["customInstructions"] != "keep tests" {
		t.Fatalf("compact call %v", got)
	}
	if m.dialogs.Len() != 0 {
		t.Error("a dialog opened")
	}
	submitLine(m, "/compact")
	if m.followUp != "compact" || m.dialogs.Len() != 1 {
		t.Errorf("/compact alone should ask: followUp %q, %d dialogs", m.followUp, m.dialogs.Len())
	}
}

func TestSlashModelAndThinkingOpenTheirPickersAndSendNothingToPi(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	submitLine(m, "/model")
	if m.picker != "model" {
		t.Fatalf("/model: picker %q", m.picker)
	}
	m.closeDialog()
	m.picker = ""
	submitLine(m, "/thinking")
	if got := sentToPi(be); len(got) != 0 {
		t.Errorf("sent to Pi: %v", got)
	}
	var asked bool
	be.mu.Lock()
	for _, c := range be.calls {
		if c["type"] == "get_available_models" || c["type"] == "get_state" {
			asked = true
		}
	}
	be.mu.Unlock()
	if !asked {
		t.Error("the pickers never asked Pi for their lists")
	}
}

func TestSlashNewForkCloneTreeInfoExportCopyAreCreampiCommands(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	submitLine(m, "/new")
	be.mu.Lock()
	news := be.news
	be.mu.Unlock()
	if news != 1 {
		t.Errorf("/new started %d sessions", news)
	}
	submitLine(m, "/clone")
	be.mu.Lock()
	clones := be.clones
	be.mu.Unlock()
	if clones != 1 {
		t.Errorf("/clone cloned %d times", clones)
	}
	for _, name := range []string{"/fork", "/tree", "/session", "/export", "/copy"} {
		submitLine(m, name)
		m.closeDialog()
		m.picker = ""
	}
	if got := sentToPi(be); len(got) != 0 {
		t.Errorf("sent to Pi: %v", got)
	}
}

func TestEverySessionAndModelCommandClassifiesAsLocal(t *testing.T) {
	m := newModel(&fakeBackend{})
	for _, name := range []string{
		"settings", "scoped-models", "mcp", "skills", "extensions", "memory", "hotkeys", "agents", "reload",
		"login", "logout", "changelog", "import", "share", "bug",
		"sessions", "resume", "new", "fork", "clone", "tree", "name", "session", "export", "copy",
		"model", "thinking", "compact",
	} {
		if m.classify(name) != editor.LocalCmd {
			t.Errorf("/%s is not a creampi command", name)
		}
	}
}

func TestPaletteSearchFindsAnActionByAnySlashNameAndShowsThemAll(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	for _, q := range []string{"sessions", "resume"} {
		var found *palEntry
		for _, e := range m.paletteEntries(0, q) {
			if e.label == "Resume" {
				e := e
				found = &e
			}
		}
		if found == nil {
			t.Fatalf("searching %q does not list Resume", q)
		}
		if !strings.Contains(found.slash, "/sessions") || !strings.Contains(found.slash, "/resume") {
			t.Errorf("Resume shows %q", found.slash)
		}
	}
	m.openPalette()
	searchText(m, "sessions")
	if out := screen(m); !strings.Contains(out, "/resume /sessions") && !strings.Contains(out, "/sessions") {
		t.Fatalf("the description line does not show the slash names:\n%s", out)
	}
}
