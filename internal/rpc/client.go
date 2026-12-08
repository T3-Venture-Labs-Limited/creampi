package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Config describes how to start Pi.
type Config struct {
	Path string   // pi binary
	Args []string // full argument list (including --mode rpc)
	Dir  string   // working folder
	Env  []string // complete environment
	Diag Sink     // debug log, may be nil
	// OnDiag, if set, is called for each problem Pi reports on stderr while it starts
	// (see ParseDiag), at most once per distinct line and only in the first
	// DiagWindow after the process began.
	OnDiag func(level, text string)
}

// Record is one decoded stdout record. Raw holds the full JSON.
type Record struct {
	Type string
	Raw  json.RawMessage
}

// Response is a command response.
type Response struct {
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
}

// ErrExited is returned by calls that were pending when Pi exited.
var ErrExited = errors.New("pi exited")

// noTimeout commands run as long as they need (the caller's ctx still applies).
var noTimeout = map[string]bool{"prompt": true, "compact": true, "abort": true, "bash": true}

// DefaultTimeout applies to other commands when ctx has no deadline.
const DefaultTimeout = 30 * time.Second

// Client owns one Pi child process.
type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	diag   Sink
	writeQ chan []byte

	mu      sync.Mutex
	pending map[string]chan Response
	nextID  int

	q      *queue
	events chan Record

	stderrMu   sync.Mutex
	stderrRing []string

	onDiag  func(level, text string)
	started time.Time
	seen    map[string]bool

	done    chan struct{}
	exitErr error
}

// Start launches Pi and the goroutines that serve it.
func Start(cfg Config) (*Client, error) {
	// cfg.Path is the pi binary resolved by creampi itself (exec.LookPath or the
	// user's own configuration); Args come from creampi code and the user's own
	// command line. Nothing here is taken from model output or the network.
	cmd := exec.Command(cfg.Path, cfg.Args...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd.Dir = cfg.Dir
	cmd.Env = cfg.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{
		cmd: cmd, stdin: stdin, diag: cfg.Diag, onDiag: cfg.OnDiag, started: time.Now(), seen: map[string]bool{},
		writeQ:  make(chan []byte, 64),
		pending: map[string]chan Response{},
		q:       newQueue(),
		events:  make(chan Record),
		done:    make(chan struct{}),
	}
	go c.writer()
	go c.readStdout(stdout)
	go c.readStderr(stderr)
	go c.pump()
	go c.wait()
	return c, nil
}

// Events delivers non-response records in order, with text deltas coalesced.
// It is closed after Pi exits and the queue drains.
func (c *Client) Events() <-chan Record { return c.events }

// Done is closed when the process has exited.
func (c *Client) Done() <-chan struct{} { return c.done }

// ExitErr is valid after Done is closed (nil for a clean exit).
func (c *Client) ExitErr() error { return c.exitErr }

// Pid of the child.
func (c *Client) Pid() int { return c.cmd.Process.Pid }

// StderrTail returns up to the last n stderr lines.
func (c *Client) StderrTail(n int) []string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	if n > len(c.stderrRing) {
		n = len(c.stderrRing)
	}
	return append([]string(nil), c.stderrRing[len(c.stderrRing)-n:]...)
}

