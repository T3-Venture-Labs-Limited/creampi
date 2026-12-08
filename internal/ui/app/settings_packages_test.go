package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// pkgRig has one npm package (3 extensions, 2 skills) installed under the agent dir.
func pkgRig(t *testing.T, user, project string) *setRig {
	t.Helper()
	r := newSetRig(t, true, user, project)
	r.m.home = t.TempDir()
	putFile(t, filepath.Join(r.project, ".git", "HEAD"), "x\n")
	dir := filepath.Join(r.agent, "npm", "node_modules", "pk")
	putFile(t, filepath.Join(dir, "package.json"), `{"name":"pk","version":"2.0.0","pi":{"extensions":["./extensions"],"skills":["./skills"]}}`)
	for _, n := range []string{"a", "b", "c"} {
		putFile(t, filepath.Join(dir, "extensions", n+".ts"), "export default function () {}\n")
	}
	for _, n := range []string{"s1", "s2"} {
		putFile(t, filepath.Join(dir, "skills", n, "SKILL.md"), skillMD(n, "d "+n))
	}
	return r
}

func (r *setRig) openPackages(t *testing.T) {
	t.Helper()
	run(r.m, r.m.openSettings(setPackages))
}

func (r *setRig) labels() string {
	var b []string
	for _, it := range r.m.dialogs.Top().Items {
		b = append(b, it.Label+" | "+it.Hint)
	}
	return strings.Join(b, "\n")
}

