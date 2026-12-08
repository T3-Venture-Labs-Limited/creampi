package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// secretsModel is a model with a vault in a temp folder and every outside effect (tmux, the editor, PATH) replaced.
func secretsModel(t *testing.T) (*Model, *secrets.Vault) {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	v := secrets.NewVault(filepath.Join(t.TempDir(), "secrets", "default.env"))
	m.SetSecrets(v, nil)
	m.sec.getenv = func(string) string { return "" }
	m.sec.lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	m.sec.tmuxRun = func(...string) (string, error) { return "", os.ErrInvalid }
	return m, v
}

func TestTheSecretsDialogListsNamesNeverValues(t *testing.T) {
	m, v := secretsModel(t)
	if err := v.Put("RAILWAY_TOKEN", sentinel); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("VERCEL_TOKEN", "vercel-value-123456"); err != nil {
		t.Fatal(err)
	}
	m.ed.SetValue("/secrets")
	pressRun(m, "enter")
	s := screen(m)
	for _, want := range []string{"Secrets · default", "RAILWAY_TOKEN", "VERCEL_TOKEN", "n add", "values are never shown"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q missing:\n%s", want, s)
		}
	}
	if strings.Contains(s, sentinel) || strings.Contains(s, "vercel-value") {
		t.Errorf("a value is on the screen:\n%s", s)
	}
	if got := m.mode().Name; got != "SECRETS" {
		t.Errorf("mode %q", got)
	}
}

func TestTheSecretsDialogWithNoSecretsSaysHowToAddOne(t *testing.T) {
	m, _ := secretsModel(t)
	m.ed.SetValue("/secrets")
	pressRun(m, "enter")
	if s := screen(m); !strings.Contains(s, "no secrets yet · press n to add one") {
		t.Errorf("%s", s)
	}
}

func TestAddingASecretAsksTheNameThenOpensTheFieldAndSavesTheValue(t *testing.T) {
	m, v := secretsModel(t)
	m.ed.SetValue("/secrets")
	pressRun(m, "enter")
	typeText(m, "n")
	if s := screen(m); !strings.Contains(s, "Add a secret") {
		t.Fatalf("the name dialog did not open:\n%s", s)
	}
	typeText(m, "replicate_api_token")
	pressRun(m, "enter")
	if m.sec.sf == nil || m.sec.sf.req.name != "REPLICATE_API_TOKEN" {
		t.Fatalf("the field did not open for the upper-cased name: %+v", m.sec.sf)
	}
	m.sec.sf.opened = time.Now().Add(-time.Second)
	typeText(m, sentinel)
	m.sec.sf.lastChar = time.Now().Add(-time.Second)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("saving returned no command")
	}
	msg := cmd()
	saved, ok := msg.(secretSavedMsg)
	if !ok || saved.err != nil {
		t.Fatalf("%#v", msg)
	}
	if !v.Has("REPLICATE_API_TOKEN") {
		t.Error("not saved")
	}
	m.Update(saved)
	if !strings.Contains(m.toast, "REPLICATE_API_TOKEN saved") {
		t.Errorf("toast %q", m.toast)
	}
	if strings.Contains(m.toast, sentinel) || strings.Contains(screen(m), sentinel) {
		t.Error("the value is visible")
	}
}

func TestAddingASecretRefusesABadNameAndASecondField(t *testing.T) {
	m, _ := secretsModel(t)
	m.addSecret("LD_PRELOAD")
	if m.sec.sf != nil || !strings.Contains(m.toast, "reserved") {
		t.Errorf("a reserved name: field=%v toast=%q", m.sec.sf != nil, m.toast)
	}
	m.toast = ""
	m.addSecret("lower case")
	if m.sec.sf != nil || m.toast == "" {
		t.Errorf("a bad name: field=%v toast=%q", m.sec.sf != nil, m.toast)
	}
	m.addSecret("FIRST_TOKEN")
	if m.sec.sf == nil {
		t.Fatal("the first did not open")
	}
	m.toast = ""
	m.addSecret("SECOND_TOKEN")
	if !strings.Contains(m.toast, "already being entered") || m.sec.sq.name != "FIRST_TOKEN" {
		t.Errorf("a second request while one is pending: toast=%q", m.toast)
	}
}