func (c *Client) writer() {
	for {
		select {
		case b := <-c.writeQ:
			if _, err := c.stdin.Write(b); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *Client) readStdout(r io.Reader) {
	fr := NewFramer(r, c.diag)
	for {
		raw, err := fr.Next()
		if err != nil {
			return
		}
		var head struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(raw, &head) != nil {
			continue
		}
		if head.Type == "response" {
			var resp Response
			if json.Unmarshal(raw, &resp) != nil {
				continue
			}
			c.mu.Lock()
			ch, ok := c.pending[resp.ID]
			if ok {
				delete(c.pending, resp.ID)
			}
			c.mu.Unlock()
			if ok {
				ch <- resp // buffered 1
			} else if c.diag != nil {
				c.diag.Printf("rpc: response without a waiter: %.200s", raw)
			}
			continue
		}
		c.q.push(Record{Type: head.Type, Raw: raw})
	}
}

func (c *Client) readStderr(r io.Reader) {
	fr := newLineReader(r)
	for {
		l, err := fr()
		if l != "" {
			c.stderrMu.Lock()
			c.stderrRing = append(c.stderrRing, l)
			if len(c.stderrRing) > 200 {
				c.stderrRing = c.stderrRing[len(c.stderrRing)-200:]
			}
			report := false
			if c.onDiag != nil && time.Since(c.started) < DiagWindow && len(c.seen) < maxDiags && !c.seen[l] {
				c.seen[l] = true
				report = true
			}
			c.stderrMu.Unlock()
			if report {
				if level, text, ok := ParseDiag(l); ok {
					c.onDiag(level, text)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (c *Client) pump() {
	for {
		rec, ok := c.q.pop(c.done)
		if !ok {
			close(c.events)
			return
		}
		c.events <- rec
	}
}

func (c *Client) wait() {
	err := c.cmd.Wait()
	var ee *exec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.ExitCode() == 0) {
		c.exitErr = err
	}
	close(c.done)
	c.q.wake()
	c.mu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

// Call sends a command and waits for its response. cmd must include "type".
func (c *Client) Call(ctx context.Context, cmd map[string]any) (Response, error) {
	typ, _ := cmd["type"].(string)
	if _, has := ctx.Deadline(); !has && !noTimeout[typ] {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	c.mu.Lock()
	c.nextID++
	id := fmt.Sprintf("sp-%d", c.nextID)
	ch := make(chan Response, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	out := make(map[string]any, len(cmd)+1)
	for k, v := range cmd {
		out[k] = v
	}
	out["id"] = id
	b, err := Encode(out)
	if err != nil {
		c.forget(id)
		return Response{}, err
	}
	select {
	case c.writeQ <- b:
	case <-c.done:
		c.forget(id)
		return Response{}, ErrExited
	case <-ctx.Done():
		c.forget(id)
		return Response{}, ctx.Err()
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return Response{}, ErrExited
		}
		if !resp.Success {
			return resp, fmt.Errorf("%s: %s", typ, resp.Error)
		}
		return resp, nil
	case <-ctx.Done():
		c.forget(id)
		return Response{}, ctx.Err()
	}
}

func (c *Client) forget(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Write sends a record that has no response (extension_ui_response).
func (c *Client) Write(v any) error {
	b, err := Encode(v)
	if err != nil {
		return err
	}
	select {
	case c.writeQ <- b:
		return nil
	case <-c.done:
		return ErrExited
	}
}

// Shutdown closes stdin and waits up to wait for Pi to exit on its own (so
// extensions such as pi-memory can finish their shutdown work), then sends
// SIGTERM, waits 2 s, then SIGKILL. onWait, if non-nil, is called once just
// before waiting, so the UI can show "saving…" while extensions finish.
func (c *Client) Shutdown(wait time.Duration, onWait ...func()) {
	select {
	case <-c.done:
		return
	default:
	}
	_ = c.stdin.Close()
	if wait > time.Second {
		for _, f := range onWait {
			if f != nil {
				f()
			}
		}
	}
	if c.waitDone(wait) {
		return
	}
	_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGTERM)
	if c.waitDone(2 * time.Second) {
		return
	}
	_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	c.waitDone(2 * time.Second)
}

func (c *Client) waitDone(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-c.done:
		return true
	case <-t.C:
		return false
	}
}

// ----- unbounded queue with delta coalescing -----

type queue struct {
	mu    sync.Mutex
	cond  chan struct{}
	items []Record
}

func newQueue() *queue { return &queue{cond: make(chan struct{}, 1)} }

func (q *queue) wake() {
	select {
	case q.cond <- struct{}{}:
	default:
	}
}

func (q *queue) push(r Record) {
	q.mu.Lock()
	if n := len(q.items); n > 0 && r.Type == "message_update" && q.items[n-1].Type == "message_update" {
		if merged, ok := mergeDeltas(q.items[n-1].Raw, r.Raw); ok {
			q.items[n-1].Raw = merged
			q.mu.Unlock()
			return
		}
	}
	q.items = append(q.items, r)
	q.mu.Unlock()
	q.wake()
}

func (q *queue) pop(done <-chan struct{}) (Record, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			r := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			return r, true
		}
		q.mu.Unlock()
		select {
		case <-q.cond:
		case <-done:
			q.mu.Lock()
			empty := len(q.items) == 0
			q.mu.Unlock()
			if empty {
				return Record{}, false
			}
		}
	}
}

type updateRec struct {
	Type  string          `json:"type"`
	Usage json.RawMessage `json:"usage"`
	Ev    struct {
		Type         string `json:"type"`
		ContentIndex int    `json:"contentIndex"`
		Delta        string `json:"delta"`
	} `json:"assistantMessageEvent"`
}

// mergeDeltas joins two adjacent text/thinking deltas for the same content
// block into one record, keeping the newest usage.
func mergeDeltas(a, b json.RawMessage) (json.RawMessage, bool) {
	var x, y updateRec
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return nil, false
	}
	k := x.Ev.Type
	if (k != "text_delta" && k != "thinking_delta") || k != y.Ev.Type || x.Ev.ContentIndex != y.Ev.ContentIndex {
		return nil, false
	}
	out, err := json.Marshal(map[string]any{
		"type": "message_update", "usage": y.Usage,
		"assistantMessageEvent": map[string]any{"type": k, "contentIndex": x.Ev.ContentIndex, "delta": x.Ev.Delta + y.Ev.Delta},
	})
	if err != nil {
		return nil, false
	}
	return out, true
}

func newLineReader(r io.Reader) func() (string, error) {
	var buf bytes.Buffer
	tmp := make([]byte, 4096)
	return func() (string, error) {
		for {
			if i := bytes.IndexByte(buf.Bytes(), '\n'); i >= 0 {
				l := strings.TrimRight(string(buf.Next(i+1)), "\r\n")
				return l, nil
			}
			n, err := r.Read(tmp)
			buf.Write(tmp[:n])
			if err != nil {
				return strings.TrimRight(buf.String(), "\r\n"), err
			}
		}
	}
}

var _ = os.Stderr