func TestPackagesTabListsVersionAndCounts(t *testing.T) {
	r := pkgRig(t, `{"packages":[{"source":"npm:pk","extensions":["extensions/a.ts"]}]}`, ``)
	r.openPackages(t)
	if got := r.labels(); !strings.Contains(got, "pk | 2.0.0 · ext 1/3 · skills 2/2 · user") {
		t.Fatalf("%s", got)
	}
	r.press("enter")
	got := r.labels()
	for _, want := range []string{"all extensions | 1/3 on", "✓ extensions/a.ts", "× extensions/b.ts", "all skills | 2/2 on", "✓ s1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	r.press("esc")
	if r.m.pkg.open != "" || r.m.picker != "settings" {
		t.Fatal("esc should go back to the package list, not close Settings")
	}
}

func (r *setRig) selectRowLabel(t *testing.T, sub string) {
	t.Helper()
	n := 0 // the cursor counts selectable rows, not headers
	for _, it := range r.m.dialogs.Top().Items {
		if it.Header {
			continue
		}
		if strings.Contains(it.Label, sub) {
			r.m.dialogs.Top().Cursor = n
			r.m.refreshSettings()
			return
		}
		n++
	}
	t.Fatalf("no row %q in\n%s", sub, r.labels())
}

func TestDisableWholePackageExtensionsAtUserScope(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk","npm:other"]}`, ``)
	r.openPackages(t)
	r.press("enter")
	r.selectRowLabel(t, "all extensions")
	r.press("enter")
	if r.m.picker != "setsave" {
		t.Fatalf("no preview: %q", r.m.picker)
	}
	r.press("down", "enter")
	f := r.userFile(t)
	if !strings.Contains(f, `"extensions":[]`) || !strings.Contains(f, "npm:other") {
		t.Fatalf("file %s", f)
	}
	if !strings.Contains(r.labels(), "all extensions | 0/3 on") {
		t.Fatalf("%s", r.labels())
	}
	if len(r.m.applying.pending) != 1 {
		t.Fatal("Apply was not offered")
	}
}

// the spec scenario: user extensions: [], a project skill change keeps them off
func TestProjectSkillChangeKeepsUserExtensionsOff(t *testing.T) {
	r := pkgRig(t, `{"packages":[{"source":"npm:pk","extensions":[]}]}`, ``)
	r.openPackages(t)
	r.press("enter")
	userBefore := r.userFile(t)
	r.selectRowLabel(t, "s1")
	r.press("p")
	r.press("down", "enter")
	if r.userFile(t) != userBefore {
		t.Fatal("user file changed")
	}
	proj := readStr(t, filepath.Join(r.project, ".pi", "settings.json"))
	if !strings.Contains(proj, "autoload") || strings.Contains(proj, `"extensions"`) {
		t.Fatalf("project file %s", proj)
	}
	if !strings.Contains(r.labels(), "all extensions | 0/3 on") || !strings.Contains(r.labels(), "× s1") {
		t.Fatalf("%s", r.labels())
	}
}

func TestReplacingProjectEntryIsMarkedWithAWarning(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk"]}`, `{"packages":[{"source":"npm:pk","extensions":["extensions/b.ts"]}]}`)
	r.openPackages(t)
	if !strings.Contains(r.labels(), "! pk") || !strings.Contains(strings.Join(r.m.dialogs.Top().Preview, "\n"), "replaces your user entry") {
		t.Fatalf("%s / %v", r.labels(), r.m.dialogs.Top().Preview)
	}
}

func TestExtensionsWhoseUIIsReplacedAreMarked(t *testing.T) {
	r := newSetRig(t, true, `{"packages":["npm:pi-notify"]}`, ``)
	dir := filepath.Join(r.agent, "npm", "node_modules", "pi-notify")
	putFile(t, filepath.Join(dir, "package.json"), `{"name":"pi-notify","version":"1.0.0","pi":{"extensions":["./extensions"]}}`)
	putFile(t, filepath.Join(dir, "extensions", "index.ts"), "")
	r.openPackages(t)
	r.press("enter")
	if !strings.Contains(r.labels(), "UI replaced by creampi (keep it: extensions.keepUI)") {
		t.Fatalf("%s", r.labels())
	}
}

func TestAKeptExtensionIsMarkedAsKeepingItsOwnUI(t *testing.T) {
	r := newSetRig(t, true, `{"packages":["npm:pi-notify"]}`, ``)
	dir := filepath.Join(r.agent, "npm", "node_modules", "pi-notify")
	putFile(t, filepath.Join(dir, "package.json"), `{"name":"pi-notify","version":"1.0.0","pi":{"extensions":["./extensions"]}}`)
	putFile(t, filepath.Join(dir, "extensions", "index.ts"), "")
	r.m.matcher.Keep([]string{"pi-notify"})
	r.openPackages(t)
	r.press("enter")
	if !strings.Contains(r.labels(), "its own UI kept (extensions.keepUI)") || strings.Contains(r.labels(), "UI replaced") {
		t.Fatalf("%s", r.labels())
	}
}

// fakeRun starts a script as "pi" and records the arguments.
func fakeRun(t *testing.T, r *setRig, script string) *[]string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pi")
	putFile(t, bin, "#!/bin/sh\necho \"args: $*\"\n"+script)
	_ = os.Chmod(bin, 0o755)
	var ops []string
	r.m.pkgStart = func(op packages.Op) (*packages.Run, error) {
		ops = append(ops, op.Label())
		return packages.Start(bin, os.Environ(), r.project, op)
	}
	return &ops
}

// drain pumps a command's messages through Update until the run ends.
func (r *setRig) drain(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for cmd != nil {
		done := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { done <- c() }(cmd)
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-deadline:
			t.Fatal("timeout")
		}
		_, cmd = r.m.Update(msg)
	}
}

