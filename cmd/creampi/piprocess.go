package main

import (
	"context"
	"errors"
	"sync"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

// piProcess is the Pi behind the window: it starts on its own goroutine, so the window never waits for it.
type piProcess struct {
	mu     sync.Mutex
	runner *proc.Runner
	err    error
	done   chan struct{} // closed when the start has succeeded or failed; nil before start
}

// start runs the Pi that plan describes (plan may take long: the first start downloads it). ready is told how it went, off
// the UI goroutine.
func (p *piProcess) start(ctx context.Context, plan func(context.Context) (proc.Spec, error), ready func(*proc.Runner, error)) {
	p.done = make(chan struct{})
	go func() {
		var r *proc.Runner
		spec, err := plan(ctx)
		if err == nil {
			r, err = proc.Start(ctx, spec)
		}
		p.mu.Lock()
		p.runner, p.err = r, err
		p.mu.Unlock()
		close(p.done)
		ready(r, err)
	}()
}

// cwd is Pi's working folder, or fallback while Pi starts.
func (p *piProcess) cwd(fallback string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runner == nil {
		return fallback
	}
	return p.runner.Cwd()
}

// failed is why Pi could not be started, or nil. Leaving while it starts is not a failure.
func (p *piProcess) failed() error {
	select {
	case <-p.done:
	default:
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if errors.Is(p.err, context.Canceled) {
		return nil
	}
	return p.err
}

// stop waits for the start to end and shuts Pi down.
func (p *piProcess) stop() {
	if p.done == nil {
		return
	}
	<-p.done
	p.mu.Lock()
	r := p.runner
	p.mu.Unlock()
	if r != nil {
		r.Stop()
	}
}
