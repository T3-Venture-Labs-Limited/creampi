// Package bridge is creampi's end of the companion-extension socket (design
// D10). The extension connects out to this server; creampi sends it requests.
package bridge

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrNoBridge means no extension is connected.
var ErrNoBridge = errors.New("creampi bridge is not connected")

// Hello is the extension's greeting, sent on every session_start.
type Hello struct {
	Token       string   `json:"token"`
	Version     int      `json:"version"`
	PiVersion   string   `json:"piVersion"`
	Cwd         string   `json:"cwd"`
	ProcessCwd  string   `json:"processCwd"` // the extension host's process.cwd()
	SessionFile string   `json:"sessionFile"`
	Features    []string `json:"features"`
}

// Has reports whether the extension offers a method.
func (h Hello) Has(feature string) bool {
	for _, f := range h.Features {
		if f == feature {
			return true
		}
	}
	return false
}

// Event is a push from the extension.
type Event struct {
	Topic string
	Data  json.RawMessage
}

type wire struct {
	Op     string          `json:"op"`
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params any             `json:"params,omitempty"`
	OK     bool            `json:"ok,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Topic  string          `json:"topic,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type result struct {
	data json.RawMessage
	err  error
}

// Server accepts the extension's connection.
type Server struct {
	ln    net.Listener
	path  string
	token string

	mu       sync.Mutex
	cur      net.Conn
	hello    Hello
	hellos   int
	changed  chan struct{}
	nextID   int
	pending  map[string]chan result
	events   chan Event
	handlers map[string]Handler           // by method prefix; "" answers what no prefix claims
	deltas   map[string]func(text string) // model.complete requests waiting for text, by id
}

// Handler answers a request that the extension sends to creampi (for example a
// tool call). It runs in its own goroutine and may take a while.
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

// SetHandler installs the handler for requests no prefix claims (see Handle).
// Until one is set, such requests are answered with an error.
func (s *Server) SetHandler(h Handler) { s.Handle("", h) }

// Handle routes the extension's requests whose method starts with prefix ("shell.", "secret.")
// to h, so each feature registers its own handler and none replaces another's. The longest
// matching prefix wins. The context h gets ends when the connection the request came on closes.
func (s *Server) Handle(prefix string, h Handler) {
	s.mu.Lock()
	if s.handlers == nil {
		s.handlers = map[string]Handler{}
	}
	s.handlers[prefix] = h
	s.mu.Unlock()
}

// handlerFor is the handler with the longest prefix of method, or nil.
func (s *Server) handlerFor(method string) Handler {
	s.mu.Lock()
	defer s.mu.Unlock()
	best, found := "", false
	var h Handler
	for p, fn := range s.handlers {
		if strings.HasPrefix(method, p) && (!found || len(p) > len(best)) {
			best, h, found = p, fn, true
		}
	}
	return h
}

const maxSocketPath = 104

// Listen creates dir (0700) and a socket in it named for this process. Sockets
// left by dead processes are removed.
func Listen(dir string) (*Server, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(dir, 0o700)
	removeStale(dir)
	path := filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock")
	if len(path) > maxSocketPath {
		return nil, fmt.Errorf("socket path too long (%d): %s", len(path), path)
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{
		ln: ln, path: path, token: hex.EncodeToString(raw[:]),
		changed: make(chan struct{}), pending: map[string]chan result{},
		events: make(chan Event, 64),
	}
	go s.accept()
	return s, nil
}

func removeStale(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, ".sock") {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSuffix(name, ".sock"))
		if err != nil || pid == os.Getpid() {
			continue
		}
		if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// Path is the socket path.
func (s *Server) Path() string { return s.path }

// Env is what the Pi child needs to find the bridge.
func (s *Server) Env() []string {
	return []string{"CREAMPI_SOCK=" + s.path, "CREAMPI_TOKEN=" + s.token}
}

// Events delivers pushes from the extension.
func (s *Server) Events() <-chan Event { return s.events }

// Hello is the latest greeting, and whether an extension is connected now.
func (s *Server) Hello() (Hello, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hello, s.cur != nil
}

// Hellos counts valid greetings so far.
func (s *Server) Hellos() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hellos
}

// WaitHello blocks until more than `after` valid greetings have arrived.
func (s *Server) WaitHello(ctx context.Context, after int) (Hello, error) {
	for {
		s.mu.Lock()
		if s.hellos > after && s.cur != nil {
			h := s.hello
			s.mu.Unlock()
			return h, nil
		}
		ch := s.changed
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return Hello{}, ctx.Err()
		}
	}
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.serve(c)
	}
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReaderSize(c, 64<<10)
	ctx, cancel := context.WithCancel(context.Background()) // ends with the connection: a handler waiting on the user stops
	defer cancel()
	greeted := false
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var w wire
			if json.Unmarshal(line, &w) == nil {
				if !greeted {
					if !s.greet(c, w) {
						return
					}
					greeted = true
				} else {
					s.dispatch(ctx, c, w)
				}
			}
		}
		if err != nil {
			break
		}
	}
	s.drop(c)
}