func TestInstallLocalPathRunsPiInstallShowsOutputAndOffersApply(t *testing.T) {
	r := pkgRig(t, `{}`, ``)
	ops := fakeRun(t, r, "echo installing\nexit 0\n")
	r.openPackages(t)
	r.press("i")
	if r.m.followUp != "setinput" {
		t.Fatal("no source prompt")
	}
	typeText(r.m, "/tmp/some/pkg")
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drain(t, cmd)
	if len(*ops) != 1 || (*ops)[0] != "pi install /tmp/some/pkg" {
		t.Fatalf("%v", *ops)
	}
	log := strings.Join(r.m.pkg.log, "\n")
	if !strings.Contains(log, "args: install /tmp/some/pkg") || !strings.Contains(log, "installing") || r.m.pkg.status != "done" {
		t.Fatalf("status %q log:\n%s", r.m.pkg.status, log)
	}
	if len(r.m.applying.pending) != 1 || !strings.Contains(r.m.applying.pending[0].Label, "package install") {
		t.Fatalf("pending %v", r.m.applying.pending)
	}
	if r.m.picker != "pkglog" || !strings.Contains(screen(r.m), "installing") {
		t.Fatalf("log pane not showing: %q", r.m.picker)
	}
}

func TestUpdateAllRunsUpdateExtensionsNotBareUpdate(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk"]}`, ``)
	ops := fakeRun(t, r, "exit 0\n")
	r.openPackages(t)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'U', Text: "U"})
	r.drain(t, cmd)
	if len(*ops) != 1 || (*ops)[0] != "pi update --extensions" {
		t.Fatalf("%v", *ops)
	}
}

func TestUpdateOneAndRemoveUseTheEntrySource(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk@2.0.0"]}`, ``)
	ops := fakeRun(t, r, "exit 0\n")
	r.openPackages(t)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	r.drain(t, cmd)
	r.press("esc") // hide the log
	r.press("x")
	if r.m.picker != "setenum" {
		t.Fatalf("no confirmation: %q", r.m.picker)
	}
	r.press("down")
	_, cmd = r.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.drain(t, cmd)
	if strings.Join(*ops, ";") != "pi update npm:pk@2.0.0;pi remove npm:pk@2.0.0" {
		t.Fatalf("%v", *ops)
	}
}

func TestFailedCommandKeepsTheLogAndOffersNoApply(t *testing.T) {
	r := pkgRig(t, `{}`, ``)
	fakeRun(t, r, "echo boom 1>&2\nexit 4\n")
	r.openPackages(t)
	cmd := r.m.runPkg(packages.Op{Verb: "install", Source: "/nope"})
	r.drain(t, cmd)
	if !strings.HasPrefix(r.m.pkg.status, "failed") || !strings.Contains(strings.Join(r.m.pkg.log, "\n"), "boom") || len(r.m.applying.pending) != 0 {
		t.Fatalf("status %q pending %v", r.m.pkg.status, r.m.applying.pending)
	}
}

func TestRemoveIsRefusedAtAScopeThatLacksTheEntry(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk"]}`, ``)
	ops := fakeRun(t, r, "exit 0\n")
	r.openPackages(t)
	r.m.set.scope = settings.Project
	r.press("x")
	if len(*ops) != 0 || !strings.Contains(r.m.toast, "not in the") {
		t.Fatalf("toast %q ops %v", r.m.toast, *ops)
	}
}

// Found in the live run: after Apply the sidebar's Extensions list still showed
// a package whose extensions had just been turned off.
func TestApplyRefreshesTheSidebarExtensionList(t *testing.T) {
	r := pkgRig(t, `{"packages":["npm:pk"]}`, ``)
	r.m.SetAgentDir(r.agent)
	on := func() bool {
		for _, e := range r.m.exts {
			if strings.Contains(e.Name, "pk") && !e.Disabled {
				return true
			}
		}
		return false
	}
	if !on() {
		t.Fatalf("setup: %+v", r.m.exts)
	}
	putFile(t, filepath.Join(r.agent, "settings.json"), `{"packages":[{"source":"npm:pk","extensions":[]}]}`)
	r.m.addPending("x", settings.ApplyReload)
	r.be.canReload = true
	run(r.m, r.m.applyStart())
	if on() {
		t.Fatalf("the sidebar still shows the package as on: %+v", r.m.exts)
	}
}
