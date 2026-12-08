package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/profile"
)

func fourProfiles() []profile.Profile {
	return []profile.Profile{
		{Name: "default", AgentDir: "/home/me/.pi/agent"},
		{Name: "pi-writing", AgentDir: "/home/me/.pi/profiles/pi-writing", Dir: "/home/me/writing"},
		{Name: "pi-dev", AgentDir: "/home/me/.pi/profiles/pi-dev", Dir: "/home/me"},
		{Name: "pi-ops", AgentDir: "/home/me/.pi/profiles/pi-ops", Dir: "/home/me/acme-ops"},
	}
}

func key(m tea.Model, k string) tea.Model {
	var msg tea.KeyPressMsg
	switch k {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "ctrl+c":
		msg = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
	}
	next, _ := m.Update(msg)
	return next
}

func TestTheLastUsedProfileIsUnderTheCursorAndEnterReturnsIt(t *testing.T) {
	m := newPickModel(fourProfiles(), "pi-dev", "/home/me")
	if m.cur != 2 {
		t.Fatalf("cursor %d, want the last used (pi-dev)", m.cur)
	}
	got := key(m, "enter").(pickModel)
	if got.chosen == nil || got.chosen.Name != "pi-dev" || got.cancelled {
		t.Fatalf("%+v", got)
	}
	if newPickModel(fourProfiles(), "gone", "/h").cur != 0 || newPickModel(fourProfiles(), "", "/h").cur != 0 {
		t.Fatal("an unknown or absent last-used profile starts on the first")
	}
}

func TestArrowsAndJKMoveAndTheCursorWraps(t *testing.T) {
	var m tea.Model = newPickModel(fourProfiles(), "", "/h")
	for _, k := range []string{"down", "j", "down"} {
		m = key(m, k)
	}
	if m.(pickModel).cur != 3 {
		t.Fatalf("after three downs: %d", m.(pickModel).cur)
	}
	if m = key(m, "j"); m.(pickModel).cur != 0 {
		t.Fatalf("wraps past the end: %d", m.(pickModel).cur)
	}
	if m = key(m, "k"); m.(pickModel).cur != 3 {
		t.Fatalf("wraps past the start: %d", m.(pickModel).cur)
	}
	if m = key(m, "up"); m.(pickModel).cur != 2 {
		t.Fatalf("up: %d", m.(pickModel).cur)
	}
	if m = key(m, "g"); m.(pickModel).cur != 0 {
		t.Fatal("g goes to the first")
	}
	if m = key(m, "G"); m.(pickModel).cur != 3 {
		t.Fatal("G goes to the last")
	}
}

func TestEscCtrlCAndQLeaveWithoutChoosing(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c", "q"} {
		got := key(newPickModel(fourProfiles(), "", "/h"), k).(pickModel)
		if !got.cancelled || got.chosen != nil {
			t.Errorf("%s: %+v", k, got)
		}
	}
}

func TestTheListIsExactlyTheScreenAndNeverWiderAtAnySize(t *testing.T) {
	long := fourProfiles()
	long[1].AgentDir = "/home/me/.pi/profiles/" + strings.Repeat("a-very-long-profile-folder-", 6)
	long[1].Dir = "/home/me/" + strings.Repeat("deep/", 20)
	for _, sz := range [][2]int{{100, 30}, {60, 15}, {40, 8}, {30, 6}} {
		m := newPickModel(long, "pi-writing", "/home/me")
		m.w, m.h = sz[0], sz[1]
		lines := strings.Split(ansi.Strip(m.view()), "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: %d rows", sz[0], sz[1], len(lines))
		}
		for i, ln := range lines {
			if ansi.StringWidth(ln) > sz[0] {
				t.Errorf("%dx%d: row %d is %d wide: %q", sz[0], sz[1], i, ansi.StringWidth(ln), ln)
			}
		}
		if !strings.Contains(strings.Join(lines, "\n"), "pi-writing") {
			t.Errorf("%dx%d: the highlighted profile must stay in view", sz[0], sz[1])
		}
	}
}

func TestAManyProfileListScrollsToKeepTheCursorInView(t *testing.T) {
	var list []profile.Profile
	for i := 0; i < 20; i++ {
		list = append(list, profile.Profile{Name: fmt.Sprintf("p%02d", i), AgentDir: "/a"})
	}
	var m tea.Model = newPickModel(list, "", "/h")
	pm := m.(pickModel)
	pm.w, pm.h = 60, 10
	m = pm
	for i := 0; i < 15; i++ {
		m = key(m, "j")
	}
	if out := ansi.Strip(m.(pickModel).view()); !strings.Contains(out, "p15") || strings.Contains(out, "p00") {
		t.Fatalf("the window did not follow the cursor:\n%s", out)
	}
}

func TestProfileListGolden(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := newPickModel(fourProfiles(), "pi-dev", "/home/me")
			m.w, m.h = sz[0], sz[1]
			golden.RequireEqual(t, []byte(ansi.Strip(m.view())))
		})
	}
}

func TestThePickerShowsTheLogoWithTheNameAndWhatTheScreenIsBesideIt(t *testing.T) {
	m := newPickModel(fourProfiles(), "", "/home/me")
	m.w, m.h = 80, 28
	rows := strings.Split(ansi.Strip(m.view()), "\n")
	top := -1
	for i, r := range rows {
		if strings.Contains(r, "████████████") {
			top = i
			break
		}
	}
	if top < 0 {
		t.Fatalf("no logo:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[top+1], "creampi") || !strings.Contains(rows[top+2], "choose a Pi profile") {
		t.Errorf("the name and the purpose are beside the logo: %q %q", rows[top+1], rows[top+2])
	}
	if strings.Contains(strings.Join(rows, "\n"), "██████╗") {
		t.Error("the block-letter wordmark is still drawn")
	}
	// too little room for the logo and two profiles: the name and the purpose on one line
	m.w, m.h = 80, 12
	if out := ansi.Strip(m.view()); strings.Contains(out, "████████████") || !strings.Contains(out, "creampi") || !strings.Contains(out, "choose a Pi profile") {
		t.Errorf("a short screen keeps one line:\n%s", out)
	}
}
