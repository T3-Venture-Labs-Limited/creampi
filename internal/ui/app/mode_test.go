package app

import (
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/shellview"
)

func wantMode(t *testing.T, m *Model, name string, kind ModeKind) {
	t.Helper()
	if got := m.mode(); got.Name != name || got.Kind != kind {
		t.Fatalf("mode %+v, want %s (kind %d)", got, name, kind)
	}
}

func TestModeFollowsTheFocus(t *testing.T) {
	m := newModel(&fakeBackend{})
	wantMode(t, m, "INSERT", KindInsert)
	pressRun(m, "tab")
	wantMode(t, m, "NORMAL", KindNormal)
	m.setFocus(keys.Sidebar)
	wantMode(t, m, "SIDE", KindSide)
	m.setFocus(keys.Editor)
	wantMode(t, m, "INSERT", KindInsert)
}

func TestModeNamesTheOpenPanelAndSearchWhileSearching(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.openPalette()
	wantMode(t, m, "COMMANDS", KindPanel)
	pressRun(m, "/")
	wantMode(t, m, "SEARCH", KindSearch)
	pressRun(m, "esc")
	wantMode(t, m, "COMMANDS", KindPanel)
	pressRun(m, "esc")
	pressRun(m, "esc")
	wantMode(t, m, "INSERT", KindInsert)

	mp, _ := openModelPicker(t)
	wantMode(t, mp, "MODELS", KindPanel)
	pressRun(mp, "/")
	wantMode(t, mp, "SEARCH", KindSearch)

	s := mgrFixture(t)
	wantMode(t, s, "SESSIONS", KindPanel)
	pressRun(s, "/")
	wantMode(t, s, "SEARCH", KindSearch)

	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setSession))
	wantMode(t, r.m, "SETTINGS", KindPanel)
	pressRun(r.m, "/")
	wantMode(t, r.m, "SEARCH", KindSearch)
}

func TestModeOfEveryOtherPicker(t *testing.T) {
	cases := map[string]string{
		"think": "THINKING", "theme": "THEMES", "fork": "FORK", "tree": "TREE", "worktrees": "WORKTREES",
		"fleet": "FLEET", "openspec": "OPENSPEC", "lensreport": "LENS", "info": "INFO", "export": "EXPORT",
		"sessdel": "SESSIONS", "setsave": "SETTINGS", "wtdel": "WORKTREES", "fleetconfirm": "FLEET",
	}
	for picker, want := range cases {
		m := newModel(&fakeBackend{})
		m.picker = picker
		m.OpenDialog(dialog.Frame{Title: picker})
		wantMode(t, m, want, KindPanel)
	}
	m := newModel(&fakeBackend{})
	m.picker = "something-an-extension-made"
	m.OpenDialog(dialog.Frame{Title: "x"})
	wantMode(t, m, "DIALOG", KindPanel)
}

func TestModeOfTheFullScreenOwnersBeatsEverythingUnderThem(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.openPalette()
	m.btw = &btwState{}
	wantMode(t, m, "BTW", KindShell)
	m.btw = nil

	m.insp = &inspector{}
	wantMode(t, m, "FLEET", KindPanel)
	m.insp = nil

	m.sh.view = &shellview.View{} // mode() only asks whether a shell view is attached
	wantMode(t, m, "SHELL", KindShell)
}

func TestModeIgnoresTheKeyOverlay(t *testing.T) {
	m := newModel(&fakeBackend{})
	pressRun(m, "tab")
	m.helpFull = true
	wantMode(t, m, "NORMAL", KindNormal)
}
