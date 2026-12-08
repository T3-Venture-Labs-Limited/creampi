package shelltool

import (
	"context"
	"errors"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
)

// notifyTimeout bounds one delivery to the extension.
const notifyTimeout = 10 * time.Second

// Wired is the service connected to the bridge.
type Wired struct {
	Service  *Service
	Notifier *Notifier
}

// Wire connects the service to the bridge: tool calls from the extension reach
// the service, and its notices go to the extension in order, waiting out any
// period in which the bridge is away. Call Hello when the bridge says hello so
// waiting notices go out.
func Wire(srv *bridge.Server, cfg Config) *Wired {
	n := NewNotifier(func(x Notice) bool {
		ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
		defer cancel()
		_, err := srv.Call(ctx, "shell.notify", x)
		if err == nil {
			return false
		}
		// away, or too slow to answer: keep it for the next greeting. An extension
		// that refuses a notice would refuse it again, so that one is dropped.
		return errors.Is(err, bridge.ErrNoBridge) || errors.Is(err, context.DeadlineExceeded)
	})
	cfg.Notify = n.Post
	svc := New(cfg)
	srv.Handle("shell.", svc.Handle)
	return &Wired{Service: svc, Notifier: n}
}

// Hello tells the wiring the bridge connected: waiting notices are sent.
func (w *Wired) Hello() { w.Notifier.Flush() }

// Close stops the notifier.
func (w *Wired) Close() { w.Notifier.Close() }
