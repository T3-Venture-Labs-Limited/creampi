package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
)

// fakePi is an executable that stands for `pi`: it writes its arguments and its environment to a file, says what
// it is told to, and exits with the status it is told to.
func fakePi(t *testing.T, say string, status string) (path, record string) {
	t.Helper()
	dir := t.TempDir()
	path, record = filepath.Join(dir, "pi"), filepath.Join(dir, "record")
	script := "#!/bin/sh\n{ echo \"ARGS: $*\"; env; } > " + record + "\n" + say + "\nexit " + status + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, record
}

// selfRig is a conversation that can run /update pi against a fake pi.
func selfRig(t *testing.T, say, status string) (*Model, *fakeBackend, string) {
	t.Helper()
	be := &fakeBackend{}
	m := newModel(be)
	path, record := fakePi(t, say, status)
	m.piPath = path
	m.agentDir, m.cwd = t.TempDir(), t.TempDir()
	m.piNewer, m.piHave = "1.6.0", "1.5.0"
	m.piVersionCheck = func() (string, string, error) { return "1.6.0", "1.6.0", nil }
	conversation(m, 1)
	return m, be, record
}

// confirm runs /update pi and answers Update, playing the stop, the command and the start all the way out.
func confirm(t *testing.T, m *Model) {
	t.Helper()
	submitLine(m, "/update pi")
	if m.picker != "piupdate" {
		t.Fatalf("no question: picker %q toast %q", m.picker, m.toast)
	}
	pressRun(m, "down")
	pressRun(m, "enter")
}

func announced(m *Model, sub string) bool { return announcements(m, sub) > 0 }

func TestUpdatePiAsksFirstShowingTheCommandAndRunsNothingBeforeTheConfirmation(t *testing.T) {
	m, be, record := selfRig(t, "echo updating", "0")
	submitLine(m, "/update pi")
	if m.picker != "piupdate" {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
	out := screen(m)
	for _, want := range []string{"Update Pi?", "pi update --self", "with:", "stopped first", "Pi 1.6.0 is available (this is 1.5.0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("the question lacks %q:\n%s", want, out)
		}
	}
	if be.paused != 0 {
		t.Error("Pi was stopped before the confirmation")
	}
	if _, err := os.Stat(record); err == nil {
		t.Error("the command ran before the confirmation")
	}
}

func TestDecliningLeavesPiRunningAndRunsNothing(t *testing.T) {
	for _, how := range []string{"esc", "cancel"} {
		m, be, record := selfRig(t, "echo updating", "0")
		submitLine(m, "/update pi")
		if how == "esc" {
			pressRun(m, "esc")
		} else {
			pressRun(m, "enter") // the first row is Cancel
		}
		if m.picker == "piupdate" || m.dialogs.Len() != 0 {
			t.Fatalf("%s: the question should close", how)
		}
		if be.paused != 0 || be.resumed != 0 || m.upi.active {
			t.Errorf("%s: Pi was touched: paused %d resumed %d", how, be.paused, be.resumed)
		}
		if _, err := os.Stat(record); err == nil {
			t.Errorf("%s: the command ran", how)
		}
	}
}

func TestConfirmingStopsPiRunsPisOwnUpdateAndStartsItAgainOnTheSameSession(t *testing.T) {
	t.Setenv("CREAMPI_SOCK", "/run/user/1000/creampi/bridge.sock")
	t.Setenv("CREAMPI_TOKEN", "a-secret-token")
	m, be, record := selfRig(t, "echo 'pi 1.6.0 installed'", "0")
	var stoppedBeforeCommand, commandRanBeforeStart bool
	be.onPause = func() { _, err := os.Stat(record); stoppedBeforeCommand = err != nil }
	be.onResume = func() { _, err := os.Stat(record); commandRanBeforeStart = err == nil }
	confirm(t, m)
	if be.paused != 1 || be.resumed != 1 {
		t.Fatalf("Pi is stopped once and started once: paused %d resumed %d", be.paused, be.resumed)
	}
	if !stoppedBeforeCommand || !commandRanBeforeStart {
		t.Errorf("the order is stop, command, start: stopped first %v, command done before the start %v", stoppedBeforeCommand, commandRanBeforeStart)
	}
	rec, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(rec), "ARGS: update --self\n") {
		t.Errorf("the command: %q", strings.SplitN(string(rec), "\n", 2)[0])
	}
	for _, bad := range []string{"CREAMPI_SOCK", "CREAMPI_TOKEN", "a-secret-token", "bridge.sock"} {
		if strings.Contains(string(rec), bad) {
			t.Errorf("the update command was given %q", bad)
		}
	}
	if m.upi.active || m.crash != nil {
		t.Errorf("active %v crash %v", m.upi.active, m.crash)
	}
	if !announced(m, "Pi was updated, and started again on the same session") || !announced(m, "pi 1.6.0 installed") {
		t.Errorf("the transcript says what happened and what Pi said: %v", m.ntf.list)
	}
}

func TestOutputIsShownLiveWhileItRuns(t *testing.T) {
	m, _, _ := selfRig(t, "echo 'downloading 1.6.0'", "0")
	var sawLog bool
	m.pkgStart = nil
	submitLine(m, "/update pi")
	pressRun(m, "down")
	_, cmd := m.Update(keyPress("enter"))
	// the first message is the stop; then the command's own lines arrive one by one
	next := cmd()
	_, c2 := m.Update(next)
	if m.picker != "pkglog" {
		t.Fatalf("the log window shows the command: picker %q", m.picker)
	}
	sawLog = strings.Contains(screen(m), "$ pi update --self")
	run(m, c2)
	if !sawLog {
		t.Errorf("the command is the first line of the log:\n%s", screen(m))
	}
}