func (s *Server) greet(c net.Conn, w wire) bool {
	if w.Op != "event" || w.Topic != "hello" {
		return false
	}
	var h Hello
	if json.Unmarshal(w.Data, &h) != nil {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(h.Token), []byte(s.token)) != 1 {
		return false
	}
	h.Token = ""
	s.mu.Lock()
	old := s.cur
	s.cur, s.hello = c, h
	s.hellos++
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	if raw, err := json.Marshal(h); err == nil { // tell the UI: it re-sends session overrides
		select {
		case s.events <- Event{Topic: "hello", Data: raw}:
		default:
		}
	}
	if old != nil && old != c {
		old.Close()
	}
	return true
}

func (s *Server) dispatch(ctx context.Context, c net.Conn, w wire) {
	switch w.Op {
	case "req":
		go s.answer(ctx, c, w)
	case "res":
		s.mu.Lock()
		ch := s.pending[w.ID]
		delete(s.pending, w.ID)
		s.mu.Unlock()
		if ch == nil {
			return
		}
		if w.OK {
			ch <- result{data: w.Result}
		} else {
			ch <- result{err: errors.New(w.Error)}
		}
	case "event":
		if w.Topic == "model.delta" { // text so far of a model call; only its caller wants it
			var d struct {
				ID   string `json:"id"`
				Text string `json:"text"`
			}
			if json.Unmarshal(w.Data, &d) == nil {
				s.mu.Lock()
				f := s.deltas[d.ID]
				s.mu.Unlock()
				if f != nil {
					f(d.Text)
				}
			}
			return
		}
		if w.Topic == "features" { // the extension learned something after its greeting
			var f struct {
				Add []string `json:"add"`
			}
			if json.Unmarshal(w.Data, &f) == nil {
				s.mu.Lock()
				for _, name := range f.Add {
					if !s.hello.Has(name) {
						s.hello.Features = append(s.hello.Features, name)
					}
				}
				close(s.changed)
				s.changed = make(chan struct{})
				s.mu.Unlock()
			}
			return
		}
		select {
		case s.events <- Event{Topic: w.Topic, Data: w.Data}:
		default: // a slow reader must not stall the socket
		}
	}
}

// answer runs the handler for one request from the extension and writes the reply
// to the connection that asked.
func (s *Server) answer(ctx context.Context, c net.Conn, w wire) {
	h := s.handlerFor(w.Method)
	reply := wire{Op: "res", ID: w.ID}
	if h == nil {
		reply.Error = "creampi has no handler for " + w.Method
	} else {
		raw, _ := json.Marshal(w.Params)
		out, err := h(ctx, w.Method, raw)
		if err != nil {
			reply.Error = err.Error()
		} else {
			b, merr := json.Marshal(out)
			if merr != nil {
				reply.Error = merr.Error()
			} else {
				reply.OK, reply.Result = true, b
			}
		}
	}
	b, _ := json.Marshal(reply)
	_, _ = c.Write(append(b, '\n'))
}

func (s *Server) drop(c net.Conn) {
	s.mu.Lock()
	if s.cur == c {
		s.cur = nil
		for id, ch := range s.pending {
			ch <- result{err: ErrNoBridge}
			delete(s.pending, id)
		}
	}
	s.mu.Unlock()
}

// Call sends a request and waits for the answer. A request that needs a
// command context also needs the caller to trigger it (see RunCommand).
func (s *Server) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id, ch, err := s.send(method, params)
	if err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r.data, r.err
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, ctx.Err()
	}
}

// Start sends a request and returns its id and answer channel without waiting.
func (s *Server) Start(method string, params any) (string, <-chan result, error) {
	id, ch, err := s.send(method, params)
	return id, ch, err
}

func (s *Server) send(method string, params any) (string, chan result, error) {
	return s.sendWith(method, params, nil)
}

// sendWith is send; before, when set, runs under the lock with the new id before anything is
// written, so whatever it registers is in place when the first answer arrives.
func (s *Server) sendWith(method string, params any, before func(id string)) (string, chan result, error) {
	s.mu.Lock()
	c := s.cur
	if c == nil {
		s.mu.Unlock()
		return "", nil, ErrNoBridge
	}
	s.nextID++
	id := "b" + strconv.Itoa(s.nextID)
	ch := make(chan result, 1)
	s.pending[id] = ch
	if before != nil {
		before(id)
	}
	s.mu.Unlock()
	b, _ := json.Marshal(wire{Op: "req", ID: id, Method: method, Params: params})
	if _, err := c.Write(append(b, '\n')); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return "", nil, err
	}
	return id, ch, nil
}

