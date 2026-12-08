package app

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
)

// diffRig is a model whose clock and counts reader are fakes.
type diffRig struct {
	m     *Model
	now   time.Time
	calls int
	stat  gitdiff.Stat
	err   error
	dirs  []string
}

func newDiffRig(t *testing.T) *diffRig {
	t.Helper()
	r := &diffRig{now: time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)}
	r.m = newModel(&fakeBackend{})
	r.m.cwd = "/work/a"
	r.m.now = func() time.Time { return r.now }
	r.m.ds.fn = func(_ context.Context, dir string) (gitdiff.Stat, error) {
		r.calls++
		r.dirs = append(r.dirs, dir)
		return r.stat, r.err
	}
	return r
}

// settle fires the scheduled read the way the timer would, and feeds the result back.
func (r *diffRig) settle() {
	cmd := r.m.diffTick(diffTickMsg{gen: r.m.ds.gen})
	if cmd != nil {
		r.m.Update(cmd())
	}
}

func TestFormattingTheCounts(t *testing.T) {
	for n, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1k", 1234: "1.2k", 20900: "20.9k", 99_949: "99.9k", 100_000: "100k", 150_400: "150k", 999_499: "999k", 999_500: "1M", 1_300_000: "1.3M"} {
		if got := shortCount(n); got != want {
			t.Errorf("shortCount(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestTheCountsReadAsInTheSpec(t *testing.T) {
	r := newDiffRig(t)
	r.stat = gitdiff.Stat{Added: 20900, Removed: 518}
	r.m.diffKick()
	r.settle()
	if got := r.m.diffText(); got != "+20.9k −518" {
		t.Errorf("counts = %q", got)
	}
	r.stat = gitdiff.Stat{}
	r.now = r.now.Add(5 * time.Second)
	r.m.diffKick()
	r.settle()
	if got := r.m.diffText(); got != "" {
		t.Errorf("zero changes must show nothing, got %q", got)
	}
}

func TestFinishingAnEditToolRefreshesWithinTwoSeconds(t *testing.T) {
	r := newDiffRig(t)
	r.stat = gitdiff.Stat{Added: 10}
	r.m.diffKick()
	r.settle()
	if r.calls != 1 {
		t.Fatalf("calls = %d", r.calls)
	}
	// the edit ends a moment later: a read is scheduled no later than two seconds after the last
	r.now = r.now.Add(500 * time.Millisecond)
	r.stat = gitdiff.Stat{Added: 13}
	cmd := r.m.diffEvent("tool_execution_end", "edit")
	if cmd == nil {
		t.Fatal("an edit finishing must schedule a read")
	}
	if wait := r.m.ds.due.Sub(r.now); wait > 2*time.Second {
		t.Errorf("the read is %v away, want within 2s", wait)
	}
	r.now = r.m.ds.due
	r.settle()
	if got := r.m.diffText(); got != "+13 −0" {
		t.Errorf("counts = %q", got)
	}
}

func TestOnlyToolsThatCanChangeFilesTrigger(t *testing.T) {
	r := newDiffRig(t)
	for _, tool := range []string{"read", "grep", "find", "ls"} {
		if r.m.diffEvent("tool_execution_end", tool) != nil {
			t.Errorf("%s cannot change files", tool)
		}
	}
	for _, tool := range []string{"edit", "write", "bash"} {
		r.m.ds.due = time.Time{}
		if r.m.diffEvent("tool_execution_end", tool) == nil {
			t.Errorf("%s may change files", tool)
		}
	}
	r.m.ds.due = time.Time{}
	if r.m.diffEvent("agent_end", "") == nil {
		t.Error("the end of a turn must trigger")
	}
	r.m.ds.due = time.Time{}
	if r.m.diffEvent("agent_settled", "") == nil {
		t.Error("a settled turn must trigger")
	}
}

func TestABurstOfTriggersGivesOneCall(t *testing.T) {
	r := newDiffRig(t)
	first := r.m.diffKick()
	for i := 0; i < 20; i++ {
		if r.m.diffKick() != nil {
			t.Fatal("a second timer was armed while one was waiting")
		}
		r.m.diffEvent("tool_execution_end", "bash")
	}
	if first == nil {
		t.Fatal("the first trigger schedules the read")
	}
	r.settle()
	if r.calls != 1 {
		t.Errorf("a burst of 41 triggers made %d calls, want 1", r.calls)
	}
}

func TestReadsAreAtLeastTwoSecondsApart(t *testing.T) {
	r := newDiffRig(t)
	r.m.diffKick()
	r.settle()
	r.now = r.now.Add(300 * time.Millisecond)
	r.m.diffKick()
	if gap := r.m.ds.due.Sub(r.m.ds.last); gap < diffEvery {
		t.Errorf("the next read is %v after the last, want at least %v", gap, diffEvery)
	}
}

func TestAResultForAnOldFolderIsDropped(t *testing.T) {
	r := newDiffRig(t)
	r.stat = gitdiff.Stat{Added: 99}
	r.m.diffKick()
	cmd := r.m.diffTick(diffTickMsg{gen: r.m.ds.gen}) // the read starts for /work/a
	r.m.cwd = "/work/b"                               // the folder changes while git runs
	msg := cmd()
	r.now = r.now.Add(3 * time.Second)
	_, next := r.m.Update(msg)
	if r.m.ds.known || r.m.diffText() != "" {
		t.Errorf("another folder's numbers were taken: %q", r.m.diffText())
	}
	if next == nil {
		t.Fatal("the new folder must get its own read")
	}
	r.settle()
	if got := r.dirs[len(r.dirs)-1]; got != "/work/b" {
		t.Errorf("last read was for %q", got)
	}
}

func TestNumbersOfAnotherFolderAreNeverShown(t *testing.T) {
	r := newDiffRig(t)
	r.stat = gitdiff.Stat{Added: 5, Removed: 1}
	r.m.diffKick()
	r.settle()
	r.m.cwd = "/work/b"
	if r.m.diffText() != "" {
		t.Error("the old folder's counts show in the new one")
	}
}

func TestAFailedOrTimedOutReadShowsNothing(t *testing.T) {
	r := newDiffRig(t)
	r.stat = gitdiff.Stat{Added: 5}
	r.m.diffKick()
	r.settle()
	r.err = context.DeadlineExceeded
	r.now = r.now.Add(3 * time.Second)
	r.m.diffKick()
	r.settle()
	if r.m.diffText() != "" {
		t.Errorf("a timed-out count must show nothing, got %q", r.m.diffText())
	}
}

func TestNotARepositoryStopsAskingAndShowsNothing(t *testing.T) {
	r := newDiffRig(t)
	r.err = gitdiff.ErrNotRepo
	r.m.diffKick()
	r.settle()
	if r.m.diffText() != "" || r.m.diffKick() != nil {
		t.Error("a folder that is not a repository gets no counts and no more reads")
	}
	if !errors.Is(r.err, gitdiff.ErrNotRepo) || r.calls != 1 {
		t.Errorf("calls = %d", r.calls)
	}
	r.m.cwd = "/work/repo" // another folder is asked again
	if r.m.diffKick() == nil {
		t.Error("a new folder must be read")
	}
}

func TestATriggerDuringAReadRunsOneMoreAfterIt(t *testing.T) {
	r := newDiffRig(t)
	r.m.diffKick()
	cmd := r.m.diffTick(diffTickMsg{gen: r.m.ds.gen})
	r.m.diffKick() // an edit finishes while git runs
	r.now = r.now.Add(time.Second)
	r.m.diffTick(diffTickMsg{gen: r.m.ds.gen}) // its timer fires while the first read is still running
	if r.calls != 0 {
		t.Fatalf("the second read must wait for the first")
	}
	_, next := r.m.Update(cmd())
	if next == nil || !strings.Contains(r.m.ds.cwd, "work") {
		t.Fatal("the trigger that arrived during the read must schedule another")
	}
}

func TestStartAndFocusAndBranchTriggerARead(t *testing.T) {
	r := newDiffRig(t)
	if _, cmd := r.m.Update(branchMsg{cwd: "/work/a", branch: "dev-152"}); cmd == nil {
		t.Error("the first branch lookup (start, a new folder) must trigger a read")
	}
	r.m.ds.due = time.Time{}
	if _, cmd := r.m.Update(focusMsg()); cmd == nil {
		t.Error("regaining focus must trigger a read")
	}
}

func focusMsg() tea.Msg { return tea.FocusMsg{} }