func TestOpeningTheFileInTmuxSplitsToTheRightAndWatchesForSaves(t *testing.T) {
	m, v := secretsModel(t)
	m.sec.getenv = func(k string) string {
		return map[string]string{"TMUX": "/tmp/tmux-1/default,1,0", "TMUX_PANE": "%7"}[k]
	}
	m.sec.lookPath = func(name string) (string, error) { return "/opt/editors/" + name, nil }
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	var calls [][]string
	m.sec.tmuxRun = func(args ...string) (string, error) {
		calls = append(calls, args)
		return "%9\n", nil
	}
	cmd := m.openSecretsFile()
	if cmd == nil || len(calls) != 1 {
		t.Fatalf("tmux calls: %v", calls)
	}
	got := strings.Join(calls[0], "\x00")
	want := strings.Join([]string{"split-window", "-h", "-t", "%7", "-c", filepath.Dir(v.Path), "-P", "-F", "#{pane_id}",
		"/opt/editors/nvim", "-n", "-i", "NONE", v.Path}, "\x00")
	if got != want {
		t.Errorf("tmux got\n%q\nwant\n%q", calls[0], strings.Split(want, "\x00"))
	}
	if m.sec.watch == nil || m.sec.watch.pane != "%9" {
		t.Errorf("watch %+v", m.sec.watch)
	}
	if st, err := os.Stat(v.Path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file must exist and be private: %v %v", st, err)
	}
	// the user saves in the editor: the next check reloads, and a closed pane ends the watch
	if err := os.WriteFile(v.Path, []byte("EDITED_TOKEN=value-value-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, c := m.Update(secretsWatchMsg{touched: v.Touched(), gone: false})
	if c == nil {
		t.Fatal("no reload")
	}
	// run the reload batch's reload command directly
	reloaded := m.reloadSecrets()()
	if r, ok := reloaded.(secretsReloadedMsg); !ok || !r.changed || r.n != 1 {
		t.Fatalf("%#v", reloaded)
	}
	m.Update(reloaded)
	if !strings.Contains(m.toast, "secrets reloaded: 1 variables") {
		t.Errorf("toast %q", m.toast)
	}
	m.Update(secretsWatchMsg{gone: true})
	if m.sec.watch != nil {
		t.Error("the watch should end with the pane")
	}
}

func TestOpeningTheFileWithoutTmuxHandsTheTerminalToTheEditorAndReloadsOnReturn(t *testing.T) {
	m, v := secretsModel(t)
	t.Setenv("VISUAL", "nvim --clean")
	var opened string
	m.execEditor = func(path string) tea.Cmd { opened = path; return func() tea.Msg { return editorDoneMsg{path: path} } }
	cmd := m.openSecretsFile()
	if cmd == nil || opened != v.Path {
		t.Fatalf("opened %q", opened)
	}
	if err := os.WriteFile(v.Path, []byte("A_TOKEN=aaaaaaaaaaaa\nB_TOKEN=bbbbbbbbbbbb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, c := m.Update(cmd())
	if c == nil {
		t.Fatal("returning from the editor must reload")
	}
	if r, ok := c().(secretsReloadedMsg); !ok || r.n != 2 || !r.changed {
		t.Errorf("%#v", r)
	}
}

func TestTmuxFailingFallsBackToTheEditorAndNoEditorIsSaid(t *testing.T) {
	m, _ := secretsModel(t)
	m.sec.getenv = func(k string) string { return map[string]string{"TMUX": "x", "TMUX_PANE": "%1"}[k] }
	t.Setenv("VISUAL", "vim")
	var opened string
	m.execEditor = func(path string) tea.Cmd { opened = path; return nil }
	m.sec.tmuxRun = func(...string) (string, error) { return "", os.ErrInvalid } // a stale $TMUX
	m.openSecretsFile()
	if opened == "" {
		t.Error("it did not fall back to handing over the terminal")
	}

	m2, _ := secretsModel(t)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	m2.sec.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	m2.openSecretsFile()
	if !strings.Contains(m2.toast, "no editor") {
		t.Errorf("toast %q", m2.toast)
	}
}

func TestEditorArgvKeepsTheViFamilyFromLeavingCopies(t *testing.T) {
	for in, want := range map[string]string{
		"nvim":              "nvim -n -i NONE /f",
		"/usr/bin/vim -u x": "/usr/bin/vim -n -i NONE -u x /f",
		"code --wait":       "code --wait /f",
		"vi":                "vi -n -i NONE /f",
	} {
		if got := strings.Join(editorArgv(in, "/f"), " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestTheSecretsCommandsAreInTheCommandsTableAndRunnableBySlashName(t *testing.T) {
	have := map[string]bool{}
	for _, c := range commandTable() {
		have[c.label] = true
	}
	for _, want := range []string{"Secrets", "Secrets: open file"} {
		if !have[want] {
			t.Errorf("%q is not in the commands dialog", want)
		}
	}
	for _, name := range []string{"secrets", "secrets-file"} {
		if localCommands[name] == nil {
			t.Errorf("/%s does not run", name)
		}
	}
}
