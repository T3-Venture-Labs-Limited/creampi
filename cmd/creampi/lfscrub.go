package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// langfuseScrub hides the profile's Langfuse keys, wherever they come from (creampi's environment, the profile's secrets or
// langfuse.json in the agent folder), from the debug log. The keys are looked for again every few seconds, so a file edited while
// creampi runs is covered soon after.
func langfuseScrub(vault *secrets.Vault, agentDir string) func(string) string {
	var (
		mu   sync.Mutex
		keys langfuse.Settings
		at   time.Time
	)
	return func(text string) string {
		mu.Lock()
		if at.IsZero() || time.Since(at) > 5*time.Second {
			vals := vault.Set()
			getenv := func(k string) string {
				if v := os.Getenv(k); v != "" {
					return v
				}
				return vals[k]
			}
			keys, _ = langfuse.Keys(getenv, func() ([]byte, error) { return os.ReadFile(filepath.Join(agentDir, "langfuse.json")) })
			at = time.Now()
		}
		cur := keys
		mu.Unlock()
		return cur.Redact(text)
	}
}
