package main

import (
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestImageSupportSaysWhyThumbnailsAreOffInEachCase(t *testing.T) {
	ghostty := map[string]string{"GHOSTTY_RESOURCES_DIR": "/usr/share/ghostty"}
	for _, tc := range []struct {
		name, mode string
		env        map[string]string
		pass       string
		on         bool
		why        string
	}{
		{"setting off", "off", ghostty, "", false, "off (Settings"},
		{"unknown terminal", "auto", map[string]string{"TERM": "xterm-256color"}, "", false, "not known to draw pictures"},
		{"tmux without passthrough", "auto", map[string]string{"GHOSTTY_RESOURCES_DIR": "x", "TMUX": "/t"}, "off", false, "allow-passthrough"},
		{"ghostty", "auto", ghostty, "", true, ""},
		{"ghostty in tmux with passthrough", "auto", map[string]string{"GHOSTTY_RESOURCES_DIR": "x", "TMUX": "/t"}, "all", true, ""},
		{"forced on", "on", map[string]string{"TERM": "xterm-256color"}, "", true, ""},
	} {
		on, why := imageSupport(tc.mode, envOf(tc.env), func() string { return tc.pass })
		if on != tc.on || (tc.why == "") != (why == "") || !strings.Contains(why, tc.why) {
			t.Errorf("%s: on=%v why=%q, want on=%v containing %q", tc.name, on, why, tc.on, tc.why)
		}
	}
}
