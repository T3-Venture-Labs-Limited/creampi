package main

import (
	"sync"

	tea "charm.land/bubbletea/v2"
)

// outbox hands messages to the UI program. Before the program exists they are kept, in order, and delivered by
// start; after it, send goes straight through.
type outbox struct {
	mu      sync.Mutex
	deliver func(tea.Msg)
	waiting []tea.Msg
}

func newOutbox() *outbox { return &outbox{} }

func (o *outbox) send(msg tea.Msg) {
	o.mu.Lock()
	if o.deliver == nil {
		o.waiting = append(o.waiting, msg)
		o.mu.Unlock()
		return
	}
	d := o.deliver
	o.mu.Unlock()
	d(msg)
}

// start sets where messages go and delivers the ones that waited, in order, on its own goroutine: tea.Program.Send
// blocks until the program is running, so delivering here would deadlock a caller that has not called Run yet.
// Messages sent meanwhile queue behind the waiting ones, so nothing overtakes anything.
func (o *outbox) start(deliver func(tea.Msg)) {
	go func() {
		o.mu.Lock()
		for len(o.waiting) > 0 {
			batch := o.waiting
			o.waiting = nil
			o.mu.Unlock()
			for _, m := range batch {
				deliver(m)
			}
			o.mu.Lock()
		}
		o.deliver = deliver
		o.mu.Unlock()
	}()
}
