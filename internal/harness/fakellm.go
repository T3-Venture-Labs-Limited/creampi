// Package harness provides the hermetic test environment from design D12:
// temporary HOME/XDG/agent/memory directories, a scrubbed environment and a
// fake OpenAI-compatible model. Nothing here touches the real profile.
package harness

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// FakeLLM is a tiny OpenAI chat-completions server. The last user message
// selects the behaviour:
//
//	CALL name {json};;name2 {json}   tool calls
//	CALL SAY words;;name {json}      the same, with the words written first (a note before the calls)
//	THINK                            reasoning deltas, then text
//	MD                               a Markdown document, streamed
//	SLOW                             six text deltas, one per SlowDelay
//	anything else                    "ok"
type FakeLLM struct {
	Server    *httptest.Server
	SlowDelay time.Duration // default 1s
	MD        string        // document for MD mode

	mu       sync.Mutex
	requests [][]byte
}

// NewFakeLLM starts the server on a random local port.
func NewFakeLLM() *FakeLLM {
	f := &FakeLLM{SlowDelay: time.Second, MD: defaultMD}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	return f
}

// URL is the base URL to put in models.json ("…/v1").
func (f *FakeLLM) URL() string { return f.Server.URL + "/v1" }

// Close stops the server.
func (f *FakeLLM) Close() { f.Server.Close() }

// Requests returns the raw request bodies received so far.
func (f *FakeLLM) Requests() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.requests...)
}

func chunk(delta map[string]any, finish any) map[string]any {
	return map[string]any{
		"id": "x", "object": "chat.completion.chunk", "created": 0, "model": "fake-1",
		"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}},
	}
}

func (f *FakeLLM) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"fake-1","object":"model"}]}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	n := len(f.requests)
	f.requests = append(f.requests, body)
	f.mu.Unlock()

	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(body, &req)
	role, text := "", ""
	if len(req.Messages) > 0 {
		last := req.Messages[len(req.Messages)-1]
		role = last.Role
		switch c := last.Content.(type) {
		case string:
			text = c
		case []any:
			for _, p := range c {
				if m, ok := p.(map[string]any); ok {
					if s, ok := m["text"].(string); ok {
						text += s
					}
				}
			}
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	fl, _ := w.(http.Flusher)
	send := func(c map[string]any) {
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if fl != nil {
			fl.Flush()
		}
	}
	text = strings.TrimSpace(text)
	switch {
	case role == "user" && strings.HasPrefix(text, "CALL "):
		var tcs []map[string]any
		say := ""
		for _, c := range strings.Split(text[5:], ";;") {
			if w, ok := strings.CutPrefix(strings.TrimSpace(c), "SAY "); ok {
				say += w + " "
			}
		}
		if say != "" {
			send(chunk(map[string]any{"role": "assistant", "content": strings.TrimSpace(say)}, nil))
		}
		for i, c := range strings.Split(text[5:], ";;") {
			c = strings.TrimSpace(c)
			if c == "" || strings.HasPrefix(c, "SAY ") {
				continue
			}
			name, args, _ := strings.Cut(c, " ")
			if args == "" {
				args = "{}"
			}
			tcs = append(tcs, map[string]any{"index": i, "id": fmt.Sprintf("call_%d_%d", n, i), "type": "function",
				"function": map[string]any{"name": name, "arguments": args}})
		}
		send(chunk(map[string]any{"role": "assistant", "tool_calls": tcs}, nil))
		send(chunk(map[string]any{}, "tool_calls"))
	case strings.Contains(text, "MD"):
		if strings.Contains(text, "THINK") {
			for _, wd := range strings.Fields("Planning a scoped feature explanation with a table and code.") {
				send(chunk(map[string]any{"role": "assistant", "reasoning_content": wd + " "}, nil))
				time.Sleep(20 * time.Millisecond)
			}
		}
		for i := 0; i < len(f.MD); i += 24 {
			j := min(i+24, len(f.MD))
			send(chunk(map[string]any{"role": "assistant", "content": f.MD[i:j]}, nil))
			time.Sleep(5 * time.Millisecond)
		}
		send(chunk(map[string]any{}, "stop"))
	case strings.Contains(text, "THINK"):
		for _, wd := range []string{"thinking ", "about ", "it "} {
			send(chunk(map[string]any{"role": "assistant", "reasoning_content": wd}, nil))
		}
		send(chunk(map[string]any{"role": "assistant", "content": "done thinking"}, nil))
		send(chunk(map[string]any{}, "stop"))
	case strings.Contains(text, "SLOW"):
		for i := 0; i < 6; i++ {
			send(chunk(map[string]any{"role": "assistant", "content": fmt.Sprintf("slow%d ", i)}, nil))
			time.Sleep(f.SlowDelay)
		}
		send(chunk(map[string]any{}, "stop"))
	default:
		send(chunk(map[string]any{"role": "assistant", "content": "ok"}, nil))
		send(chunk(map[string]any{}, "stop"))
	}
	io.WriteString(w, "data: [DONE]\n\n")
}

const defaultMD = "# Heading\n\nSome **bold** text and a list:\n\n- one\n- two\n\n```go\nfmt.Println(\"hi\")\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nDone.\n"