func TestPisRefusalIsShownAsItIsAndPiIsRunningAgain(t *testing.T) {
	m, be, _ := selfRig(t, "echo 'pi cannot update itself: it was installed by pacman. Run: sudo pacman -Syu pi' >&2", "1")
	confirm(t, m)
	if be.paused != 1 || be.resumed != 1 {
		t.Fatalf("Pi must be started again after a refusal: paused %d resumed %d", be.paused, be.resumed)
	}
	if !announced(m, "Pi was not updated. It was started again on the same session") {
		t.Errorf("announcements %v", m.ntf.list)
	}
	if !announced(m, "pi cannot update itself: it was installed by pacman. Run: sudo pacman -Syu pi") {
		t.Errorf("Pi's answer is shown as it was written: %v", m.ntf.list)
	}
	if m.upi.active || m.crash != nil {
		t.Error("Pi is running again")
	}
}

func TestIfPiCannotBeStartedAgainTheSessionSaysSoAndCtrlRTriesAgain(t *testing.T) {
	m, be, _ := selfRig(t, "echo ok", "0")
	be.resumeErr = os.ErrPermission
	confirm(t, m)
	if m.crash == nil || !announced(m, "could not be started again: ctrl+r tries again") {
		t.Fatalf("crash %v announcements %v", m.crash, m.ntf.list)
	}
	if !strings.Contains(screen(m), "Pi exited") {
		t.Errorf("the screen says Pi is not running:\n%s", screen(m))
	}
}

func TestUpdatePiRefusesWhileATurnRunsAndRunsNothing(t *testing.T) {
	m, be, record := selfRig(t, "echo x", "0")
	m.working = true
	submitLine(m, "/update pi")
	if m.picker == "piupdate" || !strings.Contains(m.toast, "wait until the turn ends") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
	if be.paused != 0 {
		t.Error("Pi was stopped")
	}
	if _, err := os.Stat(record); err == nil {
		t.Error("the command ran")
	}
}

func TestUpdatePiRefusesWhileASubagentRuns(t *testing.T) {
	m, be, _ := selfRig(t, "echo x", "0")
	m.Update(widgetEv(runJSON("a", "running", "")))
	submitLine(m, "/update pi")
	if m.picker == "piupdate" || !strings.Contains(m.toast, "a subagent is still running") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
	if be.paused != 0 {
		t.Error("Pi was stopped")
	}
}

func TestUpdatePiRefusesWhileAnAgentRunsInAShellSession(t *testing.T) {
	m, be, _ := selfRig(t, "echo x", "0")
	dir := t.TempDir()
	agent := filepath.Join(dir, "pi-work")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := shell.New(shell.Options{})
	t.Cleanup(mgr.Shutdown)
	m.SetShells(mgr)
	if _, err := mgr.Start(shell.Spec{Name: "reviewer", Command: agent, Cwd: dir}); err != nil {
		t.Fatal(err)
	}
	if got := m.piShellRunning(); got != "reviewer" {
		t.Fatalf("the running pi launcher is found: %q", got)
	}
	submitLine(m, "/update pi")
	if m.picker == "piupdate" || !strings.Contains(m.toast, "an agent is still running in the shell session reviewer") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
	if be.paused != 0 {
		t.Error("Pi was stopped")
	}
}

func TestAShellSessionThatIsNotPiDoesNotBlockTheUpdate(t *testing.T) {
	m, _, _ := selfRig(t, "echo x", "0")
	mgr := shell.New(shell.Options{})
	t.Cleanup(mgr.Shutdown)
	m.SetShells(mgr)
	if _, err := mgr.Start(shell.Spec{Name: "build", Command: "sleep 30", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if got := m.piShellRunning(); got != "" {
		t.Errorf("a build is not an agent using Pi: %q", got)
	}
}

func TestNothingIsSentToPiWhileItIsBeingUpdated(t *testing.T) {
	m, be, _ := selfRig(t, "echo x", "0")
	m.upi.active = true
	submitLine(m, "hello")
	if !strings.Contains(m.toast, "Pi is being updated") || len(be.writes) != 0 {
		t.Errorf("toast %q, writes %v", m.toast, be.writes)
	}
	submitLine(m, "/update pi")
	if !strings.Contains(m.toast, "already being updated") {
		t.Errorf("toast %q", m.toast)
	}
}

func TestUpdatePiIsACommandAndAPaletteEntryAndPlainUpdateStillOnlyUpdatesExtensions(t *testing.T) {
	found := false
	for _, c := range commandTable() {
		found = found || (c.label == "Update Pi" && c.action == "updatepi")
	}
	if !found {
		t.Error("no Update Pi command")
	}
	m, be, record := selfRig(t, "echo x", "0")
	submitLine(m, "/update")
	if m.picker == "piupdate" || be.paused != 0 {
		t.Error("plain /update must not touch Pi")
	}
	if _, err := os.Stat(record); err == nil {
		t.Error("the fake pi was run by plain /update")
	}
}

func TestAPiThatDoesNotKnowTheFlagIsToldToUpdateInATerminal(t *testing.T) {
	m, _, _ := selfRig(t, "echo 'error: unknown option --self' >&2", "2")
	confirm(t, m)
	if !announced(m, "This Pi does not know `--self`: run `pi update` in a terminal.") {
		t.Errorf("announcements %v", m.ntf.list)
	}
}