// Wait waits on a channel from Start.
func Wait(ctx context.Context, ch <-chan result) (json.RawMessage, error) {
	select {
	case r := <-ch:
		return r.data, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Close stops the server and removes the socket.
func (s *Server) Close() {
	s.ln.Close()
	s.mu.Lock()
	if s.cur != nil {
		s.cur.Close()
	}
	s.mu.Unlock()
	_ = os.Remove(s.path)
}

// NavigateTimeout bounds a command-context request. It is generous because a
// move may summarize the branch it leaves with a model call.
const NavigateTimeout = 10 * time.Minute

// Navigate moves the session to entryID in place (ctx.navigateTree). The move
// needs Pi's command context, so after queueing the request creampi triggers
// it with `/creampi-run <id>`; run does that RPC prompt. It reports whether an
// extension cancelled the move.
func (s *Server) Navigate(ctx context.Context, entryID string, summarize bool, run func(id string) error) (cancelled bool, err error) {
	id, ch, err := s.send("tree.navigate", map[string]any{"entryId": entryID, "summarize": summarize})
	if err != nil {
		return false, err
	}
	if err := run(id); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, NavigateTimeout)
	defer cancel()
	raw, err := Wait(ctx, ch)
	if err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return false, err
	}
	var r struct {
		Cancelled bool `json:"cancelled"`
	}
	_ = json.Unmarshal(raw, &r)
	return r.Cancelled, nil
}

// MoveTimeout is how long creampi waits for a worktree move to show up as an
// answer or as a new greeting before it calls the move failed.
const MoveTimeout = 15 * time.Second

// MoveResult is the outcome of a worktree move.
type MoveResult struct {
	Cancelled   bool
	SessionFile string
}

// WorktreeMove asks the extension to move the conversation into target. Like
// Navigate it needs the command context, so run sends `/creampi-run <id>`.
// Switching sessions rebuilds Pi's runtime and can lose the reply, so the move
// also counts as done when the next valid greeting names a different session
// file. A greeting with the old file, an error, or MoveTimeout means it failed.
func (s *Server) WorktreeMove(ctx context.Context, target string, run func(id string) error) (MoveResult, error) {
	old, _ := s.Hello()
	before := s.Hellos()
	id, ch, err := s.send("worktree.move", map[string]any{"target": target})
	if err != nil {
		return MoveResult{}, err
	}
	forget := func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}
	if err := run(id); err != nil {
		forget()
		return MoveResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, MoveTimeout)
	defer cancel()
	hello := make(chan Hello, 1)
	go func() {
		n := before
		for {
			h, err := s.WaitHello(ctx, n)
			if err != nil {
				return
			}
			if h.SessionFile != old.SessionFile {
				hello <- h
				return
			}
			n = s.Hellos() // a greeting for the same session: not the move
		}
	}()
	answer := ch
	for {
		select {
		case r := <-answer:
			if errors.Is(r.err, ErrNoBridge) {
				// the connection dropped because the switch rebuilt Pi's runtime:
				// the answer is lost, so only the next greeting can tell
				answer = nil
				continue
			}
			if r.err != nil {
				return MoveResult{}, r.err
			}
			var out struct {
				Cancelled   bool   `json:"cancelled"`
				SessionFile string `json:"sessionFile"`
			}
			_ = json.Unmarshal(r.data, &out)
			return MoveResult{Cancelled: out.Cancelled, SessionFile: out.SessionFile}, nil
		case h := <-hello:
			forget()
			return MoveResult{SessionFile: h.SessionFile}, nil
		case <-ctx.Done():
			forget()
			return MoveResult{}, errors.New("the move was not confirmed in time")
		}
	}
}

// ReloadTimeout is how long creampi waits for a reload to show as an answer or
// a new greeting.
const ReloadTimeout = 20 * time.Second

// Reload asks the extension to reload Pi's extensions, skills and settings in
// place (ctx.reload()). It needs the command context, so run sends
// `/creampi-run <id>`. A reload rebuilds Pi's runtime and the bridge says hello
// again, which may lose the reply, so a new greeting also counts as done.
func (s *Server) Reload(ctx context.Context, run func(id string) error) error {
	before := s.Hellos()
	id, ch, err := s.send("reload", map[string]any{})
	if err != nil {
		return err
	}
	forget := func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}
	if err := run(id); err != nil {
		forget()
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, ReloadTimeout)
	defer cancel()
	hello := make(chan struct{}, 1)
	go func() {
		if _, err := s.WaitHello(ctx, before); err == nil {
			hello <- struct{}{}
		}
	}()
	answer := ch
	for {
		select {
		case r := <-answer:
			if errors.Is(r.err, ErrNoBridge) {
				answer = nil // the connection dropped: only the next greeting can tell
				continue
			}
			return r.err
		case <-hello:
			forget()
			return nil
		case <-ctx.Done():
			forget()
			return errors.New("the reload was not confirmed in time")
		}
	}
}
