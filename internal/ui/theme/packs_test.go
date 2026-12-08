package theme

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryBuiltInPackLoadsAndIsReadableOnItsOwnBackground(t *testing.T) {
	names := PackNames()
	if len(names) < 10 {
		t.Fatalf("packs: %v", names)
	}
	for _, name := range names {
		th, ok := Pack(name)
		if !ok || th.Name != name {
			t.Fatalf("%s did not load: %+v", name, th.Name)
		}
		th = th.Complete()
		text := Contrast(th.Fg, th.Bg)
		if text < 4 {
			t.Errorf("%s: its text has contrast %.1f on its background", name, text)
		}
		// each level is readable, or is the scheme's own text colour when that is all the contrast it has
		for _, lv := range []struct {
			role string
			c    color.Color
			want float64
		}{{"subtle", th.FgSubtle, 8}, {"muted", th.FgMuted, 4.5}, {"faint", th.FgFaint, 2.8}, {"border", th.Border, 1.7}} {
			if got := Contrast(lv.c, th.Bg); got < min(lv.want, text)-0.01 {
				t.Errorf("%s: %s has contrast %.1f, want %.1f", name, lv.role, got, min(lv.want, text))
			}
		}
		// and they step down from the text towards the background, whichever is the light one
		if !(text >= Contrast(th.FgSubtle, th.Bg) && Contrast(th.FgSubtle, th.Bg) >= Contrast(th.FgMuted, th.Bg) && Contrast(th.FgMuted, th.Bg) > Contrast(th.FgFaint, th.Bg) && Contrast(th.FgFaint, th.Bg) > Contrast(th.Border, th.Bg)) {
			t.Errorf("%s: text levels are not in order", name)
		}
		for role, c := range map[string]color.Color{"primary": th.Primary, "error": th.Error, "warning": th.Warning, "success": th.Success, "tool name": th.ToolName, "cursor": th.Cursor} {
			if c == nil {
				t.Fatalf("%s: no %s colour", name, role)
			}
			if got := Contrast(c, th.Bg); got < 1.5 {
				t.Errorf("%s: %s has contrast %.1f on the background", name, role, got)
			}
		}
	}
	if latte, _ := Pack("catppuccin-latte"); !IsLight(latte.Bg) {
		t.Error("catppuccin-latte is a light theme")
	}
}

func TestParseSchemeReadsThePaletteAndTellsASchemeFromAnOmarchyFile(t *testing.T) {
	c, ok := ParseScheme("# a comment\npalette = 1=#F38BA8\npalette = 4 = 89b4fa\nbackground = #1e1e2e\nforeground = \"cdd6f4\"\n\nnot a line\n")
	if !ok || c["color1"] != "#f38ba8" || c["color4"] != "#89b4fa" || c["background"] != "#1e1e2e" || c["foreground"] != "#cdd6f4" {
		t.Fatalf("%v %v", c, ok)
	}
	if _, ok := ParseScheme(fixture(t)); ok {
		t.Fatal("an Omarchy colours file was taken for a scheme")
	}
	if _, err := FromScheme("x", map[string]string{"color1": "#ff0000"}); err == nil {
		t.Fatal("a scheme without a foreground and a background is not a theme")
	}
}

func TestNamesListTheFixedThemesThePacksThenTheUsersOwn(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scheme := "palette = 1=#aa0000\npalette = 2=#00aa00\npalette = 4=#3355ff\nbackground = #101010\nforeground = #f0f0f0\n"
	put("My Scheme.conf", scheme)
	put("desk.toml", fixture(t)) // an Omarchy colours file works as a theme too
	put("nord", scheme)          // the name of a pack: this file is used instead
	put("charm.toml", scheme)    // a fixed name cannot be replaced
	put(".hidden", scheme)
	put("broken.toml", "nothing here")

	names := Names(dir)
	got := strings.Join(names, ",")
	if !strings.HasPrefix(got, "charm,omarchy,catppuccin-latte,") || !strings.HasSuffix(got, ",broken,desk,my scheme") || strings.Count(got, "nord") != 1 || strings.Count(got, "charm") != 1 {
		t.Fatalf("%s", got)
	}
	if len(Names("")) != 2+len(PackNames()) || len(Names(filepath.Join(dir, "missing"))) != 2+len(PackNames()) {
		t.Fatal("no folder means the fixed themes and the packs")
	}

	mine, note := ByName("My Scheme", "", dir)
	if note != "" || mine.Name != "my scheme" || Hex(mine.Primary) != "#3355ff" || Hex(mine.Error) != "#aa0000" || Hex(mine.Fg) != "#f0f0f0" {
		t.Fatalf("%q %+v", note, mine)
	}
	if desk, note := ByName("desk", "", dir); note != "" || desk.Name != "desk" || Hex(desk.Primary) != "#7aa2f7" {
		t.Fatalf("an Omarchy-format file: %q %s %s", note, desk.Name, Hex(desk.Primary))
	}
	if nord, note := ByName("nord", "", dir); note != "" || Hex(nord.Primary) != "#3355ff" {
		t.Fatalf("the user's file must replace the pack: %q %s", note, Hex(nord.Primary))
	}
	if pack, note := ByName("nord", "", ""); note != "" || pack.Name != "nord" || Hex(pack.Primary) == "#3355ff" {
		t.Fatalf("the pack itself: %q %+v", note, pack.Name)
	}
	if th, note := ByName("broken", "", dir); th.Name != "charm" || !strings.Contains(note, "theme broken unavailable") {
		t.Fatalf("%q %s", note, th.Name)
	}
	if th, note := ByName("nope", "", dir); th.Name != "charm" || note != "unknown theme nope; using charm" {
		t.Fatalf("%q %s", note, th.Name)
	}
	if th, _ := ByName("charm", "", dir); Hex(th.Primary) == "#3355ff" {
		t.Fatal("a file named charm replaced the default theme")
	}
}
