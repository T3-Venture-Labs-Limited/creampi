package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
)

// extUpdRig is a model with an agent folder that lists three npm packages, and a registry that knows
// newer versions for two of them. The network is never reached.
func extUpdRig(t *testing.T, newer map[string]string) (*Model, *int) {
	t.Helper()
	agent := t.TempDir()
	if err := os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"packages":["npm:alpha-ext","npm:beta-ext","npm:gamma-ext@1.0.0"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"alpha-ext", "beta-ext", "gamma-ext"} {
		dir := filepath.Join(agent, "npm", "node_modules", n)
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+n+`","version":"1.0.0"}`), 0o600)
	}
	m := newModel(&fakeBackend{})
	m.Resize(120, 30)
	m.agentDir = agent
	m.cwd = t.TempDir()
	conversation(m, 1)
	asked := 0
	m.upd.check = func(_ context.Context, pkgs []packages.Pkg, _ packages.UpdateOptions) map[string]packages.Status {
		asked++
		out := map[string]packages.Status{}
		for _, p := range pkgs {
			name := strings.TrimPrefix(p.Source, "npm:")
			if strings.Contains(name, "@1.0.0") {
				out[p.Identity] = packages.Status{Kind: "pinned"}
				continue
			}
			latest := newer[name]
			if latest == "" {
				latest = "1.0.0"
			}
			out[p.Identity] = packages.Status{Kind: "npm", Latest: latest, Newer: latest != "1.0.0"}
		}
		return out
	}
	return m, &asked
}

func TestUpdatesAreCheckedAtStartWithoutOpeningSettingsAndTheModeLineSaysSo(t *testing.T) {
	m, asked := extUpdRig(t, map[string]string{"alpha-ext": "1.2.0", "beta-ext": "2.0.0"})
	if m.updateSegmentText() != "" {
		t.Fatal("nothing is known before the check")
	}
	run(m, m.autoUpdateCheck())
	if *asked != 1 || m.updateSegmentText() != "↑ 2" {
		t.Fatalf("asked %d, segment %q", *asked, m.updateSegmentText())
	}
	rows := strings.Split(screen(m), "\n")
	if line := rows[len(rows)-1]; !strings.Contains(line, "↑ 2") {
		t.Errorf("the mode line must say 2 updates: %q", line)
	}
	// a notice in the transcript, once, naming the command
	found := 0
	for _, it := range m.ntf.list {
		if strings.Contains(it.text, "2 extension updates available: /update") {
			found++
		}
	}
	if found != 1 {
		t.Errorf("the notice appeared %d times, want once", found)
	}
	run(m, m.autoUpdateCheck()) // asking again with the same answer says nothing more
	run(m, m.checkUpdates(true))
	n := 0
	for _, it := range m.ntf.list {
		if strings.Contains(it.text, "extension updates available") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the same count was announced %d times", n)
	}
}

func TestNoUpdatesMeansNoSegmentAndSlashUpdateSaysWhereThingsStand(t *testing.T) {
	m, _ := extUpdRig(t, nil)
	run(m, m.autoUpdateCheck())
	if m.updateSegmentText() != "" {
		t.Errorf("segment %q", m.updateSegmentText())
	}
	submitLine(m, "/update")
	if !strings.Contains(m.toast, "extensions are up to date") || !strings.Contains(m.toast, "1 pinned or not from npm, not checked") {
		t.Errorf("toast %q", m.toast)
	}
	if m.pkg.run != nil {
		t.Error("nothing to update, so no command runs")
	}
}

func TestSlashUpdateRunsUpdateAllWhenThereIsSomethingToUpdate(t *testing.T) {
	m, _ := extUpdRig(t, map[string]string{"alpha-ext": "1.2.0"})
	run(m, m.autoUpdateCheck())
	var got packages.Op
	bin := filepath.Join(t.TempDir(), "pi") // a stand-in `pi` that only succeeds
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.pkgStart = func(op packages.Op) (*packages.Run, error) {
		got = op
		return packages.Start(bin, os.Environ(), m.cwd, op)
	}
	submitLine(m, "/update")
	if got.Verb != "update" || !got.All {
		t.Errorf("op %+v", got)
	}
	// the stand-in pi finished at once: the package flow then says what to do next
	if !strings.Contains(m.toast, "finished: Apply to load it") {
		t.Errorf("toast %q", m.toast)
	}
	if !m.hasPendingReload() {
		t.Error("the update must wait for Apply, which loads the new code")
	}
}

func TestSlashUpdateWaitsForIdleAndNeedsASession(t *testing.T) {
	m, _ := extUpdRig(t, map[string]string{"alpha-ext": "1.2.0"})
	run(m, m.autoUpdateCheck())
	m.working = true
	submitLine(m, "/update")
	if !strings.Contains(m.toast, "idle") || m.pkg.run != nil {
		t.Errorf("toast %q", m.toast)
	}
	bare := newModel(&fakeBackend{})
	submitLine(bare, "/update")
	if !strings.Contains(bare.toast, "needs a running Pi session") {
		t.Errorf("toast %q", bare.toast)
	}
}

func TestAFailedCheckSaysSoAndKeepsQuiet(t *testing.T) {
	m, _ := extUpdRig(t, nil)
	m.upd.check = func(_ context.Context, pkgs []packages.Pkg, _ packages.UpdateOptions) map[string]packages.Status {
		out := map[string]packages.Status{}
		for _, p := range pkgs {
			out[p.Identity] = packages.Status{Kind: "npm", Err: "offline"}
		}
		return out
	}
	run(m, m.autoUpdateCheck())
	if m.updateSegmentText() != "" {
		t.Error("an unknown answer is not shown as an update")
	}
	submitLine(m, "/update")
	if !strings.Contains(m.toast, "could not be checked") {
		t.Errorf("toast %q", m.toast)
	}
}

