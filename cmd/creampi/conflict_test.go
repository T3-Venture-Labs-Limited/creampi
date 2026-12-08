package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

func TestAskConflict(t *testing.T) {
	cases := []struct {
		in    string
		allow bool
		want  choice
	}{
		{"f\n", false, choiceFork}, {"Fork\n", true, choiceFork},
		{"o\n", true, choiceOpenAnyway}, {"o\n", false, choiceCancel},
		{"\n", true, choiceCancel}, {"", true, choiceCancel}, {"c\n", true, choiceCancel}, {"yes\n", true, choiceCancel},
	}
	for _, c := range cases {
		var out bytes.Buffer
		if got := askConflict(strings.NewReader(c.in), &out, "in use", c.allow); got != c.want {
			t.Errorf("%q allow=%v: got %v want %v", c.in, c.allow, got, c.want)
		}
		if !strings.Contains(out.String(), "in use") {
			t.Error("warning not shown")
		}
	}
}

func session(t *testing.T) (agentDir, file string) {
	t.Helper()
	agentDir = t.TempDir()
	file = filepath.Join(agentDir, "sessions", "--x--", "2026_abc.jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	hdr := `{"type":"session","version":3,"id":"sid-1","timestamp":"2026-10-16T00:00:00Z","cwd":"/x"}` + "\n"
	if err := os.WriteFile(file, []byte(hdr), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func claim(t *testing.T, agentDir string, pid int, file string) {
	t.Helper()
	d := pi.ClaimsDir(agentDir)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(pi.Claim{PID: pid, Cwd: "/x", SessionFile: file, SessionID: "sid-1"})
	if err := os.WriteFile(filepath.Join(d, "9-a.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGuardOpensFreeSessionAndHoldsLock(t *testing.T) {
	ad, f := session(t)
	var h lock.Holder
	got, err := guardSession(&h, ad, pi.Target{File: f}, strings.NewReader(""), &bytes.Buffer{})
	if err != nil || got.File != f || h.Current() != f {
		t.Fatalf("%+v %v %q", got, err, h.Current())
	}
	h.Release()
}

func TestGuardWarnsAboutPlainPiAndHonoursAnswers(t *testing.T) {
	ad, f := session(t)
	claim(t, ad, os.Getpid(), f)
	for _, c := range []struct {
		in       string
		wantFork bool
		wantErr  bool
	}{{"o\n", false, false}, {"f\n", true, false}, {"\n", false, true}, {"c\n", false, true}} {
		var h lock.Holder
		var out bytes.Buffer
		got, err := guardSession(&h, ad, pi.Target{File: f}, strings.NewReader(c.in), &out)
		if !strings.Contains(out.String(), "may be using this session") {
			t.Fatalf("no warning: %q", out.String())
		}
		if (err != nil) != c.wantErr || (got.Fork != "") != c.wantFork {
			t.Fatalf("%q: %+v %v", c.in, got, err)
		}
		if c.wantErr || c.wantFork {
			if _, ok := lock.Read(f); ok {
				t.Fatalf("%q: lock left behind", c.in)
			}
		} else if h.Current() != f {
			t.Fatal("open anyway must hold the lock")
		}
		h.Release()
	}
}

func TestGuardIgnoresDeadClaimAndRefusesHeldLock(t *testing.T) {
	ad, f := session(t)
	claim(t, ad, 1<<22+12345, f) // no such process
	var h lock.Holder
	if _, err := guardSession(&h, ad, pi.Target{File: f}, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var h2 lock.Holder
	var out bytes.Buffer
	if _, err := guardSession(&h2, ad, pi.Target{File: f}, strings.NewReader("\n"), &out); err == nil || !strings.Contains(out.String(), "another creampi") {
		t.Fatalf("second creampi not refused: %v %q", err, out.String())
	}
	h.Release()
}
