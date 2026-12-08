package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func omarchyFixture(t *testing.T, accent string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "colors.toml")
	write(t, p, accent)
	return p
}

func write(t *testing.T, p, accent string) {
	t.Helper()
	body := "mode = \"dark\"\naccent = \"" + accent + "\"\nbackground = \"#101010\"\nforeground = \"#cccccc\"\nred = \"#ff0000\"\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func primary(m *Model) string { return theme.Hex(m.styles.T.Primary) }

func TestDesktopThemeSwitchRecoloursWithoutARestart(t *testing.T) {
	file := omarchyFixture(t, "#7aa2f7")
	m := newModel(&fakeBackend{})
	m.omarchyFile = file
	m.SetTheme("omarchy")
	if m.themeName != "omarchy" || primary(m) != "#7aa2f7" {
		t.Fatalf("theme %s primary %s", m.themeName, primary(m))
	}
	run(m, m.Init())
	// the user switches the desktop theme: the file changes
	write(t, file, "#ff8800")
	later := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(file, later, later)
	m.Update(themeTick{m.themeGen})
	run(m, m.themePoll(m.themeGen))
	if primary(m) != "#ff8800" {
		t.Fatalf("primary is still %s after the file changed", primary(m))
	}
	if !strings.Contains(m.Render(), "38;2;255;136;0") {
		t.Error("the screen does not use the new accent")
	}
}

func TestMissingOmarchyFileFallsBackAndSaysSoOnce(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.omarchyFile = filepath.Join(t.TempDir(), "gone.toml")
	m.SetTheme("omarchy")
	if m.themeName != "charm" {
		t.Fatalf("theme %s", m.themeName)
	}
	run(m, m.Init())
	if !strings.Contains(m.toast, "Omarchy theme unavailable") {
		t.Fatalf("no notice: %q", m.toast)
	}
	m.toast = ""
	for i := 0; i < 5; i++ { // polling must not repeat the notice
		m.Update(themeStatMsg{gen: m.themeGen})
	}
	if m.toast != "" {
		t.Fatalf("notice repeated: %q", m.toast)
	}
}

func TestOmarchyThemeStartedWithoutFileThenAppearsWhenFileIsCreated(t *testing.T) {
	file := filepath.Join(t.TempDir(), "later.toml")
	m := newModel(&fakeBackend{})
	m.omarchyFile = file
	m.themeName = "omarchy" // chosen in the palette while the file is absent
	m.themeSeen = false
	run(m, m.watchTheme())
	write(t, file, "#00ff88")
	run(m, m.themePoll(m.themeGen))
	if primary(m) != "#00ff88" {
		t.Fatalf("primary %s", primary(m))
	}
}

func TestPaletteSwitchRedrawsAndIsRemembered(t *testing.T) {
	file := omarchyFixture(t, "#7aa2f7")
	cfg := filepath.Join(t.TempDir(), "creampi", "config.json")
	m := newModel(&fakeBackend{})
	m.omarchyFile, m.configFile = file, cfg
	before := m.Render()
	m.openThemePicker()
	if !strings.Contains(screen(m), "omarchy") || !strings.Contains(screen(m), "current") {
		t.Fatalf("picker:\n%s", screen(m))
	}
	pressRun(m, "j") // omarchy
	pressRun(m, "enter")
	if m.themeName != "omarchy" || primary(m) != "#7aa2f7" {
		t.Fatalf("theme %s primary %s", m.themeName, primary(m))
	}
	if m.Render() == before {
		t.Error("the screen did not change colours")
	}
	got := config.Load(cfg)
	if got.Theme != "omarchy" {
		t.Fatalf("saved %+v", got)
	}
	st, err := os.Stat(cfg)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config file %v %v", st, err)
	}
}

func TestSavingTheThemeKeepsOtherSettingsAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	off := false
	if err := config.Save(p, config.File{Images: "off", ReducedMotion: true, Notifications: &off}); err != nil {
		t.Fatal(err)
	}
	if err := config.Update(p, func(f *config.File) { f.Theme = "omarchy" }); err != nil {
		t.Fatal(err)
	}
	f := config.Load(p)
	if f.Theme != "omarchy" || f.Images != "off" || !f.ReducedMotion || f.NotifyOn() {
		t.Fatalf("%+v", f)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("leftover files: %v", ents)
	}
}

func TestThemeSwitchDropsCachedMarkdownColours(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(ev("message_update", `{"assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"# Title\n\nbody"}}`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"text","text":"# Title\n\nbody"}]}}`))
	before := m.Render()
	file := omarchyFixture(t, "#ff0000")
	m.omarchyFile = file
	m.SetTheme("omarchy")
	after := m.Render()
	if before == after {
		t.Fatal("finished messages kept the old colours after a theme switch")
	}
}

// ---- theme packs ----

func TestThePickerOffersThePacksAndTheUsersOwnThemesAndChoosingOneRecoloursAndIsSaved(t *testing.T) {
	dir := t.TempDir()
	m := newModel(&fakeBackend{})
	m.themesDir = ""
	m.configFile = filepath.Join(dir, "config.json")
	themes := filepath.Join(dir, "themes") // the themes folder is beside the config file
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "mine.conf"), []byte("palette = 4=#12ab34\nbackground = #101010\nforeground = #f0f0f0\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	m.openThemePicker()
	var names []string
	for _, it := range m.dialogs.Top().Items {
		names = append(names, it.Label)
	}
	list := strings.Join(names, ",")
	if !strings.HasPrefix(list, "charm,omarchy,catppuccin-latte,") || !strings.Contains(list, ",tokyonight") || !strings.HasSuffix(list, ",mine") {
		t.Fatalf("the picker lists %s", list)
	}
	for i, n := range names {
		if n == "tokyonight" {
			m.dialogs.Top().Cursor = i
		}
	}
	run(m, m.chooseTheme())
	if m.themeName != "tokyonight" || primary(m) != "#7aa2f7" {
		t.Fatalf("theme %s primary %s", m.themeName, primary(m))
	}
	if got := config.Load(m.configFile).Theme; got != "tokyonight" {
		t.Fatalf("saved %q", got)
	}
	if !strings.Contains(m.Render(), "38;2;122;162;247") {
		t.Error("the screen does not use the pack's accent")
	}

	// the user's own file, at start-up, by the name in the config file
	m.SetTheme("mine")
	if m.themeName != "mine" || primary(m) != "#12ab34" || m.themeNote != "" {
		t.Fatalf("theme %s primary %s note %q", m.themeName, primary(m), m.themeNote)
	}
	// a pack is not a desktop theme: nothing polls a file for it
	if m.watchTheme() != nil {
		t.Fatal("a pack started the Omarchy file watch")
	}
}
