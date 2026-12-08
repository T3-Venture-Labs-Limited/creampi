package shelltool

import "sync"

// The custom message types the old tool used, kept so transcripts look the same.
const (
	TypeTransfer         = "interactive-shell-transfer"
	TypeMonitorEvent     = "interactive-shell-monitor-event"
	TypeMonitorLifecycle = "interactive-shell-monitor-lifecycle"
	TypeUpdate           = "interactive-shell-update"
)

// Notice is a message for the agent. Delivering it starts a turn (or steers a
// running one), as the old tool's notices did.
type Notice struct {
	CustomType string `json:"customType"`
	Text       string `json:"text"`
	SessionID  string `json:"sessionId"`
}

// Notifier delivers notices in order. A notice that cannot be delivered because
// the bridge is away (Apply, a restart) waits and goes out after the next
// greeting; one the extension refuses is dropped, so a bad notice never blocks
// the rest.
type Notifier struct {
	send func(Notice) (retry bool)

	mu    sync.Mutex
	queue []Notice
	wake  chan struct{}
	stop  chan struct{}
}

// NewNotifier makes a Notifier. send returns true when the notice should be
// tried again later.
func NewNotifier(send func(Notice) (retry bool)) *Notifier {
	n := &Notifier{send: send, wake: make(chan struct{}, 1), stop: make(chan struct{})}
	go n.run()
	return n
}

// Post queues a notice.
func (n *Notifier) Post(x Notice) {
	n.mu.Lock()
	n.queue = append(n.queue, x)
	n.mu.Unlock()
	n.kick()
}

// Flush tries the waiting notices again. Call it after the bridge says hello.
func (n *Notifier) Flush() { n.kick() }

// Pending is how many notices are waiting.
func (n *Notifier) Pending() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.queue)
}

// Close stops the worker.
func (n *Notifier) Close() {
	select {
	case <-n.stop:
	default:
		close(n.stop)
	}
}

func (n *Notifier) kick() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *Notifier) run() {
	for {
		select {
		case <-n.stop:
			return
		case <-n.wake:
		}
		for {
			n.mu.Lock()
			if len(n.queue) == 0 {
				n.mu.Unlock()
				break
			}
			head := n.queue[0]
			n.mu.Unlock()
			if n.send(head) { // not now: keep it, and everything behind it, for the next Flush
				break
			}
			n.mu.Lock()
			if len(n.queue) > 0 {
				n.queue = n.queue[1:]
			}
			n.mu.Unlock()
		}
	}
}
