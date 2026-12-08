package notify

import (
	"strings"
	"testing"
	"time"
)

func TestShouldFollowsFocusAndTheUnknownFocusGate(t *testing.T) {
	long := 11 * time.Second
	short := 2 * time.Second
	if Should(false, true, false, long) {
		t.Fatal("disabled")
	}
	if Should(true, true, true, long) {
		t.Fatal("focused windows stay quiet")
	}
	if !Should(true, true, false, short) {
		t.Fatal("a blurred window notifies even for a short run")
	}
	if Should(true, false, false, short) {
		t.Fatal("unknown focus and a short run stays quiet")
	}
	if !Should(true, false, false, long) {
		t.Fatal("unknown focus after 10s notifies")
	}
}

func TestOSC777BytesAndTmuxWrap(t *testing.T) {
	got := OSC777("creampi: done", "auth refactor", false)
	want := "\x1b]777;notify;creampi: done;auth refactor\x07"
	if got != want {
		t.Fatalf("got %q", got)
	}
	wrapped := OSC777("creampi: done", "line\n2;x", true)
	if !strings.HasPrefix(wrapped, "\x1bPtmux;") || !strings.HasSuffix(wrapped, "\x1b\\") {
		t.Fatalf("frame: %q", wrapped)
	}
	if !strings.Contains(wrapped, "\x1b\x1b]777;notify;") {
		t.Fatalf("inner escape not doubled: %q", wrapped)
	}
	if strings.Contains(wrapped, "\n") || strings.Count(wrapped, ";") < 3 {
		t.Fatalf("body not cleaned: %q", wrapped)
	}
}

func TestPassthroughOff(t *testing.T) {
	for _, v := range []string{"on", "all", " ON "} {
		if PassthroughOff(v) {
			t.Errorf("%q should forward", v)
		}
	}
	for _, v := range []string{"", "off", "no"} {
		if !PassthroughOff(v) {
			t.Errorf("%q should fall back", v)
		}
	}
}

func TestFallbackUsesTheNativeToolAndQuotesForAppleScript(t *testing.T) {
	name, args := Fallback("linux", "Done", "all green")
	if name != "notify-send" || len(args) != 4 || args[2] != "Done" || args[3] != "all green" {
		t.Fatalf("linux: %s %q", name, args)
	}
	name, args = Fallback("darwin", `He said "hi"`, `back\slash "quoted"`)
	if name != "osascript" || len(args) != 2 || args[0] != "-e" {
		t.Fatalf("darwin: %s %q", name, args)
	}
	want := `display notification "back\\slash \"quoted\"" with title "He said \"hi\""`
	if args[1] != want {
		t.Fatalf("script %q, want %q", args[1], want)
	}
}
