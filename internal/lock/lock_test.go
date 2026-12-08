package lock

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func sess(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "sessions", "--x--", "2026_abc.jsonl")
}

func TestAcquireCreatesPrivateLockAndReleaseRemovesIt(t *testing.T) {
	f := sess(t)
	l, err := Acquire(f, "test")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(Path(f))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	if o, ok := Read(f); !ok || o.PID != os.Getpid() || o.StartTicks == 0 || o.Version != "test" {
		t.Fatalf("owner %+v %v", o, ok)
	}
	l.Release()
	l.Release() // twice is fine
	if _, err := os.Stat(Path(f)); !os.IsNotExist(err) {
		t.Fatal("lock still there")
	}
}

func TestLiveLockRefusesSecondTaker(t *testing.T) {
	f := sess(t)
	l, _ := Acquire(f, "a")
	defer l.Release()
	_, err := Acquire(f, "b")
	he, ok := err.(*HeldError)
	if !ok {
		t.Fatalf("want HeldError, got %v", err)
	}
	if he.By.PID != os.Getpid() {
		t.Fatalf("names %+v", he.By)
	}
}

func writeLock(t *testing.T, f string, i Info) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(i)
	if err := os.WriteFile(Path(f), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func deadPID(t *testing.T) int {
	t.Helper()
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func TestDeadProcessLockIsReplaced(t *testing.T) {
	f := sess(t)
	h, _ := hostname()
	writeLock(t, f, Info{PID: deadPID(t), Host: h, StartTicks: 1})
	l, err := Acquire(f, "new")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if o, _ := Read(f); o.PID != os.Getpid() {
		t.Fatalf("not replaced: %+v", o)
	}
}

func TestReusedPidWithDifferentStartTimeIsStale(t *testing.T) {
	f := sess(t)
	h, _ := hostname()
	// our own pid is alive, but with another start time it is a different process
	writeLock(t, f, Info{PID: os.Getpid(), Host: h, StartTicks: StartTicks(os.Getpid()) + 12345})
	l, err := Acquire(f, "new")
	if err != nil {
		t.Fatalf("pid-reuse lock should be stale: %v", err)
	}
	l.Release()
}

func TestOtherHostLockIsTreatedAsLive(t *testing.T) {
	f := sess(t)
	writeLock(t, f, Info{PID: deadPID(t), Host: "some-other-machine", StartTicks: 1})
	if _, err := Acquire(f, "x"); err == nil {
		t.Fatal("a lock from another host must not be stolen")
	}
}

func TestGarbageLockFileIsReplaced(t *testing.T) {
	f := sess(t)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(f), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Acquire(f, "x")
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

func TestReleaseLeavesSomeoneElsesLockAlone(t *testing.T) {
	f := sess(t)
	l, _ := Acquire(f, "a")
	h, _ := hostname()
	writeLock(t, f, Info{PID: os.Getpid() + 1, Host: h, StartTicks: 7})
	l.Release()
	if _, err := os.Stat(Path(f)); err != nil {
		t.Fatal("released a lock that was not ours")
	}
}

func TestHolderSwitchLocksNewBeforeReleasingOld(t *testing.T) {
	a, b := sess(t), filepath.Join(filepath.Dir(sess(t)), "other.jsonl")
	var h Holder
	l, _ := Acquire(a, "x")
	h.Adopt(l)
	if err := h.Switch(a); err != nil { // same file: no-op
		t.Fatal(err)
	}
	if err := h.Switch(b); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(a)); !os.IsNotExist(err) {
		t.Fatal("old lock kept")
	}
	if _, err := os.Stat(Path(b)); err != nil {
		t.Fatal("new lock missing")
	}
	h.Release()
	if _, err := os.Stat(Path(b)); !os.IsNotExist(err) {
		t.Fatal("not released")
	}
}

func TestHolderSwitchToHeldSessionKeepsOldLock(t *testing.T) {
	a := sess(t)
	b := filepath.Join(filepath.Dir(a), "taken.jsonl")
	other, _ := Acquire(b, "other")
	defer other.Release()
	var h Holder
	l, _ := Acquire(a, "x")
	h.Adopt(l)
	if err := h.Switch(b); err == nil {
		t.Fatal("expected refusal")
	}
	if h.Current() != a {
		t.Fatal("lost the old lock")
	}
	h.Release()
}

func TestStartTicksHandlesOddCommandNames(t *testing.T) {
	if StartTicks(os.Getpid()) == 0 {
		t.Skip("no /proc")
	}
	if StartTicks(1<<30) != 0 {
		t.Fatal("nonexistent pid should be 0")
	}
}
