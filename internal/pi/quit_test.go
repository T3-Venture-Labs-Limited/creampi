package pi

import (
	"testing"
	"time"
)

func TestQuitWait(t *testing.T) {
	cases := []struct {
		name        string
		mem, active bool
		env         []string
		want        time.Duration
	}{
		{"no memory", false, true, nil, 3 * time.Second},
		{"idle session", true, false, nil, 3 * time.Second},
		{"default", true, true, nil, 12 * time.Second},
		{"custom timeout", true, true, []string{"PI_MEMORY_EXIT_SUMMARY_TIMEOUT_MS=4000"}, 6 * time.Second},
		{"disabled", true, true, []string{"PI_MEMORY_EXIT_SUMMARY=off"}, 3 * time.Second},
		{"bad timeout", true, true, []string{"PI_MEMORY_EXIT_SUMMARY_TIMEOUT_MS=x"}, 12 * time.Second},
	}
	for _, c := range cases {
		if got := QuitWait(c.mem, c.active, c.env); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
