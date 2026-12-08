package pi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
)

func fixture(t *testing.T) (agent, file string) {
	t.Helper()
	agent = t.TempDir()
	dir := filepath.Join(agent, "sessions", "--w--")
	file = writeSession(t, dir, "2026-10-17T09-00-00_s1.jsonl", sessionBody("s1", "", msg("user", "hello")))
	return agent, file
}

// claim writes a live-session claim like the session manager extension does.
func claim(t *testing.T, agent, file, id string, pid int) {
	t.Helper()
	dir := ClaimsDir(agent)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"pid": pid, "sessionFile": file, "sessionId": id})
	if err := os.WriteFile(filepath.Join(dir, "1234-abc.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func okTrash(moved *[]string) Trasher {
	return func(_ context.Context, f string) (bool, error) {
		*moved = append(*moved, f)
		return true, os.Remove(f)
	}
}

func TestDeleteMovesToTrash(t *testing.T) {
	agent, file := fixture(t)
	var moved []string
	how, err := Deleter{AgentDir: agent, Trash: okTrash(&moved)}.Delete(context.Background(), file, "s1", false)
	if err != nil || how != "moved to trash" || len(moved) != 1 {
		t.Fatalf("%q %v %v", how, err, moved)
	}
}

func TestDeleteRefusesTheOpenSession(t *testing.T) {
	agent, file := fixture(t)
	_, err := Deleter{AgentDir: agent, Open: file}.Delete(context.Background(), file, "s1", true)
	var r *RefusedError
	if !errors.As(err, &r) || !strings.Contains(r.Reason, "open session") {
		t.Fatalf("%v", err)
	}
	if _, serr := os.Stat(file); serr != nil {
		t.Fatal("the file was touched")
	}
}

func TestDeleteRefusesAClaimedSession(t *testing.T) {
	agent, file := fixture(t)
	claim(t, agent, file, "s1", os.Getpid()) // this test process is the live Pi
	_, err := Deleter{AgentDir: agent}.Delete(context.Background(), file, "s1", true)
	var r *RefusedError
	if !errors.As(err, &r) || !strings.Contains(r.Reason, "open in pi") {
		t.Fatalf("%v", err)
	}
	if _, serr := os.Stat(file); serr != nil {
		t.Fatal("the file was touched")
	}
}

func TestDeleteIgnoresAClaimFromADeadPid(t *testing.T) {
	agent, file := fixture(t)
	cmd := exec.Command("true")
	_ = cmd.Run()
	claim(t, agent, file, "s1", cmd.ProcessState.Pid()) // finished: not alive
	var moved []string
	if _, err := (Deleter{AgentDir: agent, Trash: okTrash(&moved)}).Delete(context.Background(), file, "s1", false); err != nil {
		t.Fatalf("a dead claim blocked the delete: %v", err)
	}
}

func TestDeleteRefusesASessionLockedByAnotherCreampi(t *testing.T) {
	agent, file := fixture(t)
	held, err := lock.Acquire(file, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(held.Release)
	_, err = Deleter{AgentDir: agent}.Delete(context.Background(), file, "s1", true)
	var r *RefusedError
	if !errors.As(err, &r) || !strings.Contains(r.Reason, "locked by creampi") {
		t.Fatalf("%v", err)
	}
}

func TestDeleteIgnoresAStaleLockAndRemovesItsFile(t *testing.T) {
	agent, file := fixture(t)
	host, _ := os.Hostname()
	stale, _ := json.Marshal(map[string]any{"pid": 2147483000, "host": host})
	if err := os.WriteFile(lock.Path(file), stale, 0o600); err != nil {
		t.Fatal(err)
	}
	var moved []string
	if _, err := (Deleter{AgentDir: agent, Trash: okTrash(&moved)}).Delete(context.Background(), file, "s1", false); err != nil {
		t.Fatalf("a stale lock blocked the delete: %v", err)
	}
	if _, err := os.Stat(lock.Path(file)); err == nil {
		t.Fatal("the stale lock file was left behind")
	}
}

func TestDeleteWithoutATrashToolNeedsExplicitPermission(t *testing.T) {
	agent, file := fixture(t)
	none := func(context.Context, string) (bool, error) { return false, nil }
	d := Deleter{AgentDir: agent, Trash: none}
	if _, err := d.Delete(context.Background(), file, "s1", false); !errors.Is(err, ErrNoTrash) {
		t.Fatalf("want ErrNoTrash, got %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("deleted without permission")
	}
	how, err := d.Delete(context.Background(), file, "s1", true)
	if err != nil || how != "deleted" {
		t.Fatalf("%q %v", how, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("still there")
	}
}

func TestAFailingTrashToolIsAnErrorNotASilentPermanentDelete(t *testing.T) {
	agent, file := fixture(t)
	bad := func(context.Context, string) (bool, error) { return true, errors.New("trash failed: no space") }
	_, err := Deleter{AgentDir: agent, Trash: bad}.Delete(context.Background(), file, "s1", true)
	if err == nil || !strings.Contains(err.Error(), "no space") {
		t.Fatalf("%v", err)
	}
	if _, serr := os.Stat(file); serr != nil {
		t.Fatal("the file was removed after the trash failed")
	}
}

func TestGuardIsCheckedAgainRightBeforeAPermanentDelete(t *testing.T) {
	agent, file := fixture(t)
	calls := 0
	// the first check passes; while the trash lookup runs, a Pi claims the session
	none := func(context.Context, string) (bool, error) {
		calls++
		claim(t, agent, file, "s1", os.Getpid())
		return false, nil
	}
	_, err := Deleter{AgentDir: agent, Trash: none}.Delete(context.Background(), file, "s1", true)
	var r *RefusedError
	if !errors.As(err, &r) {
		t.Fatalf("a claim that appeared after the first check was ignored: %v", err)
	}
	if _, serr := os.Stat(file); serr != nil {
		t.Fatal("deleted a claimed session")
	}
}

func TestSystemTrashReportsMissingToolsWithoutFailing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	found, err := SystemTrash(context.Background(), "/nope")
	if found || err != nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestSystemTrashTimesOutInsteadOfHanging(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "trash"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(context.Background(), 600*1e6) // 0.6 s: shorter than the 5 s limit
	defer cancel()
	found, err := SystemTrash(ctx, "/x")
	if !found || err == nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestSystemTrashRefusesRelativePaths(t *testing.T) {
	found, err := SystemTrash(context.Background(), "--help")
	if !found || err == nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
}
