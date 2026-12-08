package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
)

// drainAll runs a command and everything it leads to, expanding batches.
func (r *setRig) drainAll(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-deadline:
			t.Fatal("timeout")
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range b {
				walk(sub)
			}
			return
		}
		if msg == nil {
			return
		}
		_, next := r.m.Update(msg)
		walk(next)
	}
	walk(cmd)
}

// stubCheck replaces the registry check with a table: identity -> latest ("" = not an npm
// package, "!" = the check failed). It records every call.
type stubCheck struct {
	mu     sync.Mutex
	latest map[string]string
	calls  []stubCall
	gate   chan struct{} // when set, the check waits for it to close
}

type stubCall struct {
	ids   []string
	force bool
}

func (s *stubCheck) fn(_ context.Context, pkgs []packages.Pkg, o packages.UpdateOptions) map[string]packages.Status {
	if s.gate != nil {
		<-s.gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	out := map[string]packages.Status{}
	for _, p := range pkgs {
		ids = append(ids, p.Identity)
		if _, _, ok := packages.NPMName(p.Source); !ok {
			out[p.Identity] = packages.Status{Kind: "other"}
			continue
		}
		switch l := s.latest[p.Identity]; l {
		case "!":
			out[p.Identity] = packages.Status{Kind: "npm", Err: "the registry did not answer in time"}
		default:
			out[p.Identity] = packages.Status{Kind: "npm", Latest: l, Newer: l != "" && packages.Newer(l, p.Version)}
		}
	}
	s.calls = append(s.calls, stubCall{ids: ids, force: o.Force})
	return out
}

func (s *stubCheck) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.calls) }

func updRig(t *testing.T, packagesJSON string, latest map[string]string) (*setRig, *stubCheck) {
	t.Helper()
	r := pkgRig(t, packagesJSON, ``)
	// every other package named in the list is installed too, at 1.0.0, so there is a
	// version to compare with
	for _, n := range []string{"p2", "p3", "p4", "p5", "p6", "p7"} {
		putFile(t, r.agent+"/npm/node_modules/"+n+"/package.json", `{"name":"`+n+`","version":"1.0.0"}`)
	}
	r.m.Resize(140, 40)
	s := &stubCheck{latest: latest}
	r.m.upd.check = s.fn
	return r, s
}

// openAndCheck opens the Packages tab and lets the background check finish.
func (r *setRig) openAndCheck(t *testing.T) {
	t.Helper()
	cmd := r.m.openSettings(setPackages)
	r.drainAll(t, cmd)
}

// listAndSub is the window's sub line and the list's rows as plain text: what a person reads,
// without the details pane, whose text holds the random folder of the test.
func (r *setRig) listAndSub() string {
	return ansi.Strip(r.m.dialogs.Top().Sub) + "\n" + r.labels() + "\n"
}

const sevenPkgs = `{"packages":["npm:pk","npm:p2","npm:p3","npm:p4","npm:p5","npm:p6","npm:p7"]}`

func sevenLatest() map[string]string {
	m := map[string]string{}
	for _, id := range []string{"npm:pk", "npm:p2", "npm:p3", "npm:p4", "npm:p5", "npm:p6", "npm:p7"} {
		m[id] = "2.1.0"
	}
	return m
}

func TestSevenUpdatesShowInTheWindowAndOnEachRowWithBothVersions(t *testing.T) {
	r, s := updRig(t, sevenPkgs, sevenLatest())
	r.openAndCheck(t)
	if s.count() != 1 {
		t.Fatalf("the check ran %d times on opening", s.count())
	}
	out := r.dialogText(t)
	if !strings.Contains(out, "7 updates") {
		t.Fatalf("the window says how many:\n%s", out)
	}
	if got := r.labels(); !strings.Contains(got, "User packages · 7 updates available") || !strings.Contains(got, "pk | 2.0.0 → 2.1.0 · ext") || !strings.Contains(got, "p2 | 1.0.0 → 2.1.0") {
		t.Fatalf("the tab and the row:\n%s", got)
	}
	golden.RequireEqual(t, []byte(r.listAndSub()))
}

func TestAnUpToDatePackageHasNoArrowAndTheTabSaysEverythingIsCurrent(t *testing.T) {
	r, _ := updRig(t, `{"packages":["npm:pk"]}`, map[string]string{"npm:pk": "2.0.0"})
	r.openAndCheck(t)
	got := r.labels()
	if strings.Contains(got, "→") || !strings.Contains(got, "User packages · all packages are up to date") || !strings.Contains(got, "pk | 2.0.0 · ext") {
		t.Fatalf("%s", got)
	}
	if strings.Contains(r.dialogText(t), "update") && strings.Contains(r.dialogText(t), "1 update") {
		t.Fatal("no update count when there are none")
	}
}

