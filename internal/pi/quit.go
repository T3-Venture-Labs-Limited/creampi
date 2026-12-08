// Package pi holds knowledge about how Pi itself behaves (discovery, paths,
// shutdown) as opposed to how we talk to it (package rpc).
package pi

import (
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultMemorySummaryTimeout is pi-memory's own default (index.ts).
	DefaultMemorySummaryTimeout = 10 * time.Second
	// PlainQuitWait is the stdin-close wait when no extension needs shutdown time.
	PlainQuitWait = 3 * time.Second
	// termGrace is added on top of pi-memory's budget so its own timeout fires first.
	termGrace = 2 * time.Second
)

// QuitWait is how long to wait after closing Pi's stdin before sending SIGTERM.
// Closing stdin is a normal shutdown for pi-memory, which then writes an exit
// summary (bounded by PI_MEMORY_EXIT_SUMMARY_TIMEOUT_MS, default 10 s). Cutting
// that off loses the summary, so we wait that long plus a grace period, but
// only when pi-memory is loaded, enabled, and the session had activity.
func QuitWait(memoryLoaded, hadActivity bool, env []string) time.Duration {
	if !memoryLoaded || !hadActivity {
		return PlainQuitWait
	}
	get := func(k string) string {
		v := ""
		for _, kv := range env {
			if strings.HasPrefix(kv, k+"=") {
				v = kv[len(k)+1:]
			}
		}
		return strings.TrimSpace(v)
	}
	switch strings.ToLower(get("PI_MEMORY_EXIT_SUMMARY")) {
	case "0", "off", "false", "no":
		return PlainQuitWait
	}
	budget := DefaultMemorySummaryTimeout
	if n, err := strconv.Atoi(get("PI_MEMORY_EXIT_SUMMARY_TIMEOUT_MS")); err == nil && n > 0 {
		budget = time.Duration(n) * time.Millisecond
	}
	return budget + termGrace
}
