package secrets

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// Caller is the part of the bridge the secrets need.
type Caller interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}

// Syncer sends a profile's variables to the extension, which sets them in the Pi process. It always sends
// the complete set (never a change), so a message lost to a reconnect or a reload cannot leave Pi wrong,
// and with each name's value from before creampi's overlay so a removed secret gives the user's own back.
type Syncer struct {
	mu    sync.Mutex // one Sync at a time, so a set computed earlier cannot arrive after a newer one
	V     *Vault
	Base  []string // the environment before the vault was laid over it
	Guard string   // the secrets folder the agent's file tools must not touch
	C     Caller
}

// Payload is the `env.sync` request.
func (s *Syncer) Payload() map[string]any {
	set := s.V.Set()
	base := map[string]any{}
	look := func(name string) any {
		for i := len(s.Base) - 1; i >= 0; i-- {
			if k, v, ok := strings.Cut(s.Base[i], "="); ok && k == name {
				return v
			}
		}
		return nil
	}
	for _, name := range s.V.Seen() {
		base[name] = look(name)
	}
	return map[string]any{"set": set, "base": base, "guard": s.Guard}
}

// Sync sends the current set and waits for the extension to confirm it has applied it.
func (s *Syncer) Sync(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := s.C.Call(ctx, "env.sync", s.Payload())
	return err
}