func TestAGitOrFolderPackageIsMarkedNotCheckedAndGetsNoStatus(t *testing.T) {
	r, _ := updRig(t, `{"packages":["npm:pk","git:github.com/u/r","../../repos/x"]}`, map[string]string{"npm:pk": "2.1.0"})
	r.openAndCheck(t)
	got := r.labels()
	if !strings.Contains(got, "pk | 2.0.0 → 2.1.0") {
		t.Fatalf("the npm package is checked:\n%s", got)
	}
	// those two are not installed in the rig, so their rows read "not installed"; the status
	// itself says "other"
	others := 0
	for id, st := range r.m.upd.res {
		if id == "npm:pk" {
			continue
		}
		others++
		if st.Kind != "other" || st.Newer || st.Latest != "" {
			t.Errorf("%s: %+v", id, st)
		}
	}
	if others != 2 {
		t.Errorf("the git package and the folder each have a status: %v", r.m.upd.res)
	}
}

func TestOfflineKeepsTheVersionsSaysSoAndOpeningWasNotSlowed(t *testing.T) {
	r, s := updRig(t, `{"packages":["npm:pk","npm:p2"]}`, map[string]string{"npm:pk": "!", "npm:p2": "!"})
	s.gate = make(chan struct{})
	start := time.Now()
	cmd := r.m.openSettings(setPackages) // returns the commands; none has run yet
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("opening took %s", d)
	}
	if !strings.Contains(r.labels(), "User packages · checking for updates…") {
		t.Fatalf("while the check runs the tab says so:\n%s", r.labels())
	}
	if !strings.Contains(r.labels(), "pk | 2.0.0 · ext") {
		t.Fatalf("the installed version shows before the check ends:\n%s", r.labels())
	}
	close(s.gate)
	r.drainAll(t, cmd)
	got := r.labels()
	if !strings.Contains(got, "updates could not be checked: the registry did not answer in time") || !strings.Contains(got, "pk | 2.0.0 · ext") || strings.Contains(got, "→") {
		t.Fatalf("offline:\n%s", got)
	}
	if out := r.dialogText(t); !strings.Contains(out, "update check failed") {
		t.Fatalf("the window says it too:\n%s", out)
	}
	golden.RequireEqual(t, []byte(r.listAndSub()))
}

func TestRChecksAgainPastTheCacheAndOpeningTwiceInAMinuteAsksOnce(t *testing.T) {
	r, s := updRig(t, `{"packages":["npm:pk"]}`, map[string]string{"npm:pk": "2.1.0"})
	r.openAndCheck(t)
	r.press("esc")
	r.openAndCheck(t) // inside a minute: the answer is reused
	if s.count() != 1 {
		t.Fatalf("reopening asked again: %d calls", s.count())
	}
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	r.drainAll(t, cmd)
	if s.count() != 2 || !s.calls[1].force {
		t.Fatalf("R must ask again with the cache ignored: %+v", s.calls)
	}
}

func TestUpdatingOneChecksJustThatPackageAgainAndTheArrowGoesWhenItWorked(t *testing.T) {
	r, s := updRig(t, `{"packages":["npm:pk"]}`, map[string]string{"npm:pk": "2.1.0"})
	ops := fakeRun(t, r, "exit 0\n")
	r.openAndCheck(t)
	if !strings.Contains(r.labels(), "pk | 2.0.0 → 2.1.0") {
		t.Fatalf("setup:\n%s", r.labels())
	}
	// the update installs 2.1.0: the package.json on disk moves on
	putFile(t, r.agent+"/npm/node_modules/pk/package.json", `{"name":"pk","version":"2.1.0","pi":{"extensions":["./extensions"],"skills":["./skills"]}}`)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	r.drainAll(t, cmd)
	if len(*ops) != 1 || (*ops)[0] != "pi update npm:pk" {
		t.Fatalf("ops %v", *ops)
	}
	if s.count() != 2 || !s.calls[1].force || strings.Join(s.calls[1].ids, ",") != "npm:pk" {
		t.Fatalf("after the update only that package is asked again, past the cache: %+v", s.calls)
	}
	r.press("esc") // hide the log
	got := r.labels()
	if strings.Contains(got, "→") || !strings.Contains(got, "pk | 2.1.0 · ext") {
		t.Fatalf("the row after updating:\n%s", got)
	}
}

func TestUpdateAllChecksEveryPackageAgain(t *testing.T) {
	r, s := updRig(t, `{"packages":["npm:pk","npm:p2"]}`, map[string]string{"npm:pk": "2.1.0", "npm:p2": "1.0.0"})
	fakeRun(t, r, "exit 0\n")
	r.openAndCheck(t)
	_, cmd := r.m.Update(tea.KeyPressMsg{Code: 'U', Text: "U"})
	r.drainAll(t, cmd)
	if s.count() != 2 || len(s.calls[1].ids) != 2 || !s.calls[1].force {
		t.Fatalf("calls %+v", s.calls)
	}
}

func TestTheExtensionsWindowChecksButTheSettingsWindowDoesNot(t *testing.T) {
	r, s := updRig(t, `{"packages":["npm:pk"]}`, map[string]string{"npm:pk": "2.1.0"})
	r.drainAll(t, r.m.openSettings(setSession))
	if s.count() != 0 {
		t.Fatalf("the Settings window must not reach the registry: %d calls", s.count())
	}
	r.press("esc")
	r.drainAll(t, r.m.openSettings(setSkills))
	if s.count() != 1 {
		t.Fatalf("the Extensions window checks whichever tab it opens on: %d calls", s.count())
	}
}
