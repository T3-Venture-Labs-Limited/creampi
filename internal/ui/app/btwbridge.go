package app

import (
	"context"
	"sync"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
)

// btwNoExtensions is what the dialog says when side questions need a separate Pi.
const btwNoExtensions = "a separate Pi answers: providers and sign-ins from extensions are not available"

// bridgeSide answers side questions through the running Pi: its providers and sign-ins,
// Pi's read-only tools, nothing added to the session. The conversation so far is kept here, in
// memory, and sent with each question.
type bridgeSide struct {
	be     Backend
	model  string
	system string

	mu      sync.Mutex
	history []bridge.ModelMessage
}

func (s *bridgeSide) Ask(ctx context.Context, question string) (<-chan btw.Update, error) {
	s.mu.Lock()
	msgs := append(append([]bridge.ModelMessage(nil), s.history...), bridge.ModelMessage{Role: "user", Text: question})
	s.mu.Unlock()
	out := make(chan btw.Update, 16)
	go func() {
		defer close(out)
		ctx, cancel := context.WithTimeout(ctx, btw.AnswerTimeout)
		defer cancel()
		var mu sync.Mutex
		last := ""
		text, err := s.be.Complete(ctx, bridge.ModelCall{Model: s.model, System: s.system, Messages: msgs, Tools: true}, func(t string) {
			mu.Lock()
			last = t
			mu.Unlock()
			select { // the text is the whole answer so far, so a dropped one is caught up by the next
			case out <- btw.Update{Text: t}:
			default:
			}
		})
		if err != nil {
			mu.Lock()
			so := last
			mu.Unlock()
			out <- btw.Update{Text: so, Err: err}
			return
		}
		s.mu.Lock()
		s.history = append(msgs, bridge.ModelMessage{Role: "assistant", Text: text})
		s.mu.Unlock()
		out <- btw.Update{Text: text, Done: true}
	}()
	return out, nil
}

func (s *bridgeSide) Close() {}
