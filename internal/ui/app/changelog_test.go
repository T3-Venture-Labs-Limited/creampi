package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
)

const fixtureChangelog = "# Changelog\n\n## [1.3.0] - 2026-10-15\n\n### Added\n\n- Added **the thing** ([#1](https://example.com/1)) which has a rather long description that must wrap onto a second row when the window is narrow\n\n## [1.2.0] - 2026-10-01\n\n- Older note\n"

func changelogRig(t *testing.T, withFile bool) *setRig {
	t.Helper()
	r := newSetRig(t, true, "", "")
	dir := t.TempDir()
	bin := filepath.Join(dir, "pi")
	putFile(t, bin, "#!/bin/sh\n")
	if withFile {
		putFile(t, filepath.Join(dir, "CHANGELOG.md"), fixtureChangelog)
	}
	r.m.SetPiPath(bin)
	return r
}

func TestChangelogShowsTheInstalledPisChangelogNewestFirstWithLinksAsText(t *testing.T) {
	r := changelogRig(t, true)
	typeCmd(r.m, "/changelog")
	pressRun(r.m, "enter")
	out := r.dialogText(t)
	if r.m.picker != "changelog" || !strings.Contains(out, "Pi changelog") {
		t.Fatalf("picker %q\n%s", r.m.picker, out)
	}
	if strings.Index(out, "[1.3.0]") > strings.Index(out, "[1.2.0]") || strings.Contains(out, "](") || strings.Contains(out, "**") {
		t.Fatalf("order, links and bold marks:\n%s", out)
	}
	if !strings.Contains(out, "Added the thing (#1)") {
		t.Fatalf("link text kept:\n%s", out)
	}
	pressRun(r.m, "esc")
	if r.m.picker != "" {
		t.Fatalf("esc closes: %q", r.m.picker)
	}
}

func TestChangelogFollowsASymlinkedPiExecutable(t *testing.T) {
	r := changelogRig(t, true)
	real := r.m.piPath
	link := filepath.Join(t.TempDir(), "pi")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	r.m.SetPiPath(link)
	if got := r.m.piChangelogPath(); filepath.Base(got) != "CHANGELOG.md" || filepath.Dir(got) != filepath.Dir(real) {
		t.Fatalf("%q", got)
	}
}

func TestChangelogSaysSoWhenThereIsNoFileOrNoPi(t *testing.T) {
	r := changelogRig(t, false)
	typeCmd(r.m, "/changelog")
	pressRun(r.m, "enter")
	if r.m.picker == "changelog" || !strings.Contains(r.m.toast, "no CHANGELOG.md") {
		t.Fatalf("picker %q toast %q", r.m.picker, r.m.toast)
	}
}

func TestChangelogRowsWrapToTheWidthAndHangTheirBullets(t *testing.T) {
	got := strings.Join(changelogLines(fixtureChangelog, 40), "\n")
	golden.RequireEqual(t, []byte(got))
}

func TestImportWithoutAPathAsksForOneInsteadOfFailing(t *testing.T) {
	r := changelogRig(t, false)
	typeCmd(r.m, "/import")
	pressRun(r.m, "enter")
	if r.m.toast != "" && strings.Contains(r.m.toast, "usage") {
		t.Fatalf("toast %q", r.m.toast)
	}
	if out := screen(r.m); !strings.Contains(out, "Import a session file") {
		t.Fatalf("no path prompt:\n%s", out)
	}
}
