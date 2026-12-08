package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// ModelMessage is one earlier turn of a side conversation.
type ModelMessage struct {
	Role string `json:"role"` // "user" or "assistant"
	Text string `json:"text"`
}

// ModelCall asks the running Pi for an answer with its own providers and sign-ins.
// Nothing is added to the session.
type ModelCall struct {
	Model    string         `json:"model,omitempty"` // provider/id; "" is the session's model
	System   string         `json:"system"`
	Messages []ModelMessage `json:"messages"`
	Tools    bool           `json:"tools,omitempty"` // Pi's read-only tools: read, grep, find, ls
}

// ErrNoModelCalls means the connected companion cannot make model calls (an older one, or none).
var ErrNoModelCalls = errors.New("the companion extension cannot make model calls")

// Complete makes one model call through the companion. onText, when set, gets the answer's text so
// far as it streams (called from the socket's reader: it must not block). When ctx ends first, the
// call is cancelled in Pi too.
func (s *Server) Complete(ctx context.Context, call ModelCall, onText func(text string)) (string, error) {
	if h, ok := s.Hello(); !ok || !h.Has("model.complete") {
		return "", ErrNoModelCalls
	}
	if call.Messages == nil {
		call.Messages = []ModelMessage{}
	}
	id, ch, err := s.sendWith("model.complete", call, func(id string) {
		if onText != nil {
			if s.deltas == nil {
				s.deltas = map[string]func(string){}
			}
			s.deltas[id] = onText
		}
	})
	if err != nil {
		return "", err
	}
	defer func() {
		s.mu.Lock()
		delete(s.deltas, id)
		s.mu.Unlock()
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return "", r.err
		}
		var d struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(r.data, &d); err != nil {
			return "", errors.New("unreadable answer from the companion extension")
		}
		return d.Text, nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		abort, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = s.Call(abort, "model.abort", map[string]string{"id": id})
		return "", ctx.Err()
	}
}
