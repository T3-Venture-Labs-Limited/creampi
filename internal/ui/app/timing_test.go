package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
)

// TestTimingHook records a slow step and a key's wait when timing is on, and
// writes nothing when it is off.
func TestTimingHook(t *testing.T) {
	dir := t.TempDir()
	log, err := debuglog.Open(filepath.Join(dir, "debug.log"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	slow := New()
	slow.Trace = log
	slow.Update(tea.KeyPressMsg{Code: 'x'})
	time.Sleep(6 * time.Millisecond) // the key waited between arrival and handling
	slow.Update(tea.KeyPressMsg{Code: 'x'})
	log.Close()
	got, err := os.ReadFile(filepath.Join(dir, "debug.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, want := range []string{"ui tea.KeyPressMsg", "ui key-wait"} {
		if !strings.Contains(text, want) {
			t.Errorf("timing log missing %q:\n%s", want, text)
		}
	}

	off := New()
	off.Update(tea.KeyPressMsg{Code: 'x'})
	if _, err := os.Stat(filepath.Join(dir, "debug.log")); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(dir, "debug.log"))
	if string(again) != text {
		t.Error("timing wrote when it was off")
	}
}
