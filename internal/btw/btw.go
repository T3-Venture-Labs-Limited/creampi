// Package btw runs /btw side questions: a separate, read-only Pi that sees the
// last few messages of the conversation and answers without touching it
// (design X5).
package btw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// Limits, matching pi-btw.
const (
	ContextMessages = 4
	ContextChars    = 4000
	AnswerTimeout   = 180 * time.Second
)

const prompt = `You are answering a quick side question about the work in this folder. The conversation so far is below for context only; you are not part of it and must not continue it. You can read files, search them and list folders, and you cannot change anything. Answer briefly and concretely in Markdown.`

// Message is one user or assistant text message of the conversation.
type Message struct{ Role, Text string }

// Recent picks the last ContextMessages user and assistant text messages from
// the main Pi's get_messages, without tool calls, tool results, thinking or
// anything else, and cuts the whole to ContextChars, keeping the newest.
func Recent(messages []json.RawMessage) []Message {
	var all []Message
	for _, raw := range messages {
		var m struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		if t := strings.TrimSpace(textOf(m.Content)); t != "" {
			all = append(all, Message{Role: m.Role, Text: t})
		}
	}
	if len(all) > ContextMessages {
		all = all[len(all)-ContextMessages:]
	}
	// newest first until the budget is used, then back in order
	var kept []Message
	left := ContextChars
	for i := len(all) - 1; i >= 0 && left > 0; i-- {
		m := all[i]
		if len(m.Text) > left {
			m.Text = "…" + m.Text[len(m.Text)-left:]
		}
		left -= len(m.Text)
		kept = append([]Message{m}, kept...)
	}
	return kept
}

func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// SystemText is the text appended to the side Pi's system prompt.
func SystemText(msgs []Message) string {
	var b strings.Builder
	b.WriteString(prompt)
	if len(msgs) > 0 {
		b.WriteString("\n\n<conversation>\n")
		for _, m := range msgs {
			fmt.Fprintf(&b, "%s: %s\n\n", m.Role, m.Text)
		}
		b.WriteString("</conversation>\n")
	}
	return b.String()
}

// Options says how to start a side Pi.
type Options struct {
	PiPath   string
	Cwd      string
	Model    string   // provider/id of the main session's model; "" lets Pi choose
	Env      []string // the environment (use pi.ChildEnv(os.Environ()))
	StateDir string   // where the 0600 context file lives
	Private  string   // creampi's state folder, which the side Pi may not read
	Messages []json.RawMessage
	Diag     rpc.Sink
}

// readOnlyTools are the only tools the side Pi has.
const readOnlyTools = "read,grep,find,ls"

// Args is the side Pi's command line. It has no session, no skills, no extension but the
// guard that keeps it out of creampi's state folder, and only read-only tools; the tools that write or run commands are also
// named in --exclude-tools, so even a future default cannot add them back.
func Args(o Options, contextFile, guardFile string) []string {
	a := []string{"--mode", "rpc", "--no-session", "-ne", "-e", guardFile, "--no-skills",
		"--tools", readOnlyTools, "--exclude-tools", "bash,edit,write,mcp__*"}
	if o.Model != "" {
		a = append(a, "--model", o.Model)
	}
	return append(a, "--append-system-prompt", contextFile)
}

// Side is one running side Pi. Close it when the dialog closes.
type Side struct {
	c    *rpc.Client
	file string
}

// Start writes the context file (mode 0600) and starts the side Pi.
func Start(o Options) (*Side, error) {
	if o.PiPath == "" {
		return nil, errors.New("pi was not found")
	}
	dir := o.StateDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "btw-context-*.md") // created 0600
	if err != nil {
		return nil, err
	}
	name := f.Name()
	if _, err := f.WriteString(SystemText(Recent(o.Messages))); err != nil {
		f.Close()
		_ = os.Remove(name)
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return nil, err
	}
	guard := name + ".guard.ts"
	if err := os.WriteFile(guard, extension.SideGuard, 0o600); err != nil {
		_ = os.Remove(name)
		return nil, err
	}
	env := append(append([]string(nil), o.Env...), "CREAMPI_GUARD_DIR="+o.Private)
	c, err := rpc.Start(rpc.Config{Path: o.PiPath, Args: Args(o, name, guard), Dir: o.Cwd, Env: env, Diag: o.Diag})
	if err != nil {
		_ = os.Remove(name)
		_ = os.Remove(guard)
		return nil, err
	}
	return &Side{c: c, file: name}, nil
}

// Update is the answer so far, or its end.
type Update struct {
	Text string // everything the side Pi has said in this answer
	Done bool
	Err  error
}

// Ask sends a question and streams the answer. The channel closes after the
// last Update (Done or Err). One question runs at a time.
func (s *Side) Ask(ctx context.Context, question string) (<-chan Update, error) {
	ctx, cancel := context.WithTimeout(ctx, AnswerTimeout)
	if _, err := s.c.Call(ctx, map[string]any{"type": "prompt", "message": question}); err != nil {
		cancel()
		return nil, err
	}
	out := make(chan Update, 16)
	go func() {
		defer close(out)
		defer cancel()
		var text strings.Builder
		send := func(u Update) {
			select {
			case out <- u:
			case <-ctx.Done():
			}
		}
		for {
			select {
			case <-ctx.Done():
				_, _ = s.c.Call(context.Background(), map[string]any{"type": "abort"})
				send(Update{Text: text.String(), Err: fmt.Errorf("no answer within %s", AnswerTimeout)})
				return
			case rec, ok := <-s.c.Events():
				if !ok {
					send(Update{Text: text.String(), Err: errors.New("the side Pi stopped")})
					return
				}
				switch rec.Type {
				case "message_update":
					var e struct {
						Ev struct {
							Type    string `json:"type"`
							Delta   string `json:"delta"`
							Content string `json:"content"`
						} `json:"assistantMessageEvent"`
					}
					if json.Unmarshal(rec.Raw, &e) != nil {
						continue
					}
					switch e.Ev.Type {
					case "text_delta":
						text.WriteString(e.Ev.Delta)
						send(Update{Text: text.String()})
					case "text_end":
						// a new block starts after a gap
						if e.Ev.Content != "" && !strings.HasSuffix(text.String(), e.Ev.Content) {
							text.Reset()
							text.WriteString(e.Ev.Content)
						}
						text.WriteString("\n\n")
					}
				case "agent_settled":
					send(Update{Text: strings.TrimSpace(text.String()), Done: true})
					return
				}
			}
		}
	}()
	return out, nil
}

// Close ends the side Pi and removes the context file.
func (s *Side) Close() {
	s.c.Shutdown(0)
	_ = os.Remove(s.file)
	_ = os.Remove(s.file + ".guard.ts")
}

// ContextFile is the path of the context file (for tests).
func (s *Side) ContextFile() string { return s.file }
