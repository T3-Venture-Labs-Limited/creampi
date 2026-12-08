package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// A crash report from Pi that echoes the environment must not put a secret in the debug log.
func TestACrashThatEchoesASecretIsLoggedWithoutIt(t *testing.T) {
	const value = "rw-0123456789abcdef"
	v := secrets.NewVault(filepath.Join(t.TempDir(), "k.env"))
	if err := v.Put("RAILWAY_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "d.log")
	log, err := debuglog.Open(p, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	log.Scrub = v.Scrub                                                          // the way main wires it
	if err := v.Put("LATER_TOKEN", "added-after-the-log-opened-1"); err != nil { // a secret added during the session
		t.Fatal(err)
	}
	logCrash(log, proc.Crash{Err: errors.New("exit status 1 with RAILWAY_TOKEN=" + value), Stderr: []string{"env: RAILWAY_TOKEN=" + value, "LATER_TOKEN=added-after-the-log-opened-1", "bun crash report"}})
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), value) || strings.Contains(string(b), "added-after-the-log-opened-1") {
		t.Fatalf("the debug log holds the value:\n%s", b)
	}
	if !strings.Contains(string(b), "‹RAILWAY_TOKEN›") || !strings.Contains(string(b), "bun crash report") {
		t.Errorf("the log lost its content:\n%s", b)
	}
}
