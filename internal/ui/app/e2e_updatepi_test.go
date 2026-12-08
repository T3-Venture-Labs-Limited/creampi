package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
)

// /update pi against real Pi and the real runner, with a fake `pi` standing in for the command that would replace
// Pi's files: Pi is stopped, the session lock is held the whole time, the command runs, and Pi is started again on
// the same session with the conversation intact and still able to answer.
func TestE2EUpdatePiStopsAndRestartsPiOnTheSameSessionHoldingTheLockThroughout(t *testing.T) {
	l := newLive(t, liveOpt{})
	l.pump("the model card", func() bool { return l.m.model != "" })
	l.say("remember this before the update")
	l.settle()
	file := l.r.SessionFile()
	if file == "" {
		t.Fatal("no session file")
	}
	before, held := lock.Live(file)
	if !held {
		t.Fatalf("the session lock is not held before the update")
	}

	dir := t.TempDir()
	record := filepath.Join(dir, "record")
	script := "#!/bin/sh\n{ echo \"ARGS: $*\"; if [ -e '" + lock.Path(file) + "' ]; then echo LOCK-PRESENT; fi; } > " + record + "\necho 'fake: pi is up to date'\n"
	fake := filepath.Join(dir, "pi")
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	l.m.piPath = fake
	l.m.piNewer, l.m.piHave = "9.9.9", "1.5.0"
	l.m.piVersionCheck = func() (string, string, error) { return "1.5.0", "1.5.0", nil }

	l.exec(l.m.updatePi())
	l.pump("the question", func() bool { return l.m.picker == "piupdate" })
	l.press("down")
	l.press("enter")
	l.pump("the update to end", func() bool {
		_, err := os.Stat(record)
		return err == nil && !l.m.upi.active && l.m.crash == nil && l.m.picker != "pkglog"
	})

	rec, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(rec), "ARGS: update --self\n") || !strings.Contains(string(rec), "LOCK-PRESENT") {
		t.Errorf("the command ran with the lock held: %q", rec)
	}
	after, held := lock.Live(file)
	if !held || after.PID != before.PID {
		t.Errorf("the session lock must be creampi's own throughout: before %+v after %+v held %v", before, after, held)
	}
	if got := l.r.SessionFile(); got != file {
		t.Errorf("Pi must be started again on the same session: %q vs %q", got, file)
	}
	l.pump("the conversation to be read again", l.sees("remember this before the update"))
	if !announced(l.m, "Pi was updated, and started again on the same session") {
		t.Errorf("the notifications say so: %v", l.m.ntf.list)
	}

	// and Pi answers again
	before2 := len(l.e.Fake.Requests())
	l.say("a question after the update")
	l.settle()
	if len(l.e.Fake.Requests()) <= before2 {
		t.Error("Pi did not answer after it was started again")
	}
}