func TestAClickOnTheUpdateSegmentOpensThePackagesTab(t *testing.T) {
	m, _ := extUpdRig(t, map[string]string{"alpha-ext": "1.2.0"})
	run(m, m.autoUpdateCheck())
	y := m.Layout().ModeLine.Min.Y
	row := strings.Split(screen(m), "\n")[y]
	clickAt(m, ansi.StringWidth(row[:strings.Index(row, "↑ 1")])+1, y)
	if !m.set.open || m.set.tab != setPackages {
		t.Errorf("settings open %v tab %d", m.set.open, m.set.tab)
	}
}

func TestTheUpdateSegmentGoesBeforeTheContextUseOnANarrowRow(t *testing.T) {
	m, _ := extUpdRig(t, map[string]string{"alpha-ext": "1.2.0"})
	run(m, m.autoUpdateCheck())
	_, right := m.modeSegments()
	var upd, ctx *mlSeg
	for i := range right {
		if strings.HasPrefix(right[i].text, "↑") {
			upd = &right[i]
		}
		if strings.HasSuffix(right[i].text, "%") {
			ctx = &right[i]
		}
	}
	if upd == nil || ctx == nil || upd.prio == 0 || ctx.prio != 0 {
		t.Fatalf("update %+v context %+v", upd, ctx)
	}
}

// ---- Pi's own new version ----

func piVersionRig(t *testing.T, installed, latest string, err error) *Model {
	m, _ := extUpdRig(t, nil)
	m.piPath = "/usr/bin/pi"
	m.piVersionCheck = func() (string, string, error) { return installed, latest, err }
	return m
}

func announcements(m *Model, sub string) int {
	n := 0
	for _, it := range m.ntf.list {
		if strings.Contains(it.text, sub) {
			n++
		}
	}
	return n
}

func TestANewerPiIsShownOnTheModeLineAndAnnouncedOnce(t *testing.T) {
	m := piVersionRig(t, "1.3.0", "1.4.0", nil)
	run(m, m.checkPiVersion())
	if m.piSegmentText() != "↑ pi 1.4.0" {
		t.Fatalf("segment %q", m.piSegmentText())
	}
	rows := strings.Split(screen(m), "\n")
	if line := rows[len(rows)-1]; !strings.Contains(line, "↑ pi 1.4.0") {
		t.Errorf("mode line %q", line)
	}
	if announcements(m, "Pi 1.4.0 is available (this is 1.3.0). /update pi updates it") != 1 {
		t.Error("one notice naming the version and the command")
	}
	run(m, m.checkPiVersion()) // the same answer again says nothing more
	if announcements(m, "Pi 1.4.0 is available") != 1 {
		t.Error("announced twice")
	}
}

func TestAnUpToDateOrUnreachablePiShowsNothing(t *testing.T) {
	for name, m := range map[string]*Model{
		"same":        piVersionRig(t, "1.4.0", "1.4.0", nil),
		"older":       piVersionRig(t, "1.5.0", "1.4.0", nil),
		"unreachable": piVersionRig(t, "1.3.0", "", packages.ErrPiVersion),
	} {
		run(m, m.checkPiVersion())
		if m.piSegmentText() != "" || announcements(m, "is available") != 0 {
			t.Errorf("%s: segment %q", name, m.piSegmentText())
		}
	}
}

func TestPiOfflineAndAMissingPiAreNeverAsked(t *testing.T) {
	t.Setenv("PI_OFFLINE", "1")
	asked := false
	m := piVersionRig(t, "1.3.0", "1.4.0", nil)
	m.piVersionCheck = func() (string, string, error) { asked = true; return "1.3.0", "1.4.0", nil }
	m.piVersionCheck = nil // the real path: offline decides before anything runs
	if m.checkPiVersion() != nil {
		t.Error("PI_OFFLINE must stop the check")
	}
	t.Setenv("PI_OFFLINE", "")
	bare := newModel(&fakeBackend{})
	if bare.checkPiVersion() != nil {
		t.Error("without a pi path there is nothing to ask")
	}
	if asked {
		t.Error("the check ran")
	}
}

func TestSlashUpdateMentionsANewerPiAndDoesNotRunItsUpdate(t *testing.T) {
	m := piVersionRig(t, "1.3.0", "1.4.0", nil)
	run(m, m.autoUpdateCheck())
	submitLine(m, "/update")
	if !strings.Contains(m.toast, "Pi 1.4.0 is available too: /update pi updates it") {
		t.Errorf("toast %q", m.toast)
	}
	if m.pkg.run != nil {
		t.Error("plain /update never updates Pi itself")
	}
}

func TestAClickOnThePiSegmentAsksWhetherToUpdatePi(t *testing.T) {
	m := piVersionRig(t, "1.3.0", "1.4.0", nil)
	m.piPath = "/usr/bin/pi"
	conversation(m, 1)
	run(m, m.checkPiVersion())
	y := m.Layout().ModeLine.Min.Y
	row := strings.Split(screen(m), "\n")[y]
	clickAt(m, ansi.StringWidth(row[:strings.Index(row, "↑ pi")])+1, y)
	if m.picker != "piupdate" || m.set.open {
		t.Errorf("a click asks first: picker %q settings open %v toast %q", m.picker, m.set.open, m.toast)
	}
}
