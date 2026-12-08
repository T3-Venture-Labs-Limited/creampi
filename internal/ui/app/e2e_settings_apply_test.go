package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

var compactionMetaRe = regexp.MustCompile(`◆ compaction[^\n]*?([0-9.]+)([kM]?) → ~([0-9.]+)([kM]?) tokens`)

func tokenCount(num, unit string) float64 {
	v, _ := strconv.ParseFloat(num, 64)
	switch unit {
	case "k":
		v *= 1e3
	case "M":
		v *= 1e6
	}
	return v
}

// compactAfterFourBigMessages runs four large turns, then a manual compaction, and
// returns the tokens the compaction says are left.
func compactAfterFourBigMessages(t *testing.T, l *live) float64 {
	t.Helper()
	filler := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 1500)
	for _, q := range []string{"one", "two", "three", "four"} {
		l.expect++
		typeText(l.m, q+" ")
		l.m.Update(tea.PasteMsg{Content: filler})
		l.press("enter")
		l.settle()
	}
	l.press("ctrl+p")
	l.press("/") // the search is idle until "/" starts it
	typeText(l.m, "compact")
	l.press("enter") // Compact session → instructions
	l.press("enter") // start
	l.pump("the compaction row", l.sees("◆ compaction"))
	m := compactionMetaRe.FindStringSubmatch(screen(l.m))
	if m == nil {
		t.Fatalf("no compaction numbers on screen:\n%s", screen(l.m))
	}
	return tokenCount(m[3], m[4])
}

// setPiRow changes one Pi setting through the Settings window's own keys and saves it.
func (l *live) setPiRow(t *testing.T, key, value string) {
	t.Helper()
	l.exec(l.m.openSettings(setPi))
	l.press("/")
	typeText(l.m, key)
	l.press("enter") // the only match: its editor opens
	for i := 0; i < 30; i++ {
		l.press("backspace")
	}
	typeText(l.m, value)
	l.press("enter")
	l.pump("the save preview", func() bool { return l.m.picker == "setsave" })
	l.press("down")
	l.press("enter") // Save
	l.pump("the window again", func() bool { return l.m.picker == "settings" })
	l.press("esc")
	l.press("esc")
}

// Task 4.5: settings that Pi reads only at start reach it through Apply, which restarts Pi
// on the same session. Pi's compaction shows that it took the value: with the number of
// recent tokens to keep set to 1, a compaction leaves less behind than with the default.
func TestE2EASettingChangedInTheWindowReachesPiThroughApplyOnTheSameSession(t *testing.T) {
	base := newLive(t, liveOpt{})
	baseline := compactAfterFourBigMessages(t, base)

	l := newLive(t, liveOpt{})
	settingsFile := filepath.Join(l.e.AgentDir, "settings.json")
	l.pump("the live bridge", func() bool { return l.m.be.CanSetTools() })
	l.say("before the change")
	l.settle()
	sessionBefore := l.r.SessionFile()

	l.setPiRow(t, "compaction.keepRecentTokens", "1")
	l.setPiRow(t, "retry.maxRetries", "5")
	got, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"keepRecentTokens":1`, `"maxRetries":5`} {
		if !strings.Contains(strings.ReplaceAll(string(got), " ", ""), want) {
			t.Fatalf("settings.json lacks %s:\n%s", want, got)
		}
	}
	if len(l.m.applying.pending) != 2 {
		t.Fatalf("both changes wait for Apply: %+v", l.m.applying.pending)
	}
	for _, p := range l.m.applying.pending {
		if p.Needs != settings.ApplyRestart {
			t.Fatalf("%s should need a restart: %+v", p.Label, l.m.applying.pending)
		}
	}

	// a half-written prompt and the transcript survive the restart
	typeText(l.m, "a draft I have not sent")
	hellos := l.srv.Hellos()
	l.exec(l.m.applyStart())
	l.pump("the restart", func() bool { return len(l.m.applying.pending) == 0 && l.srv.Hellos() > hellos })
	if l.r.SessionFile() != sessionBefore {
		t.Fatalf("Apply moved to another session: %s -> %s", sessionBefore, l.r.SessionFile())
	}
	if l.m.ed.Value() != "a draft I have not sent" {
		t.Fatalf("the draft was lost: %q", l.m.ed.Value())
	}
	if !strings.Contains(screen(l.m), "before the change") {
		t.Fatalf("the transcript was lost:\n%s", screen(l.m))
	}
	l.m.ed.Clear()

	after := compactAfterFourBigMessages(t, l)
	t.Logf("a compaction leaves %.0f tokens with the default and %.0f after keepRecentTokens=1 was applied", baseline, after)
	if !(after < baseline) {
		t.Fatalf("Pi did not take keepRecentTokens=1: a compaction left %.0f tokens, the default left %.0f", after, baseline)
	}
}
