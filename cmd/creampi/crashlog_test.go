package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

// A crash must reach debug.log with Pi's last stderr lines, because the chat
// notice goes away with the window and Bun's crash report is in those lines.
func TestCrashIsWrittenToTheDebugLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	log, err := debuglog.Open(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	logCrash(log, proc.Crash{
		Err:    errors.New("signal: illegal instruction"),
		Stderr: []string{"panic(main thread): Segmentation fault at address 0x0", "https://bun.report/1.3.14/abc"},
	})
	log.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{"pi exited unexpectedly: signal: illegal instruction", "pi stderr: panic(main thread)", "pi stderr: https://bun.report/1.3.14/abc"} {
		if !strings.Contains(got, want) {
			t.Errorf("debug.log is missing %q:\n%s", want, got)
		}
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("debug.log mode %v, want 0600", st.Mode().Perm())
	}
}

func TestLoggingACrashWithNoLogDoesNotPanic(t *testing.T) {
	logCrash(nil, proc.Crash{Err: errors.New("x"), Stderr: []string{"y"}})
}
