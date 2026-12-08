package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// The statuses the agent's tool can get.
const (
	StatusSet         = "set"
	StatusExists      = "exists"
	StatusDeclined    = "declined"
	StatusBusy        = "busy"
	StatusUnavailable = "unavailable"
)

// Limits on what an agent may ask in one session.
const (
	MaxRequests = 8 // requests accepted per session
	MaxDeclines = 2 // after this many declines every later request is declined
)

// Answer is what the user did with the field.
type Answer int

const (
	Saved    Answer = iota // a value was typed and confirmed
	Declined               // the user pressed Esc
	Busy                   // the field was not shown: the user is already entering another secret
)

// Asker shows the user the secret field and returns what they typed. When ctx ends first (the agent aborted, the
// connection closed) it returns and the field closes.
type Asker interface {
	AskSecret(ctx context.Context, name, reason string) (value string, a Answer)
}

// Broker answers the extension's `secret.request` calls: it applies the rules, asks the user, saves the value,
// sends the new set to Pi, and only then says `set`. It never holds a value longer than that call.
type Broker struct {
	V    *Vault
	Sync *Syncer
	UI   Asker

	mu       sync.Mutex
	open     string
	cancel   context.CancelFunc
	asked    int
	declined int
	session  string
}

type request struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Handle is the bridge handler for the `secret.` methods.
func (b *Broker) Handle(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method != "secret.request" {
		return nil, errors.New("unknown method " + method)
	}
	var r request
	if err := json.Unmarshal(params, &r); err != nil {
		return nil, err
	}
	status, note := b.request(ctx, r)
	out := map[string]any{"status": status}
	if note != "" {
		out["note"] = note
	}
	return out, nil
}

func (b *Broker) request(ctx context.Context, r request) (status, note string) {
	if err := ValidRequestName(r.Name); err != nil {
		return StatusDeclined, err.Error()
	}
	if b.V.Has(r.Name) {
		// It is in the file; "exists" means it is in Pi's environment, so make sure Pi has it first.
		if err := b.Sync.Sync(ctx); err != nil {
			return StatusUnavailable, "it is in the secrets file but Pi could not be updated now: " + err.Error()
		}
		return StatusExists, ""
	}
	b.mu.Lock()
	switch {
	case b.open != "":
		b.mu.Unlock()
		return StatusBusy, ""
	case b.declined >= MaxDeclines:
		b.mu.Unlock()
		return StatusDeclined, "the user declined earlier requests in this session"
	case b.asked >= MaxRequests:
		b.mu.Unlock()
		return StatusDeclined, "too many requests in this session"
	}
	b.asked++
	b.open = r.Name
	ctx, b.cancel = context.WithCancel(ctx)
	cancel := b.cancel
	b.mu.Unlock()
	defer func() {
		cancel()
		b.mu.Lock()
		b.open, b.cancel = "", nil
		b.mu.Unlock()
	}()

	value, answer := b.UI.AskSecret(ctx, r.Name, CleanReason(r.Reason, 200))
	if ctx.Err() != nil {
		return StatusUnavailable, "the request was cancelled"
	}
	switch answer {
	case Busy: // the user is in the middle of adding a secret themselves: not a refusal, and not counted
		b.mu.Lock()
		b.asked--
		b.mu.Unlock()
		return StatusBusy, ""
	case Declined:
		b.mu.Lock()
		b.declined++
		b.mu.Unlock()
		return StatusDeclined, ""
	}
	if err := b.V.Put(r.Name, value); err != nil {
		return StatusUnavailable, err.Error()
	}
	if err := b.Sync.Sync(ctx); err != nil {
		return StatusUnavailable, "saved, but Pi could not be updated now: " + err.Error() // applies at the next start
	}
	return StatusSet, ""
}

// Open is the name being asked for now, or "".
func (b *Broker) Open() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.open
}

// Cancel ends the open request for name (the extension says the tool was aborted); the field closes through its
// context. A cancel for a name that is no longer the open one, which arrives late, changes nothing.
func (b *Broker) Cancel(name string) {
	b.mu.Lock()
	c, open := b.cancel, b.open
	b.mu.Unlock()
	if c != nil && (name == "" || name == open) {
		c()
	}
}

// SessionChanged resets what an agent may ask when the session is a different one: the limits are per session.
func (b *Broker) SessionChanged(file string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if file != b.session {
		b.session, b.asked, b.declined = file, 0, 0
	}
}
