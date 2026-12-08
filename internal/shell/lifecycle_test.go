package shell

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain doubles as the "creampi" the crash test kills: with HELPER set the
// binary starts shell sessions and then blocks until it is killed.
func TestMain(m *testing.M) {
	if os.Getenv("SHELL_TEST_HELPER") == "1" {
		helperMain()
		return
	}
	os.Exit(m.Run())
}

func helperMain() {
	mgr := New(Options{})
	// one session whose program starts an ordinary background child, and one whose
	// program ignores SIGHUP altogether
	a, err := mgr.Start(Spec{Command: `sleep 300 & echo CHILD $!; wait`, Cwd: os.TempDir()})
	if err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	b, err := mgr.Start(Spec{Command: `trap '' HUP; exec sleep 300`, Cwd: os.TempDir()})
	if err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	for {
		out := a.Output(Query{Lines: 50}).Text
		if m := regexp.MustCompile(`CHILD (\d+)`).FindStringSubmatch(out); m != nil {
			fmt.Printf("PIDS %d %s %d\n", a.Info().Pid, m[1], b.Info().Pid)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {} // wait to be killed
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err != nil {
		return false
	}
	// a zombie still answers signal 0: look at the state
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	i := strings.LastIndex(string(b), ")")
	return i >= 0 && i+2 < len(b) && b[i+2] != 'Z'
}

func waitGone(t *testing.T, what string, pid int, d time.Duration) {
	t.Helper()
	end := time.Now().Add(d)
	for alive(pid) {
		if time.Now().After(end) {
			t.Fatalf("%s (pid %d) is still running", what, pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func childPID(t *testing.T, s *Session) int {
	t.Helper()
	re := regexp.MustCompile(`CHILD (\d+)`)
	var pid int
	waitFor(t, "the child's pid", 5*time.Second, func() bool {
		m := re.FindStringSubmatch(s.Output(Query{Lines: 50}).Text)
		if m == nil {
			return false
		}
		pid, _ = strconv.Atoi(m[1])
		return true
	})
	return pid
}

// A graceful quit hangs up every process group, and kills what ignores the
// hang-up after the grace time. No program, nor its children, survives.
func TestShutdownLeavesNoProcessBehind(t *testing.T) {
	m := New(Options{Grace: time.Second})
	polite := mustStart(t, m, `sleep 300 & echo CHILD $!; wait`)
	stubborn := mustStart(t, m, `trap '' HUP; sleep 300 & echo CHILD $!; while :; do sleep 1; done`)
	pc, sc := childPID(t, polite), childPID(t, stubborn)
	pp, sp := polite.Info().Pid, stubborn.Info().Pid
	if len(m.Running()) != 2 {
		t.Fatalf("running: %d", len(m.Running()))
	}
	t0 := time.Now()
	m.Shutdown()
	took := time.Since(t0)
	for name, pid := range map[string]int{"polite shell": pp, "polite child": pc, "stubborn shell": sp, "stubborn child": sc} {
		waitGone(t, name, pid, 2*time.Second)
	}
	if took < 900*time.Millisecond || took > 5*time.Second {
		t.Fatalf("shutdown took %v: the stubborn session should wait out the 1 s grace and then be killed", took)
	}
	if len(m.Running()) != 0 {
		t.Fatalf("still listed as running: %+v", m.Running())
	}
	if !polite.Killed() || !stubborn.Killed() {
		t.Fatal("sessions ended by creampi should say so")
	}
}

func TestPoliteSessionEndsWellInsideTheGraceTime(t *testing.T) {
	m := New(Options{Grace: 5 * time.Second})
	s := mustStart(t, m, `sleep 300`)
	time.Sleep(200 * time.Millisecond)
	t0 := time.Now()
	m.Shutdown()
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("a program that dies on SIGHUP should not wait for the grace time: %v", d)
	}
	waitGone(t, "sleep", s.Info().Pid, time.Second)
}

func mustStart(t *testing.T, m *Manager, script string) *Session {
	t.Helper()
	s, err := m.Start(Spec{Command: script, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// If creampi itself is killed, nothing it started keeps running: the kernel sends
// SIGHUP to each session's program (Pdeathsig) and hangs up its terminal. A program
// that ignores SIGHUP is killed outright when it is the session's own program; one it
// started itself and that also ignores SIGHUP can outlive a crash (design X1b). A
// graceful quit kills the whole group after the grace time.
func TestKilledCreampiLeavesNoChildBehind(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the kernel hangs up a killed creampi's children through Pdeathsig, which only Linux has")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "-test.run=XXX_none")
	cmd.Env = append(os.Environ(), "SHELL_TEST_HELPER=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	var shellPID, childPID, deafPID int
	sc := bufio.NewScanner(out)
	got := make(chan bool, 1)
	go func() {
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "PIDS ") {
				fmt.Sscanf(sc.Text(), "PIDS %d %d %d", &shellPID, &childPID, &deafPID)
				got <- true
				return
			}
		}
		got <- false
	}()
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("the helper did not report its session")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the helper")
	}
	if !alive(shellPID) || !alive(childPID) || !alive(deafPID) {
		t.Fatalf("setup: shell %v child %v deaf %v", alive(shellPID), alive(childPID), alive(deafPID))
	}
	if err := cmd.Process.Kill(); err != nil { // SIGKILL: no chance to clean up
		t.Fatal(err)
	}
	_ = cmd.Wait()
	waitGone(t, "the session's shell", shellPID, 5*time.Second)
	waitGone(t, "the shell's background child", childPID, 5*time.Second)
	waitGone(t, "a program that ignores SIGHUP", deafPID, 5*time.Second)
}
